package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/internal/wire"
)

// 静态快速路径与解释器输出字节级一致性——性能优化不得以字节差异为代价。
func TestFastMovementMatchesInterpreter(t *testing.T) {
	for _, proto := range []int32{763, 767, 774} {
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
				"onGround": true,
			}
			id, ok := reg.PacketID("play", "toServer", name)
			if !ok {
				continue // 该版本无此包
			}
			fast, ok := vc.tryFastMovement(id, name, vals)
			if !ok {
				t.Logf("%d %s 快速路径未启用（布局不符或包缺失）", proto, name)
				continue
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
