package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
)

// 期望值按照对端的字段顺序用标准库构造，绝不调用待测编码器生成输入。
func entityCoordinates(dst []byte, x, y, z float64) []byte {
	for _, n := range [...]float64{x, y, z} {
		dst = binary.BigEndian.AppendUint64(dst, math.Float64bits(n))
	}
	return dst
}

func entitySpawnSample(protocol int32, id uint32, identity, kind byte, x float64) []byte {
	b := binary.AppendUvarint(nil, uint64(id))
	b = append(b, make([]byte, 16)...)
	b[len(b)-1] = identity
	b = entityCoordinates(append(b, kind), x, 64, -3.25)
	if protocol >= 773 {
		// Java 1.21.11 的量化速度样本，见 schema 的独立 LpVec3 对照。
		b = append(b, 0xf9, 0xff, 0xff, 0xfc, 0xbf, 0xfe)
	}
	b = append(b, 0xe0, 0x40, 0x20, 0xac, 2)
	if protocol < 773 {
		b = append(b, 0x0f, 0xa0, 0xf8, 0x30, 0x1f, 0x40)
	}
	return b
}

func requireEntityEvent(t *testing.T, v *VersionedConn, name string, body []byte, kind EntityEventKind) EntityEvent {
	t.Helper()
	// 同一份固定对端样本还要满足内嵌协议定义，避免手写分支与版本数据逐渐偏离。
	ty, ok := v.Reg.PacketType("play", "toClient", name)
	if !ok {
		t.Fatalf("缺少 %s 的下行布局", name)
	}
	r := wire.NewReader(body)
	if _, err := schema.Read(v.Reg, ty, r, nil); err != nil || r.Err() != nil || r.Remaining() != 0 {
		t.Fatalf("%s 的独立样本与版本布局不符: %v", name, err)
	}
	event, known, err := v.DecodeEntityEvent(name, body)
	if !known || err != nil || event.Kind != kind || event.Packet != name {
		t.Fatalf("%s 未能完整分派，类型 %s，错误 %v", name, event.Kind, err)
	}
	reject := func(bad []byte) {
		t.Helper()
		got, ok, err := v.DecodeEntityEvent(name, bad)
		if !ok || err == nil || got.Kind != "" || got.EntityID != 0 || len(got.Metadata) > 0 || len(got.EntityIDs) > 0 {
			t.Fatalf("%s 长度为 %d 时仍返回了事件，完整长度为 %d", name, len(bad), len(body))
		}
	}
	for i := range body {
		reject(body[:i])
	}
	reject(append(bytes.Clone(body), 0))
	return event
}

func TestDecodeEntityEventsCrossVersion(t *testing.T) {
	// 四个下行包号固定在样本中。不可用被测表推出参考值。
	for _, tc := range []struct {
		protocol                                 int32
		move, teleport, destroy, metadata, sheep byte
	}{
		{763, 0x2b, 0x68, 0x3e, 0x52, 82}, {764, 0x2c, 0x6b, 0x40, 0x54, 82},
		{765, 0x2c, 0x6d, 0x40, 0x56, 83}, {766, 0x2e, 0x70, 0x42, 0x58, 87},
		{767, 0x2e, 0x70, 0x42, 0x58, 87}, {768, 0x2f, 0x77, 0x47, 0x5d, 105},
		{769, 0x2f, 0x77, 0x47, 0x5d, 104}, {770, 0x2e, 0x76, 0x46, 0x5c, 105},
		{771, 0x2e, 0x76, 0x46, 0x5c, 106}, {772, 0x2e, 0x76, 0x46, 0x5c, 106},
		{773, 0x33, 0x7b, 0x4b, 0x61, 108}, {774, 0x33, 0x7b, 0x4b, 0x61, 111},
	} {
		t.Run(strconv.Itoa(int(tc.protocol)), func(t *testing.T) {
			reg, err := version.NewRegistry().Load(tc.protocol)
			if err != nil {
				t.Fatal(err)
			}
			v := NewVersionedConn(nil, reg, tc.protocol)
			for name, id := range map[string]byte{"rel_entity_move": tc.move, "entity_teleport": tc.teleport, "entity_destroy": tc.destroy, "entity_metadata": tc.metadata} {
				if got, ok := reg.PacketName("play", "toClient", int32(id)); !ok || got != name {
					t.Fatalf("下行包号 %#x 应为 %s，实际 %s", id, name, got)
				}
			}
			checkEntityLifetime(t, v, tc.sheep)
			checkEntityMovement(t, v)
			checkEntityMetadata(t, v)
			checkEntityComponents(t, v)
			checkEntityFeedback(t, v)
			if _, known, err := v.DecodeEntityEvent("system_chat", nil); known || err != nil {
				t.Fatalf("无关消息被当作实体事件: %v", err)
			}
		})
	}
}

func checkEntityLifetime(t *testing.T, v *VersionedConn, sheep byte) {
	t.Helper()
	spawn := func(id uint32, uuid byte, x float64) EntityEvent {
		t.Helper()
		b := entitySpawnSample(v.Protocol, id, uuid, sheep, x)
		e := requireEntityEvent(t, v, "spawn_entity", b, EntityEventSpawn)
		clear(b)
		typ, ok := data.LookupEntity(v.Protocol, e.EntityType)
		if !ok || typ.Name != "sheep" || e.EntityID != int32(id) || e.UUID != ([16]byte{15: uuid}) || e.EntityType != int32(sheep) || e.X != x || e.Y != 64 || e.Z != -3.25 || e.Pitch != -45 || e.Yaw != 90 || e.HeadYaw != 45 || e.ObjectData != 300 {
			t.Fatal("生成包的身份、类型、位置或角度不符")
		}
		want := [3]float64{.5, -.25, 1}
		if v.Protocol >= 773 {
			want = [3]float64{0.5000305194408838, -0.2500152597204419, 1}
		}
		if e.Velocity != want {
			t.Fatalf("速度 %v，期望 %v", e.Velocity, want)
		}
		return e
	}
	a, b := spawn(300, 1, 12.5), spawn(42, 2, -12.5)
	removed := requireEntityEvent(t, v, "entity_destroy", []byte{2, 0xac, 2, 42}, EntityEventDestroy)
	if !slices.Equal(removed.EntityIDs, []int32{a.EntityID, b.EntityID}) || len(removed.Players) != 0 {
		t.Fatal("批量移除编号不符")
	}
	after := spawn(300, 3, -7.25)
	if after.EntityID != a.EntityID || after.UUID == a.UUID || after.X == a.X || len(after.Metadata) != 0 {
		t.Fatal("编号复用继承了上一个实体的状态")
	}

	list := append([]byte{2}, a.UUID[:]...)
	list = append(list, b.UUID[:]...)
	p := requireEntityEvent(t, v, "player_remove", list, EntityEventPlayerRemove)
	clear(list)
	if !slices.Equal(p.Players, [][16]byte{a.UUID, b.UUID}) || len(p.EntityIDs) != 0 {
		t.Fatal("玩家列表移除与世界实体移除混淆")
	}
	player := entityCoordinates(append([]byte{99}, a.UUID[:]...), -2.5, 64, 1)
	player = append(player, 0x20, 0xe0)
	if v.Protocol == 763 {
		e := requireEntityEvent(t, v, "named_entity_spawn", player, EntityEventSpawn)
		if e.EntityID != 99 || e.UUID != a.UUID || e.X != -2.5 || e.Yaw != 45 || e.Pitch != -45 {
			t.Fatal("独立玩家生成包未保留玩家身份或角度")
		}
	} else if _, known, err := v.DecodeEntityEvent("named_entity_spawn", player); !known || err == nil {
		t.Fatal("误读旧版玩家生成包")
	}
	orb := append(entityCoordinates([]byte{42}, 1, 2, 3), 0x01, 0x2c)
	if v.Protocol < 770 {
		e := requireEntityEvent(t, v, "spawn_entity_experience_orb", orb, EntityEventSpawn)
		if e.Count != 300 || e.X != 1 || e.Z != 3 || e.EntityID != 42 {
			t.Fatal("经验球计数或位置不符")
		}
	} else if _, _, err := v.DecodeEntityEvent("spawn_entity_experience_orb", orb); err == nil {
		t.Fatal("不支持经验球专用生成包时应拒绝")
	}
}

func checkEntityMovement(t *testing.T, v *VersionedConn) {
	t.Helper()
	move := requireEntityEvent(t, v, "rel_entity_move", []byte{42, 0xff, 0xe0, 0, 0x10, 0, 0x40, 1}, EntityEventMove)
	if move.EntityID != 42 || move.DX != -32 || move.DY != 16 || move.DZ != 64 || !move.OnGround {
		t.Fatal("相对位移原始字段不符")
	}
	both := requireEntityEvent(t, v, "entity_move_look", []byte{0xac, 2, 0x80, 0, 0, 1, 0x7f, 0xff, 0xc0, 0x20, 0}, EntityEventMoveLook)
	dx, dy, dz := both.DeltaBlocks()
	if both.EntityID != 300 || dx != -8 || dy != 1.0/4096 || dz != 32767.0/4096 || both.OnGround || both.Yaw != -90 || both.Pitch != 45 {
		t.Fatal("相对位移精度、符号或视角不符")
	}
	look := requireEntityEvent(t, v, "entity_look", []byte{42, 0xc0, 0x20, 1}, EntityEventLook)
	head := requireEntityEvent(t, v, "entity_head_rotation", []byte{42, 0x40}, EntityEventHeadRotation)
	if !look.OnGround || look.Yaw != -90 || look.Pitch != 45 || head.HeadYaw != 90 || head.EntityID != 42 {
		t.Fatal("身体与头部角度混淆")
	}

	position := entityCoordinates([]byte{0xac, 2}, -17.5, 64.125, 3.25)
	if v.Protocol < 768 {
		e := requireEntityEvent(t, v, "entity_teleport", append(position, 0x60, 0xe0, 1), EntityEventTeleport)
		if e.EntityID != 300 || e.X != -17.5 || e.Y != 64.125 || e.Z != 3.25 || e.Yaw != 135 || e.Pitch != -45 || !e.OnGround || e.Flags != 0 {
			t.Fatal("旧版传送包内容不符")
		}
		if _, _, err := v.DecodeEntityEvent("sync_entity_position", position); err == nil {
			t.Fatal("旧版误收新版位置同步")
		}
		return
	}
	p := entityCoordinates(position, .5, -.25, 1)
	p = append(p, 0x42, 0x16, 0, 0, 0xc1, 0x24, 0, 0)
	teleport := requireEntityEvent(t, v, "entity_teleport", append(bytes.Clone(p), 0, 0, 1, 0x2d, 1), EntityEventTeleport)
	sync := requireEntityEvent(t, v, "sync_entity_position", append(p, 0), EntityEventPositionSync)
	for _, e := range []EntityEvent{teleport, sync} {
		if e.EntityID != 300 || e.X != -17.5 || e.Y != 64.125 || e.Z != 3.25 || e.Yaw != 37.5 || e.Pitch != -10.25 || e.Velocity != ([3]float64{.5, -.25, 1}) {
			t.Fatal("新版实体坐标、速度或浮点角度不符")
		}
	}
	if teleport.Flags != 0x12d || !teleport.OnGround || sync.Flags != 0 || sync.OnGround {
		t.Fatal("相对传送与绝对同步混淆")
	}
}

func checkEntityMetadata(t *testing.T, v *VersionedConn) {
	t.Helper()
	// 索引 254 对调用方未知，但值的序列化类型已知。值 0xff 不能当成列表结束。
	body := []byte{0xac, 2, 254, 0, 0xff, 1, 1, 0xac, 2, 3, 8, 1, 2, 6, 0, 0xff}
	e := requireEntityEvent(t, v, "entity_metadata", body, EntityEventMetadata)
	if e.EntityID != 300 || len(e.Metadata) != 4 {
		t.Fatal("元数据身份或条目数量错误")
	}
	m := e.Metadata
	if m[0].Index != 254 || m[0].Type != "byte" || m[0].Value != int8(-1) || m[1].Value != int32(300) || m[2].Value != true || m[3].Type != "optional_component" || m[3].Value != nil {
		t.Fatal("元数据的类型、顺序或空值错误")
	}
	empty := requireEntityEvent(t, v, "entity_metadata", []byte{42, 0xff}, EntityEventMetadata)
	if len(empty.Metadata) != 0 {
		t.Fatal("空更新继承了其他实体的元数据")
	}
	// 同一姿态序列化器的编号随版本变动，两端的 20 和中间的 21 不可混用。
	poseType := byte(20)
	if v.Protocol >= 766 && v.Protocol <= 772 {
		poseType = 21
	}
	pose := requireEntityEvent(t, v, "entity_metadata", []byte{42, 6, poseType, 5, 0xff}, EntityEventMetadata)
	if len(pose.Metadata) != 1 || pose.Metadata[0].Type != "pose" || pose.Metadata[0].Value != int32(5) {
		t.Fatal("姿态类型没有按当前版本的序列化表解释")
	}
	// 先放一条合法值，再跟未知类型和貌似下一个条目的数据。不能猜长度或交付部分结果。
	bad := []byte{42, 1, 1, 2, 3, 127, 4, 0, 5, 0xff}
	if got, known, err := v.DecodeEntityEvent("entity_metadata", bad); !known || !errors.Is(err, ErrUnknownEntityMetadataType) || got.Kind != "" || got.Metadata != nil {
		t.Fatalf("未知元数据类型没有明确拒绝: %v", err)
	}
}

func checkEntityComponents(t *testing.T, v *VersionedConn) {
	t.Helper()
	// 空字符串是合法文本。缺失的必填组件和显式声明存在却不给值的可选组件都应拒绝。
	empty, missing := []byte{8, 0, 0}, []byte{0}
	if v.Protocol < 765 {
		empty, missing = []byte{2, '"', '"'}, []byte{6, ' ', 'n', 'u', 'l', 'l', ' '}
	}
	meta := append([]byte{42, 2, 5}, empty...)
	meta = append(meta, 3, 6, 0, 0xff)
	e := requireEntityEvent(t, v, "entity_metadata", meta, EntityEventMetadata)
	if len(e.Metadata) != 2 || e.Metadata[0].Type != "component" || e.Metadata[0].Value == nil || e.Metadata[1].Value != nil {
		t.Fatal("没有区分空文本和缺失的可选文本")
	}
	for _, prefix := range [][]byte{{42, 0, 0, 1, 2, 5}, {42, 0, 0, 1, 3, 6, 1}} {
		body := append(append(prefix, missing...), 0xff)
		if got, known, err := v.DecodeEntityEvent("entity_metadata", body); !known || err == nil || got.Metadata != nil {
			t.Errorf("无效组件仍交付了元数据，序列化类型 %d", prefix[5])
		}
	}
	if got, known, err := v.DecodeEntityEvent("death_combat_event", append([]byte{42}, missing...)); !known || err == nil || got.DeathMessage != nil {
		t.Error("无效的死亡组件仍被接受")
	}
}

func checkEntityFeedback(t *testing.T, v *VersionedConn) {
	t.Helper()
	status := requireEntityEvent(t, v, "entity_status", []byte{0, 0, 1, 0x2c, 2}, EntityEventStatus)
	hurt := requireEntityEvent(t, v, "hurt_animation", []byte{0xac, 2, 0xc1, 0x24, 0, 0}, EntityEventHurt)
	if status.EntityID != 300 || status.Status != 2 || hurt.EntityID != 300 || hurt.Yaw != -10.25 {
		t.Fatal("状态包使用定长编号，动画使用浮点角度")
	}
	body := entityCoordinates([]byte{0xac, 2, 5, 0xad, 2, 1, 1}, -1.25, 65, 0)
	damage := requireEntityEvent(t, v, "damage_event", body, EntityEventDamage)
	if damage.EntityID != 300 || damage.SourceTypeID != 5 || damage.SourceCauseID != 300 || damage.SourceDirectID != 0 || damage.SourcePosition == nil || *damage.SourcePosition != ([3]float64{-1.25, 65, 0}) {
		t.Fatal("伤害来源的可选编号或位置错误")
	}
	missing := requireEntityEvent(t, v, "damage_event", []byte{42, 7, 0, 0, 0}, EntityEventDamage)
	if missing.SourceCauseID != -1 || missing.SourceDirectID != -1 || missing.SourcePosition != nil {
		t.Fatal("缺失的伤害来源不应指向零号实体")
	}
	health := requireEntityEvent(t, v, "update_health", []byte{0x41, 0x74, 0, 0, 12, 0x40, 0x20, 0, 0}, EntityEventHealth)
	if health.Health != 15.25 || health.Food != 12 || health.FoodSaturation != 2.5 {
		t.Fatal("生命状态错误")
	}
	death := []byte{42, 8, 0, 4, 'd', 'o', 'n', 'e'}
	if v.Protocol < 765 {
		death = []byte{42, 6, '"', 'd', 'o', 'n', 'e', '"'}
	}
	d := requireEntityEvent(t, v, "death_combat_event", death, EntityEventDeath)
	if d.PlayerID != 42 || string(d.DeathMessage) != "\"done\"" {
		t.Fatal("死亡消息的玩家编号或组件错误")
	}
}

func TestDecodeEntityEventRejectsMalformed(t *testing.T) {
	v, _ := payloadPair(t, 767)
	inf := entityCoordinates([]byte{42}, 1, 2, math.Inf(1))
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"spawn_entity", []byte{42}},
		{"rel_entity_move", []byte{42}},
		{"entity_status", []byte{42}},
		{"entity_look", []byte{42, 0, 0, 2}},
		{"entity_teleport", append(inf, 0, 0, 0)},
		{"hurt_animation", []byte{1, 0x7f, 0xc0, 0, 0}},
		{"damage_event", []byte{42, 2, 0, 0, 1}},
		{"death_combat_event", []byte{42, 0}},
		{"player_remove", []byte{1, 0, 0}},
		{"entity_destroy", []byte{1, 0x80}},
		{"entity_destroy", []byte{0xff, 0xff, 0xff, 0xff, 7}},
		{"entity_destroy", []byte{0xff, 0xff, 0xff, 0xff, 0x0f}},
		{"entity_metadata", []byte{1, 0, 4, 2, 'x'}},
		{"entity_metadata", []byte{1, 1, 0, 0xff}},
	} {
		got, known, err := v.DecodeEntityEvent(tc.name, tc.body)
		if !known || err == nil || got.Kind != "" || got.EntityID != 0 || got.EntityIDs != nil || got.Metadata != nil {
			t.Fatalf("%s 残缺或非法仍交付事件", tc.name)
		}
	}
}
