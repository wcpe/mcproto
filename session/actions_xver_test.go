package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/internal/wire"
)

// 多版本动作包形态回归：跨版本字段差异必须由数据层吸收，
// 动作层取值形态在各版本均能编码并读回。
func TestActionsCrossVersionShape(t *testing.T) {
	for _, proto := range []int32{763, 767, 770, 774} {
		raw, err := data.Protos.ReadFile(protoFile(proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := schema.LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败", proto)
		}
		for _, probe := range []struct {
			name string
			vals map[string]any
		}{
			{"use_entity", map[string]any{"target": int64(1), "mouse": int64(1), "sneaking": false}},
			{"block_dig", map[string]any{"status": int64(0), "location": PosValue(1, 2, 3), "face": int64(1), "sequence": int64(0)}},
			{"chat_message", map[string]any{
				"message": "hi", "timestamp": int64(1), "salt": int64(0),
				"signature": nil, "offset": int64(0), "acknowledged": []byte{0, 0, 0},
			}},
			{"arm_animation", map[string]any{"hand": int64(0)}},
		} {
			id, ok := reg.PacketID("play", "toServer", probe.name)
			if !ok {
				t.Logf("%d %s 包不存在", proto, probe.name)
				continue
			}
			ty, _ := reg.LookupDir("play", "toServer", "packet_"+probe.name)
			w := wire.NewWriterCap(64)
			w.VarInt(id)
			if err := schema.Write(reg, ty, probe.vals, w, nil); err != nil {
				t.Errorf("%d %s 编码失败: %v", proto, probe.name, err)
				continue
			}
			r := wire.NewReader(w.Bytes())
			r.VarInt()
			if _, err := schema.Read(reg, ty, r, nil); err != nil {
				t.Errorf("%d %s 往返失败: %v", proto, probe.name, err)
			}
		}
	}
}
