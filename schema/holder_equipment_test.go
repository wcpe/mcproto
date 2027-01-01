package schema

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
)

// 参照原版 ClientboundSetEquipmentPacket 的槽位续位及 ByteBufCodecs.holderSet 的计数。
func TestEquipmentAndRegistrySetWire(t *testing.T) {
	for _, p := range data.Versions {
		if p < 735 {
			continue
		}
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", p))
		if err != nil {
			t.Fatal(err)
		}
		r, err := LoadFile(raw)
		if err != nil {
			t.Fatal(err)
		}
		ty, ok := r.PacketType("play", "toClient", "entity_equipment")
		if !ok {
			t.Fatalf("%d 没有装备包", p)
		}
		check := func(ty Type, body []byte) any {
			t.Helper()
			in := wire.NewReader(body)
			val, err := Read(r, ty, in, nil)
			if err != nil || in.Remaining() != 0 {
				t.Fatalf("%d 包体读取错误 %x %v", p, body, err)
			}
			w := wire.NewWriter()
			if err := Write(r, ty, val, w, nil); err != nil || !bytes.Equal(w.Bytes(), body) {
				t.Fatalf("%d 包体字节 %x 与 %x 不符 %v", p, w.Bytes(), body, err)
			}
			for i := 0; i < len(body); i++ {
				if _, err := Read(r, ty, wire.NewReader(body[:i]), nil); err == nil {
					t.Fatalf("%d 截断位置 %d 未拒绝", p, i)
				}
			}
			return val
		}
		fields := check(ty, []byte{42, 0x81, 0, 5, 0}).(map[string]any)
		items := fields["equipments"].([]any)
		if len(items) != 2 || items[0].(map[string]any)["slot"] != int8(1) || items[1].(map[string]any)["slot"] != int8(5) {
			t.Fatalf("%d 装备槽错误", p)
		}
		if p < 766 {
			continue
		}
		if _, ok := r.Lookup("IDSet"); !ok {
			t.Fatalf("%d 缺少 IDSet", p)
		}
		for _, raw := range [][]byte{{1}, {3, 2, 0xac, 2}, {0, 3, 'a', ':', 'b'}} {
			check(Native("IDSet"), raw)
		}
		for _, bad := range [][]byte{{0xff, 0xff, 0xff, 0xff, 15}, {2, 0xff, 0xff, 0xff, 0xff, 15}} {
			if _, err := Read(r, Native("IDSet"), wire.NewReader(bad), nil); err == nil {
				t.Errorf("%d 未拒绝负数编号或计数", p)
			}
		}
	}
}

func TestEquipmentContinuationRequiresAnotherSlot(t *testing.T) {
	raw, err := data.Protos.ReadFile("protos/735.json")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := LoadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	ty, ok := reg.PacketType("play", "toClient", "entity_equipment")
	if !ok {
		t.Fatal("缺失装备包")
	}
	for _, body := range [][]byte{{42}, {42, 129, 0}, {42, 1}} {
		if _, err := Read(reg, ty, wire.NewReader(body), nil); err == nil {
			t.Fatal("接受截断的装备包")
		}
	}
}
