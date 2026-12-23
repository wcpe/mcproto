package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// 静态快速路径与解释器输出字节级一致性——性能优化不得以字节差异为代价。
func TestFastMovementMatchesInterpreter(t *testing.T) {
	for _, proto := range []int32{763, 767, 768, 774} {
		raw, err := data.Protos.ReadFile(protoFile(proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := schema.LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败", proto)
		}
		vc := &VersionedConn{Reg: reg, Protocol: proto}
		for _, name := range []string{"position", "position_look", "look"} {
			vals := map[string]any{
				"x": 1.5, "y": 64.0, "z": -2.5,
				"yaw": float32(90), "pitch": float32(-15),
			}
			if proto >= 768 {
				vals["flags"] = map[string]any{"onGround": true, "hasHorizontalCollision": true}
			} else {
				vals["onGround"] = true
			}
			id, ok := reg.PacketID("play", "toServer", name)
			if !ok {
				t.Fatalf("%d 缺少移动包 %s", proto, name)
			}
			fast, ok := vc.tryFastMovement(id, name, vals)
			if !ok {
				t.Fatalf("%d %s 快速路径未启用", proto, name)
			}
			// 解释器参考输出
			w := wire.NewWriterCap(48)
			w.VarInt(id)
			ty, _ := reg.LookupDir("play", "toServer", "packet_"+name)
			if err := schema.Write(reg, ty, vals, w, nil); err != nil {
				t.Fatalf("%d %s 解释器编码失败: %v", proto, name, err)
			}
			ref := w.Bytes()
			if len(fast) != len(ref) {
				t.Errorf("%d %s 长度 %d vs %d", proto, name, len(fast), len(ref))
				continue
			}
			for i := range fast {
				if fast[i] != ref[i] {
					t.Errorf("%d %s 字节 %d 处 %02x vs %02x", proto, name, i, fast[i], ref[i])
					break
				}
			}
			// 字节输出尾部同时锁定原版位定义：ground=bit0，collision=bit1。
			wantLast := byte(1)
			if proto >= 768 {
				wantLast = 3
			}
			if fast[len(fast)-1] != wantLast {
				t.Errorf("%d %s 尾字节 %#x，期望 %#x", proto, name, fast[len(fast)-1], wantLast)
			}
			if proto >= 768 {
				intVals := map[string]any{
					"x": 1.5, "y": 64.0, "z": -2.5,
					"yaw": float32(90), "pitch": float32(-15),
					"flags": byte(3),
				}
				intFast, ok := vc.tryFastMovement(id, name, intVals)
				if !ok || len(intFast) != len(fast) || intFast[len(intFast)-1] != 3 {
					t.Errorf("%d %s 整数掩码快速路径不符: ok=%v bytes=%x", proto, name, ok, intFast)
				}
			}
		}
	}
}

func TestFastMovementFlagBitLayout(t *testing.T) {
	for _, proto := range []int32{768, 774} {
		reg, err := data.Protos.ReadFile(protoFile(proto))
		if err != nil {
			t.Fatal(err)
		}
		r, err := schema.LoadFile(reg)
		if err != nil {
			t.Fatal(err)
		}
		vc := &VersionedConn{Reg: r, Protocol: proto}
		id, _ := r.PacketID("play", "toServer", "position")
		for _, tc := range []struct {
			flags any
			want  byte
		}{
			{map[string]any{"onGround": true}, 1},
			{map[string]any{"hasHorizontalCollision": true}, 2},
			{map[string]any{"onGround": true, "hasHorizontalCollision": true}, 3},
			{byte(0), 0},
		} {
			got, ok := vc.tryFastMovement(id, "position", map[string]any{
				"x": 1.5, "y": 64.0, "z": -2.5, "flags": tc.flags,
			})
			if !ok {
				t.Fatalf("%d flags=%v 快速路径未启用", proto, tc.flags)
			}
			// position 包尾 = 3*8 + 1 字节 flags
			if got[len(got)-1] != tc.want {
				t.Errorf("%d flags=%v => %#x，期望 %#x", proto, tc.flags, got[len(got)-1], tc.want)
			}
		}
	}
}

func protoFile(proto int32) string {
	return "protos/" + itoa(int(proto)) + ".json"
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
