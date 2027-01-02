package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// EntityEventKind 区分服务端实际发出的实体与战斗事件。
type EntityEventKind string

const (
	// EntityEventSpawn 包括通用生成以及旧版玩家和经验球生成。
	EntityEventSpawn EntityEventKind = "spawn"
	// EntityEventMove 只改变位置和落地状态。
	EntityEventMove EntityEventKind = "move"
	// EntityEventMoveLook 同时下发相对位移和绝对朝向。
	EntityEventMoveLook EntityEventKind = "move_look"
	// EntityEventLook 只改变朝向和落地状态。
	EntityEventLook EntityEventKind = "look"
	// EntityEventHeadRotation 单独改变头部朝向。
	EntityEventHeadRotation EntityEventKind = "head_rotation"
	// EntityEventTeleport 的坐标、速度和视角在 768 起可分别使用相对量。
	EntityEventTeleport EntityEventKind = "teleport"
	// EntityEventPositionSync 表示 768 起的实体绝对位置同步。
	EntityEventPositionSync EntityEventKind = "position_sync"
	// EntityEventMetadata 仅包含本次发送的元数据条目。
	EntityEventMetadata EntityEventKind = "metadata"
	// EntityEventDestroy 以实体编号通知客户端停止跟踪。
	EntityEventDestroy EntityEventKind = "destroy"
	// EntityEventPlayerRemove 移除玩家列表中的 UUID，不表示世界实体消失。
	EntityEventPlayerRemove EntityEventKind = "player_remove"
	// EntityEventStatus 是实体相关的原始状态字节。
	EntityEventStatus EntityEventKind = "status"
	// EntityEventHurt 表示受击动画，不能据此推断伤害量。
	EntityEventHurt EntityEventKind = "hurt"
	// EntityEventDamage 描述伤害来源，不包含实际扣血量。
	EntityEventDamage EntityEventKind = "damage"
	// EntityEventDeath 表示服务端下发的玩家死亡消息。
	EntityEventDeath EntityEventKind = "death"
	// EntityEventHealth 更新本地玩家的生命、食物与饱和度。
	EntityEventHealth EntityEventKind = "health"
)

// EntityEvent 只反映单个下行包。按 Kind 和 Packet 选取字段，不能用零值推断字段是否存在。
// 角度单位为度，速度单位为方块每 tick。实体编号的有效期由调用方按连接和生成批次管理。
type EntityEvent struct {
	Kind     EntityEventKind
	Packet   string
	EntityID int32
	// EntityType 和 ObjectData 仅由 spawn_entity 提供。旧版玩家用 UUID，经验球用 Count。
	EntityType, ObjectData int32
	UUID                   [16]byte
	Count                  int16

	X, Y, Z    float64
	DX, DY, DZ int16
	// 26.3 起保留所有插值步。相对移动由 DeltaBlocks 汇总，绝对同步的坐标为最后一步。
	RelativeSteps       []RelativeStep
	PositionSteps       []PositionStep
	StartImmediately    bool
	Yaw, Pitch, HeadYaw float32
	Velocity            [3]float64
	Flags               uint32
	OnGround            bool

	Metadata  []EntityMetadataEntry
	EntityIDs []int32
	Players   [][16]byte
	Status    int8
	// 伤害包中的两个可选实体编号已还原，-1 表示没有来源，0 是有效实体编号。
	SourceTypeID, SourceCauseID, SourceDirectID int32
	SourcePosition                              *[3]float64
	PlayerID                                    int32
	DeathMessage                                json.RawMessage
	Health, FoodSaturation                      float32
	Food                                        int32
}

// DeltaBlocks 将相对移动的三个有符号定点数转换为方块偏移，不推算目标绝对位置。
func (e EntityEvent) DeltaBlocks() (x, y, z float64) {
	if len(e.RelativeSteps) > 0 {
		for _, step := range e.RelativeSteps {
			x += float64(step.DX) / 4096
			y += float64(step.DY) / 4096
			z += float64(step.DZ) / 4096
		}
		return x, y, z
	}
	return float64(e.DX) / 4096, float64(e.DY) / 4096, float64(e.DZ) / 4096
}

var errInvalidEntity = errors.New("实体包字段或长度无效")

// DecodeEntityEvent 严格解码已剥去包号的 play 下行包。非实体事件返回 known=false。
// 已识别的包在版本不匹配、字段错误或长度不符时返回错误，不交付部分事件。
func (v *VersionedConn) DecodeEntityEvent(name string, body []byte) (EntityEvent, bool, error) {
	kind, known := entityEventKind(name)
	if !known {
		return EntityEvent{}, false, nil
	}
	if v == nil || !payloadRegistry(v.Reg, v.Protocol) {
		return EntityEvent{}, true, ErrPayloadProtocol
	}
	if _, ok := v.Reg.PacketID("play", "toClient", name); !ok {
		return EntityEvent{}, true, fmt.Errorf("协议 %d 缺少下行实体包 %s", v.Protocol, name)
	}

	e := EntityEvent{Kind: kind, Packet: name}
	r := wire.NewReader(body)
	if err := e.read(v, r); err != nil {
		return EntityEvent{}, true, fmt.Errorf("协议 %d %s: %w", v.Protocol, name, err)
	}
	if r.Err() != nil || r.Remaining() != 0 {
		return EntityEvent{}, true, fmt.Errorf("协议 %d %s: %w", v.Protocol, name, errInvalidEntity)
	}
	return e, true, nil
}

func (e *EntityEvent) read(v *VersionedConn, r *wire.Reader) error {
	// 列表、状态、死亡和本地生命包不以 VarInt 实体编号开头。
	switch e.Kind {
	case EntityEventDestroy:
		if e.Packet == "destroy_entity" {
			e.EntityIDs = []int32{r.VarInt()}
			return nil
		}
		if v.Protocol <= 5 {
			count := int(int8(r.Byte()))
			if count < 0 || count*4 != r.Remaining() {
				return errInvalidEntity
			}
			e.EntityIDs = make([]int32, count)
			for i := range e.EntityIDs {
				e.EntityIDs[i] = r.Int32()
			}
			return nil
		}
		n := r.VarInt()
		if n < 0 || int(n) > r.Remaining() {
			return errInvalidEntity
		}
		e.EntityIDs = make([]int32, n)
		for i := range e.EntityIDs {
			e.EntityIDs[i] = r.VarInt()
			if r.Err() != nil {
				return errInvalidEntity
			}
		}
		return nil
	case EntityEventPlayerRemove:
		n := r.VarInt()
		if n < 0 || r.Remaining()%16 != 0 || int(n) != r.Remaining()/16 {
			return errInvalidEntity
		}
		e.Players = make([][16]byte, n)
		for i := range e.Players {
			copy(e.Players[i][:], r.Bytes(16))
		}
		return nil
	case EntityEventStatus:
		e.EntityID, e.Status = r.Int32(), int8(r.Byte())
		return nil
	case EntityEventDeath:
		e.PlayerID = r.VarInt()
		if v.Protocol < 763 {
			e.EntityID = r.Int32()
		}
		return e.readDeathMessage(v, r)
	case EntityEventHealth:
		e.Health = entityFloat32(r)
		if v.Protocol <= 5 {
			e.Food = int32(r.Int16())
		} else {
			e.Food = r.VarInt()
		}
		e.FoodSaturation = entityFloat32(r)
		return nil
	}

	f := profile.For(v.Protocol)
	if e.Kind == EntityEventSpawn && f.LivingSpawn {
		return e.readLegacySpawn(v, r)
	}
	if v.Protocol <= 5 {
		e.EntityID = r.Int32()
	} else {
		e.EntityID = r.VarInt()
	}
	switch e.Kind {
	case EntityEventSpawn:
		return e.readSpawn(v, r)
	case EntityEventMove, EntityEventMoveLook, EntityEventLook:
		if e.Kind != EntityEventLook {
			switch {
			case f.FixedPoint:
				// 旧版相对坐标每格 32 单位，转换为统一的 4096 单位仍在 int16 范围内。
				e.DX, e.DY, e.DZ = int16(int8(r.Byte()))*128, int16(int8(r.Byte()))*128, int16(int8(r.Byte()))*128
			case f.SteppedMovement:
				if err := e.readRelativeSteps(v, r); err != nil {
					return err
				}
			default:
				e.DX, e.DY, e.DZ = r.Int16(), r.Int16(), r.Int16()
			}
		}
		if e.Kind != EntityEventMove {
			e.Yaw, e.Pitch = entityAngle(r), entityAngle(r)
		}
		if v.Protocol > 5 && (!f.SteppedMovement || e.Kind == EntityEventLook) {
			e.OnGround = entityBool(r)
		}
	case EntityEventHeadRotation:
		e.HeadYaw = entityAngle(r)
	case EntityEventTeleport, EntityEventPositionSync:
		if f.FixedPoint {
			e.X, e.Y, e.Z = float64(r.Int32())/32, float64(r.Int32())/32, float64(r.Int32())/32
			e.Yaw, e.Pitch = entityAngle(r), entityAngle(r)
			if v.Protocol > 5 {
				e.OnGround = entityBool(r)
			}
			return nil
		}
		if f.SteppedMovement && e.Kind == EntityEventPositionSync {
			return e.readPositionSteps(v, r)
		}
		e.readPosition(r)
		if f.FloatTeleportAngles {
			e.Velocity = entityVector(r)
			e.Yaw, e.Pitch = entityFloat32(r), entityFloat32(r)
			if e.Kind == EntityEventTeleport {
				e.Flags = uint32(r.Int32())
			}
		} else {
			e.Yaw, e.Pitch = entityAngle(r), entityAngle(r)
		}
		e.OnGround = entityBool(r)
	case EntityEventMetadata:
		if v.Protocol < 763 {
			raw, err := schema.Read(v.Reg, schema.Native("entityMetadata"), r, nil)
			if err != nil {
				return err
			}
			return e.convertLegacyMetadata(v, raw)
		}
		return e.readMetadata(v, r)
	case EntityEventHurt:
		e.Yaw = entityFloat32(r)
	case EntityEventDamage:
		e.SourceTypeID = r.VarInt()
		// 原版把来源编号加一写出，0 代表来源缺失。
		e.SourceCauseID, e.SourceDirectID = r.VarInt()-1, r.VarInt()-1
		if entityBool(r) {
			position := entityVector(r)
			e.SourcePosition = &position
		}
	}
	return nil
}

func (e *EntityEvent) readSpawn(v *VersionedConn, r *wire.Reader) error {
	if e.Packet == "spawn_entity_experience_orb" {
		e.readPosition(r)
		e.Count = r.Int16()
		return nil
	}
	copy(e.UUID[:], r.Bytes(16))
	if e.Packet == "named_entity_spawn" {
		e.readPosition(r)
		e.Yaw, e.Pitch = entityAngle(r), entityAngle(r)
		return nil
	}
	e.EntityType = r.VarInt()
	e.readPosition(r)
	// 773 起速度前移并改为量化向量，继续复用 schema 的原生编解码。
	features := profile.For(v.Protocol)
	if features.PackedVelocity {
		value, err := schema.Read(v.Reg, schema.Native("lpVec3"), r, nil)
		vec, ok := value.(map[string]any)
		if err != nil || !ok {
			return errInvalidEntity
		}
		for i, k := range [...]string{"x", "y", "z"} {
			n, ok := vec[k].(float64)
			if !ok {
				return errInvalidEntity
			}
			e.Velocity[i] = n
		}
	}
	// 通用生成包先写俯仰再写偏航，和旧版玩家生成包相反。
	e.Pitch, e.Yaw, e.HeadYaw = entityAngle(r), entityAngle(r), entityAngle(r)
	e.ObjectData = r.VarInt()
	if !features.PackedVelocity {
		for i := range e.Velocity {
			e.Velocity[i] = float64(r.Int16()) / 8000
		}
	}
	return nil
}

// null 是合法 JSON，但不能填充一个已声明存在的文本组件。保留合法的空字符串组件。
func validEntityJSONComponent(raw string) bool {
	return utf8.ValidString(raw) && json.Valid([]byte(raw)) && strings.TrimSpace(raw) != "null"
}

func (e *EntityEvent) readDeathMessage(v *VersionedConn, r *wire.Reader) error {
	if !profile.For(v.Protocol).NBTChat {
		raw := r.String(32767)
		if !validEntityJSONComponent(raw) {
			return errInvalidEntity
		}
		e.DeathMessage = json.RawMessage(raw)
		return nil
	}
	value, err := schema.Read(v.Reg, schema.Native("anonymousNbt"), r, nil)
	if err != nil || value == nil {
		return errInvalidEntity
	}
	e.DeathMessage, err = json.Marshal(value)
	if err != nil {
		return errInvalidEntity
	}
	return nil
}

func (e *EntityEvent) readPosition(r *wire.Reader) {
	p := entityVector(r)
	e.X, e.Y, e.Z = p[0], p[1], p[2]
}

func entityVector(r *wire.Reader) [3]float64 {
	p := [3]float64{r.Float64(), r.Float64(), r.Float64()}
	for _, n := range p {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			r.Fail(errInvalidEntity)
		}
	}
	return p
}

func entityAngle(r *wire.Reader) float32 {
	return float32(int8(r.Byte())) * (360.0 / 256)
}

func entityFloat32(r *wire.Reader) float32 {
	n := r.Float32()
	if !validEntityFloat(n) {
		r.Fail(errInvalidEntity)
	}
	return n
}

func validEntityFloat(n float32) bool {
	return n >= -math.MaxFloat32 && n <= math.MaxFloat32
}

func entityBool(r *wire.Reader) bool {
	b := r.Byte()
	if b > 1 {
		r.Fail(errInvalidEntity)
	}
	return b == 1
}

func entityEventKind(name string) (EntityEventKind, bool) {
	switch name {
	case "spawn_entity", "spawn_entity_living", "named_entity_spawn", "spawn_entity_experience_orb":
		return EntityEventSpawn, true
	case "rel_entity_move":
		return EntityEventMove, true
	case "entity_move_look":
		return EntityEventMoveLook, true
	case "entity_look":
		return EntityEventLook, true
	case "entity_head_rotation":
		return EntityEventHeadRotation, true
	case "entity_teleport":
		return EntityEventTeleport, true
	case "sync_entity_position":
		return EntityEventPositionSync, true
	case "entity_destroy", "destroy_entity":
		return EntityEventDestroy, true
	case "entity_metadata":
		return EntityEventMetadata, true
	case "player_remove":
		return EntityEventPlayerRemove, true
	case "entity_status":
		return EntityEventStatus, true
	case "hurt_animation":
		return EntityEventHurt, true
	case "damage_event":
		return EntityEventDamage, true
	case "death_combat_event":
		return EntityEventDeath, true
	case "update_health":
		return EntityEventHealth, true
	default:
		return "", false
	}
}
