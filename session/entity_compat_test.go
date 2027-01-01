package session

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestHistoricalEntitySync(t *testing.T) {
	v, _ := wirePair(t, 4)
	for _, tc := range []struct {
		name  string
		body  []byte
		check func(EntityEvent) bool
	}{
		{"rel_entity_move", []byte{0, 0, 0, 12, 0x20, 0xe0, 0xf0}, func(e EntityEvent) bool {
			x, y, z := e.DeltaBlocks()
			return e.EntityID == 12 && x == 1 && y == -1 && z == -.5
		}},
		{"entity_destroy", []byte{1, 0, 0, 0, 12}, func(e EntityEvent) bool { return len(e.EntityIDs) == 1 && e.EntityIDs[0] == 12 }},
		{"spawn_entity_living", []byte{12, 92, 0, 0, 0, 32, 0, 0, 0, 64, 0, 0, 0, 96, 0, 64, 0, 0, 0, 0, 0, 0, 0, 0x66, 0x41, 0, 0, 0, 127}, func(e EntityEvent) bool {
			return e.X == 1 && e.Y == 2 && e.Z == 3 && e.Pitch == 90 && len(e.Metadata) == 1 && e.Metadata[0].Type == "float" && e.Metadata[0].Value == float32(8)
		}},
		{"update_health", []byte{0x41, 0, 0, 0, 0, 20, 0, 0, 0, 0}, func(e EntityEvent) bool { return e.Health == 8 && e.Food == 20 }},
	} {
		e, known, err := v.DecodeEntityEvent(tc.name, tc.body)
		if err != nil || !known || !tc.check(e) {
			t.Fatalf("%s 字段错误 %+v %v", tc.name, e, err)
		}
		for _, bad := range [][]byte{tc.body[:len(tc.body)-1], append(tc.body, 0)} {
			if _, _, err := v.DecodeEntityEvent(tc.name, bad); err == nil {
				t.Fatalf("%s 接受错误长度", tc.name)
			}
		}
	}
	v, _ = wirePair(t, 755)
	e, ok, err := v.DecodeEntityEvent("destroy_entity", []byte{0xac, 2})
	if !ok || err != nil || len(e.EntityIDs) != 1 || e.EntityIDs[0] != 300 {
		t.Fatalf("单实体移除 %v %v", e, err)
	}
	for _, p := range []int32{47, 107, 760, 761, 762} {
		v, _ = wirePair(t, p)
		header := []byte{12, 9, 2}
		tail := byte(255)
		if p == 47 {
			header = []byte{12, 0x66}
			tail = 127
		} else if p > 760 {
			header[2] = 3
		}
		raw := append(header, 0x41, 0, 0, 0, tail)
		e, _, err = v.DecodeEntityEvent("entity_metadata", raw)
		if err != nil || len(e.Metadata) != 1 || e.Metadata[0].Type != "float" || e.Metadata[0].Value != float32(8) {
			t.Fatalf("协议 %d 元数据 %+v %v", p, e, err)
		}
	}
}

func TestEntitySteps26(t *testing.T) {
	for _, p := range []int32{777, 778, 779} {
		v, _ := wirePair(t, p)
		body := []byte{12, 5}
		if p >= 778 {
			body = append(body, 1)
		}
		body = append(body, 1, 0x10, 0, 0, 0, 0, 0, 2, 0, 0, 0xf0, 0, 0, 0)
		e, _, err := v.DecodeEntityEvent("rel_entity_move", body)
		x, y, z := e.DeltaBlocks()
		if err != nil || len(e.RelativeSteps) != 2 || !e.OnGround || e.StartImmediately != (p >= 778) || x != 1 || y != -1 || z != 0 {
			t.Fatalf("协议 %d 多步偏移 %+v %v", p, e, err)
		}
		abs := []byte{12, 1, 1}
		abs = binary.BigEndian.AppendUint64(abs, math.Float64bits(1))
		abs = append(abs, make([]byte, 16)...)
		abs = append(abs, 2)
		if p >= 778 {
			abs = append(abs, 1)
		}
		abs = append(abs, make([]byte, 8)...)
		if p >= 778 {
			abs = append(abs, 0x42, 0xb4, 0, 0)
		}
		abs = append(abs, 1)
		e, _, err = v.DecodeEntityEvent("sync_entity_position", abs)
		if err != nil || len(e.PositionSteps) != 1 || e.PositionSteps[0].TickOffset != 2 || !e.OnGround || e.X != 1 || e.StartImmediately != (p >= 778) || p >= 778 && e.HeadYaw != 90 {
			t.Fatalf("协议 %d 绝对同步 %+v %v", p, e, err)
		}
		if _, _, err := v.DecodeEntityEvent("sync_entity_position", abs[:len(abs)-1]); err == nil {
			t.Fatal("截断位置被接受")
		}
	}
}

func TestRelativeStepLayoutsAndBounds(t *testing.T) {
	for _, p := range []int32{777, 778, 779} {
		v, _ := wirePair(t, p)
		for _, tc := range []struct {
			flags   byte
			stepped bool
		}{{1, false}, {3, true}} {
			body := []byte{42, tc.flags}
			if tc.stepped {
				if p >= 778 {
					body = append(body, 1)
				}
				body = append(body, 0xac, 2)
			}
			body = append(body, 0x10, 0, 0xf0, 0, 0, 0, 64, 32)
			e, ok, err := v.DecodeEntityEvent("entity_move_look", body)
			x, y, z := e.DeltaBlocks()
			if err != nil || !ok || e.EntityID != 42 || x != 1 || y != -1 || z != 0 || !e.OnGround || e.Yaw != 90 || e.Pitch != 45 || e.StartImmediately != (tc.stepped && p >= 778) {
				t.Fatalf("协议 %d 位置视角错误 %v %v", p, e, err)
			}
			if tc.stepped && (len(e.RelativeSteps) != 1 || e.RelativeSteps[0].Ticks != 300) {
				t.Fatal("插值时长错误")
			}
			for i := 0; i < len(body); i++ {
				if _, _, err := v.DecodeEntityEvent("entity_move_look", body[:i]); err == nil {
					t.Fatalf("接受截断输入 %d/%d", p, i)
				}
			}
		}
		for _, bad := range [][]byte{{1, 255, 255, 255, 255, 7}, {1, 255, 255, 255, 255, 15}, {1, 3, 128}} {
			if _, _, err := v.DecodeEntityEvent("rel_entity_move", bad); err == nil {
				t.Fatalf("错误步数未拒绝 %d", p)
			}
		}
	}
}
