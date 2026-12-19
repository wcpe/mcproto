package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/internal/wire"
)

// 容器与物品操作编码必须能被解释器读回且关键字段语义保持。
func TestContainersRoundTrip(t *testing.T) {
	raw, err := data.Protos.ReadFile(protoFile(763))
	if err != nil {
		t.Fatalf("数据缺失")
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败")
	}

	roundtrip := func(name string, vals map[string]any) map[string]any {
		t.Helper()
		id, ok := reg.PacketID("play", "toServer", name)
		if !ok {
			t.Fatalf("%s 无包 id", name)
		}
		ty, _ := reg.LookupDir("play", "toServer", "packet_"+name)
		w := wire.NewWriterCap(128)
		w.VarInt(id)
		if err := schema.Write(reg, ty, vals, w, nil); err != nil {
			t.Fatalf("%s 编码失败: %v", name, err)
		}
		r := wire.NewReader(w.Bytes())
		r.VarInt()
		v, err := schema.Read(reg, ty, r, nil)
		if err != nil {
			t.Fatalf("%s 解码失败: %v", name, err)
		}
		m, _ := v.(map[string]any)
		return m
	}

	// 方块放置
	back := roundtrip("block_place", map[string]any{
		"hand": int64(0), "location": PosValue(10, 64, -5),
		"direction": int64(1), "cursorX": float32(0.5), "cursorY": float32(1.0), "cursorZ": float32(0.25),
		"insideBlock": false, "sequence": int64(2),
	})
	if toI64(back["direction"]) != 1 || toI64(back["sequence"]) != 2 {
		t.Errorf("放置回读 %+v", back)
	}

	// 窗口点击：携带一个物品变更与鼠标持物
	back = roundtrip("window_click", map[string]any{
		"windowId": int64(1), "stateId": int64(3), "slot": int64(5),
		"mouseButton": int64(0), "mode": int64(0),
		"changedSlots": []any{
			map[string]any{"location": int64(5), "item": ItemSlot(42, 16, nil)},
		},
		"cursorItem": EmptySlot(),
	})
	if toI64(back["stateId"]) != 3 || toI64(back["slot"]) != 5 {
		t.Errorf("窗口点击回读 %+v", back)
	}
	cs, _ := back["changedSlots"].([]any)
	if len(cs) != 1 {
		t.Errorf("变更槽位数 %v", back["changedSlots"])
	} else {
		entry, _ := cs[0].(map[string]any)
		item, _ := entry["item"].(map[string]any)
		if item != nil && item["present"] == true {
			if toI64(item["itemId"]) != 42 {
				t.Errorf("物品 id 回读 %v", item["itemId"])
			}
		} else {
			t.Errorf("物品 present 形态 %+v", item)
		}
	}

	// 快捷栏切换
	back = roundtrip("held_item_slot", map[string]any{"slotId": int64(4)})
	if toI64(back["slotId"]) != 4 {
		t.Errorf("快捷栏回读 %+v", back)
	}

	// 创造模式物品设置
	back = roundtrip("set_creative_slot", map[string]any{
		"slot": int64(36), "item": ItemSlot(7, 64, nil),
	})
	item, _ := back["item"].(map[string]any)
	if item == nil || toI64(item["itemId"]) != 7 || toI64(item["itemCount"]) != 64 {
		t.Errorf("创造槽位回读 %+v", back)
	}

	// 空槽位形态
	back = roundtrip("set_creative_slot", map[string]any{
		"slot": int64(0), "item": EmptySlot(),
	})
	item, _ = back["item"].(map[string]any)
	if item != nil && item["present"] == true {
		t.Errorf("空槽位 present 应为 false")
	}

	// 关窗
	back = roundtrip("close_window", map[string]any{"windowId": int64(2)})
	if toI64(back["windowId"]) != 2 {
		t.Errorf("关窗回读 %+v", back)
	}
}
