package session

import (
	"strconv"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// RelativeStep 是 26.3 起实体移动包中的单步偏移。坐标单位为方块的 1/4096。
type RelativeStep struct {
	DX, DY, DZ int16
	Ticks      int32
}

// PositionStep 是实体位置同步中的绝对坐标及服务器指定的时间偏移。
type PositionStep struct {
	X, Y, Z    float64
	TickOffset int32
}

func (e *EntityEvent) readRelativeSteps(v *VersionedConn, r *wire.Reader) error {
	name := schema.Native("entityDelta")
	if v.Protocol >= 778 {
		name = "entityDeltaV2"
	}
	x, err := schema.Read(v.Reg, name, r, nil)
	if err != nil {
		return err
	}
	m, ok := x.(map[string]any)
	if !ok {
		return errInvalidEntity
	}
	e.OnGround, _ = m["onGround"].(bool)
	e.StartImmediately, _ = m["startImmediately"].(bool)
	steps, _ := m["steps"].([]any)
	if len(steps) == 0 {
		return errInvalidEntity
	}
	for _, raw := range steps {
		step, _ := raw.(map[string]any)
		x, xOK := step["dX"].(int16)
		y, yOK := step["dY"].(int16)
		z, zOK := step["dZ"].(int16)
		ticks, tOK := step["ticks"].(int32)
		if !xOK || !yOK || !zOK || !tOK {
			return errInvalidEntity
		}
		if m["stepped"] != true {
			e.DX, e.DY, e.DZ = x, y, z
			return nil
		}
		e.RelativeSteps = append(e.RelativeSteps, RelativeStep{x, y, z, ticks})
	}
	return nil
}

func (e *EntityEvent) readPositionSteps(v *VersionedConn, r *wire.Reader) error {
	switch r.VarInt() {
	case 0:
		e.readPosition(r)
	case 1:
		n := r.VarInt()
		if n <= 0 || int(n) > r.Remaining()/25 {
			return errInvalidEntity
		}
		e.PositionSteps = make([]PositionStep, n)
		for i := range e.PositionSteps {
			e.readPosition(r)
			e.PositionSteps[i] = PositionStep{e.X, e.Y, e.Z, r.VarInt()}
			if r.Err() != nil {
				return errInvalidEntity
			}
		}
		if v.Protocol >= 778 {
			e.StartImmediately = entityBool(r)
		}
	default:
		return errInvalidEntity
	}
	e.Yaw, e.Pitch = entityFloat32(r), entityFloat32(r)
	if v.Protocol >= 778 {
		e.HeadYaw = entityFloat32(r)
	}
	e.OnGround = entityBool(r)
	return nil
}

// 旧版生成包按玩家、物体、生物和经验球分开。复用各自的字段表，避免把
// 旧物体编号当作生物编号，或把 1.7/1.8 的定点数直接当作方块坐标。
func (e *EntityEvent) readLegacySpawn(v *VersionedConn, r *wire.Reader) error {
	ty, ok := v.Reg.PacketType("play", "toClient", e.Packet)
	if !ok {
		return errInvalidEntity
	}
	raw, err := schema.Read(v.Reg, ty, r, nil)
	if err != nil {
		return err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return errInvalidEntity
	}
	if e.EntityID, ok = blockInt(m["entityId"]); !ok {
		return errInvalidEntity
	}
	e.X, e.Y, e.Z = toF64(m["x"]), toF64(m["y"]), toF64(m["z"])
	if !finite(e.X) || !finite(e.Y) || !finite(e.Z) {
		return errInvalidEntity
	}
	if v.Protocol <= 47 {
		e.X /= 32
		e.Y /= 32
		e.Z /= 32
	}
	if e.Packet == "spawn_entity_experience_orb" {
		e.Count, _ = m["count"].(int16)
		return nil
	}
	angle := func(key string) float32 { a, _ := blockInt(m[key]); return float32(int8(a)) * (360.0 / 256) }
	e.Yaw, e.Pitch, e.HeadYaw = angle("yaw"), angle("pitch"), angle("headPitch")
	e.EntityType, _ = blockInt(m["type"])
	for _, key := range []string{"objectUUID", "entityUUID", "playerUUID"} {
		switch id := m[key].(type) {
		case [16]byte:
			e.UUID = id
		case string:
			if parseLoginUUID(id, &e.UUID) != nil {
				return errInvalidEntity
			}
		}
	}
	vel, _ := m["velocity"].(map[string]any)
	if obj, ok := m["objectData"].(map[string]any); ok {
		e.ObjectData, _ = blockInt(obj["intField"])
		vel = obj
	} else {
		e.ObjectData, _ = blockInt(m["objectData"])
	}
	for i, key := range []string{"x", "y", "z"} {
		code := [3]string{"velocityX", "velocityY", "velocityZ"}[i]
		n, ok := blockInt(vel[key])
		if !ok {
			n, ok = blockInt(vel[code])
		}
		if !ok {
			n, _ = blockInt(m[code])
		}
		e.Velocity[i] = float64(n) / 8000
	}
	if metadata, exists := m["metadata"]; exists {
		return e.convertLegacyMetadata(v, metadata)
	}
	return nil
}

// 1.19.3 及以前的序列化器用数字编号。没有命名映射的类型保留其协议编号，
// 生命值用统一的 float 标识。未知编号不能静默解释为空值。
func (e *EntityEvent) convertLegacyMetadata(v *VersionedConn, raw any) error {
	items, ok := raw.([]any)
	if !ok {
		return errInvalidEntity
	}
	ty, _ := v.Reg.Lookup("entityMetadataItem")
	sw, ok := ty.(*schema.Switch)
	if !ok {
		return errInvalidEntity
	}
	for _, raw := range items {
		field, _ := raw.(map[string]any)
		key, ok := blockInt(field["key"])
		if !ok || key < 0 || key > 254 {
			return errInvalidEntity
		}
		name, ok := field["type"].(string)
		if !ok {
			id, ok := blockInt(field["type"])
			if !ok {
				return ErrUnknownEntityMetadataType
			}
			name = strconv.Itoa(int(id))
		}
		valueType, ok := sw.Fields[name]
		if !ok {
			return ErrUnknownEntityMetadataType
		}
		if valueType == schema.Native("f32") {
			name = "float"
		}
		e.Metadata = append(e.Metadata, EntityMetadataEntry{Index: uint8(key), Type: name, Value: field["value"]})
	}
	return nil
}
