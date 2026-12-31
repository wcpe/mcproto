package session

import (
	"errors"
	"testing"

	"github.com/wcpe/mcproto/version"
)

func TestContainerWindowGuards(t *testing.T) {
	v, peer := payloadPair(t, 767)
	other, err := version.NewRegistry().Load(763)
	if err != nil {
		t.Fatal(err)
	}
	mixed := NewVersionedConn(v.Conn, other, 767)
	if _, known, err := mixed.DecodeContainerEvent("close_window", []byte{1}); !known || !errors.Is(err, ErrPayloadProtocol) {
		t.Error("错误的注册表仍能解码窗口")
	}
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"open_window", []byte{1, 2, 0}},
		{"set_slot", []byte{1, 2, 0, 3, 1, 4, 1, 0, 127}},
		{"set_slot", []byte{1, 2, 0, 3, 0xff, 0xff, 0xff, 0xff, 15, 1, 0, 0}},
	} {
		if _, known, err := v.DecodeContainerEvent(tc.name, tc.body); !known || err == nil {
			t.Errorf("%s 接受了缺失标题或错误物品", tc.name)
		}
	}
	if e, known, err := v.DecodeContainerEvent("set_slot", []byte{0xff, 2, 0xff, 0xff, 0}); !known || err != nil || e.WindowID != -1 || e.Slot != -1 {
		t.Errorf("光标特殊编号被解释成 %d", e.WindowID)
	}
	duplicate := []ChangedSlot{{Location: 1, Item: EmptySlot()}, {Location: 1, Item: ItemSlot(5, 1, nil)}}
	for _, err := range []error{
		mixed.CloseWindow(1),
		mixed.WindowClick(1, 0, 0, 0, ClickNormal, nil, nil),
		v.WindowClick(1, 0, 0, 0, ClickMode(7), nil, nil),
		v.WindowClick(1, 0, 0, 0, ClickNormal, duplicate, nil),
		v.WindowClick(1, 0, 0, 0, ClickNormal, make([]ChangedSlot, 129), nil),
	} {
		if err == nil {
			t.Error("无效的点击或关窗请求进入了队列")
		}
	}
	if err := v.CloseWindow(2); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0f, 2})
}

func TestContainerClickKeepsComponentCounts(t *testing.T) {
	v, peer := payloadPair(t, 767)
	item := ItemSlot(300, 3, nil)
	item["components"] = []any{map[string]any{"type": "damage", "data": int32(7)}}
	item["removeComponents"] = []any{map[string]any{"type": "max_damage"}}
	if err := v.WindowClick(1, 300, 0, 0, ClickNormal, []ChangedSlot{{Location: 0, Item: EmptySlot()}}, item); err != nil {
		t.Fatal(err)
	}
	// 物品数量、编号、增加数、移除数、组件类型与值、移除类型。
	peer.expect([]byte{0x0e, 1, 0xac, 2, 0, 0, 0, 0, 1, 0, 0, 0, 3, 0xac, 2, 1, 1, 3, 7, 2})
	if _, ok := item["addedComponentCount"]; ok {
		t.Fatal("发送时修改了调用方的物品")
	}
}

// 服务端取消点击后可先发全量，再依次修正窗口槽和特殊光标槽。最后一帧的状态不可遗漏。
func TestContainerReconciliationSequence(t *testing.T) {
	for _, p := range []int32{763, 767} {
		v, peer := payloadPair(t, p)
		var current int32
		for _, f := range []struct {
			name   string
			body   []byte
			want   int32
			usable bool
		}{
			{"window_items", []byte{1, 7, 1, 0, 0}, 7, true},
			{"set_slot", []byte{1, 8, 0, 1, 0}, 8, true},
			{"set_slot", []byte{0xff, 9, 0xff, 0xff, 0}, 9, true},
			{"set_slot", []byte{0xfe, 10, 0, 1, 0}, 9, false},
			{"window_items", []byte{2, 11, 0, 0}, 9, false},
		} {
			e, known, err := v.DecodeContainerEvent(f.name, f.body)
			if !known || err != nil {
				t.Fatal(err)
			}
			n, ok := e.StateFor(1)
			if ok {
				current = n
			}
			if current != f.want || ok != f.usable {
				t.Fatalf("协议 %d 处理 %s 后状态 %d，期望 %d", p, f.name, current, f.want)
			}
		}
		if err := v.WindowClick(1, current, 1, 0, ClickNormal, nil, EmptySlot()); err != nil {
			t.Fatal(err)
		}
		id := byte(0x0b)
		if p == 767 {
			id = 0x0e
		}
		peer.expect([]byte{id, 1, 9, 0, 1, 0, 0, 0, 0})
		closed, _, err := v.DecodeContainerEvent("close_window", []byte{1})
		if _, ok := closed.StateFor(1); err != nil || ok {
			t.Fatal("关窗不应携带事务状态")
		}
	}
}

func TestWindowClickTransactionWire(t *testing.T) {
	for _, c := range containerVersions {
		v, peer := payloadPair(t, c.protocol)
		if err := v.WindowClick(1, 7, 5, 0, ClickNormal, []ChangedSlot{{Location: 5, Item: EmptySlot()}}, EmptySlot()); err != nil {
			t.Fatal(err)
		}
		peer.expect([]byte{c.click, 1, 7, 0, 5, 0, 0, 1, 0, 5, 0, 0})
		if err := v.WindowClick(1, 7, -999, 0, ClickDrag, nil, nil); err != nil {
			t.Fatal(err)
		}
		peer.expect([]byte{c.click, 1, 7, 0xfc, 0x19, 0, 5, 0, 0})
		if err := v.CloseWindow(1); err != nil {
			t.Fatal(err)
		}
		peer.expect([]byte{c.closeUp, 1})
	}
}

func TestContainerClickHashBoundary(t *testing.T) {
	v, peer := payloadPair(t, 770)
	item := ContainerItem{ItemID: 5, Count: 1, Components: []ContainerComponent{{Type: "damage", Data: []byte{7}}}}
	click := ContainerClick{WindowID: 1, StateID: 7, Slot: 5, CarriedItem: item}
	if err := v.SendContainerClick(click); !errors.Is(err, ErrContainerHashRequired) {
		t.Fatalf("缺少组件哈希: %v", err)
	}
	m := ItemSlot(5, 1, nil)
	m["components"] = []any{map[string]any{"type": "damage", "data": int32(7)}}
	if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, m); !errors.Is(err, ErrContainerHashRequired) {
		t.Fatalf("旧接口把组件值静默转换为哈希: %v", err)
	}
	var zero int32
	click.CarriedItem.Components[0].Hash = &zero
	if err := v.SendContainerClick(click); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x10, 1, 7, 0, 5, 0, 0, 0, 1, 5, 1, 1, 3, 0, 0, 0, 0, 0})
	m["components"] = []any{map[string]any{"type": int32(3), "hash": int32(-2)}}
	if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, m); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x10, 1, 7, 0, 5, 0, 0, 0, 1, 5, 1, 1, 3, 0xff, 0xff, 0xff, 0xfe, 0})
}

func TestWindowClickJSONComponentNumbers(t *testing.T) {
	v, peer := payloadPair(t, 767)
	// JSON 数字进入旧入口时通常为 float64。不能把整数静默写成零，也不能截断小数。
	item := ItemSlot(42, 1, nil)
	for _, value := range []any{1.5, 1e20, "7", nil} {
		item["components"] = []any{map[string]any{"type": "damage", "data": value}}
		if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, item); !errors.Is(err, ErrContainerItem) {
			t.Errorf("无效组件值 %T 未被拒绝", value)
		}
	}
	item["components"] = []any{map[string]any{"type": "damage", "data": float64(7)}}
	if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, item); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0e, 1, 7, 0, 5, 0, 0, 0, 1, 42, 1, 0, 3, 7})
	for name, value := range map[string]any{"unbreakable": 1, "note_block_sound": true, "rarity": 2.5, "map_color": 1e20} {
		item["components"] = []any{map[string]any{"type": name, "data": value}}
		if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, item); !errors.Is(err, ErrContainerItem) {
			t.Errorf("错误的 %s 值仍进入队列", name)
		}
	}
	for _, rarity := range []any{"rare", float64(2)} {
		item["components"] = []any{
			map[string]any{"type": "rarity", "data": rarity},
			map[string]any{"type": "map_color", "data": float64(0x123456)},
			map[string]any{"type": "unbreakable", "data": true},
		}
		if err := v.WindowClick(1, 7, 5, 0, ClickNormal, nil, item); err != nil {
			t.Fatal(err)
		}
		peer.expect([]byte{0x0e, 1, 7, 0, 5, 0, 0, 0, 1, 42, 3, 0, 8, 2, 25, 0, 0x12, 0x34, 0x56, 4, 1})
	}
}
