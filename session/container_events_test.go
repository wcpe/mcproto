package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// 参考包号按方向固定。物品和窗口报文用标准库拼接，不调用待测编码器。
type containerWire struct {
	protocol                                           int32
	open, horse, items, slot, close, cursor, inventory byte
	click, closeUp                                     byte
}

var containerVersions = []containerWire{
	{763, 0x30, 0x20, 0x12, 0x14, 0x11, 0, 0, 0x0b, 0x0c},
	{764, 0x31, 0x21, 0x13, 0x15, 0x12, 0, 0, 0x0d, 0x0e},
	{765, 0x31, 0x21, 0x13, 0x15, 0x12, 0, 0, 0x0d, 0x0e},
	{766, 0x33, 0x23, 0x13, 0x15, 0x12, 0, 0, 0x0e, 0x0f},
	{767, 0x33, 0x23, 0x13, 0x15, 0x12, 0, 0, 0x0e, 0x0f},
	{768, 0x35, 0x24, 0x13, 0x15, 0x12, 0x5a, 0x66, 0x10, 0x11},
	{769, 0x35, 0x24, 0x13, 0x15, 0x12, 0x5a, 0x66, 0x10, 0x11},
	{770, 0x34, 0x23, 0x12, 0x14, 0x11, 0x59, 0x65, 0x10, 0x11},
	{771, 0x34, 0x23, 0x12, 0x14, 0x11, 0x59, 0x65, 0x11, 0x12},
	{772, 0x34, 0x23, 0x12, 0x14, 0x11, 0x59, 0x65, 0x11, 0x12},
	{773, 0x39, 0x28, 0x12, 0x14, 0x11, 0x5e, 0x6a, 0x11, 0x12},
	{774, 0x39, 0x28, 0x12, 0x14, 0x11, 0x5e, 0x6a, 0x11, 0x12},
}

func (c containerWire) id() (int32, []byte) {
	if c.protocol >= 768 {
		return 300, []byte{0xac, 2}
	}
	return 7, []byte{7}
}

func (c containerWire) itemBytes() []byte {
	if c.protocol >= 766 {
		// 数量 3、编号 300、增加 damage=7、移除 max_damage。
		return []byte{3, 0xac, 2, 1, 1, 3, 7, 2}
	}
	b := []byte{1, 0xac, 2, 3, 10}
	if c.protocol == 763 {
		b = append(b, 0, 0)
	}
	return append(b, 3, 0, 1, 'v', 0, 0, 0, 7, 0)
}

func (c containerWire) checkItem(t *testing.T, item ContainerItem) {
	t.Helper()
	if item.Empty() || item.ItemID != 300 || item.Count != 3 {
		t.Fatal("物品编号或数量错误")
	}
	if c.protocol < 766 {
		if item.NBT["v"] != int32(7) || len(item.Components) != 0 {
			t.Fatal("物品根标签错误")
		}
		return
	}
	if item.NBT != nil || len(item.Components) != 1 || item.Components[0].Type != "damage" || !bytes.Equal(item.Components[0].Data, []byte{7}) ||
		item.Components[0].Hash != nil || len(item.RemovedComponents) != 1 || item.RemovedComponents[0] != "max_damage" {
		t.Fatal("物品组件或移除列表错误")
	}
}

func requireContainerEvent(t *testing.T, v *VersionedConn, id byte, name string, body []byte, kind ContainerEventKind) ContainerEvent {
	t.Helper()
	if got, ok := v.Reg.PacketName("play", "toClient", int32(id)); !ok || got != name {
		t.Fatalf("下行包 %#x 为 %s，期望 %s", id, got, name)
	}
	ty, ok := v.Reg.PacketType("play", "toClient", name)
	if !ok {
		t.Fatalf("协议表缺少 %s", name)
	}
	r := wire.NewReader(body)
	if _, err := schema.Read(v.Reg, ty, r, nil); err != nil || r.Err() != nil || r.Remaining() != 0 {
		t.Fatalf("独立样本 %s 与协议表不符: %v", name, err)
	}
	e, known, err := v.DecodeContainerEvent(name, body)
	if err != nil || !known || e.Kind != kind || e.Packet != name {
		t.Fatalf("%s 事件 %s，错误 %v", name, e.Kind, err)
	}
	bad := func(input []byte, reason error) {
		t.Helper()
		got, known, err := v.DecodeContainerEvent(name, input)
		if !known || !errors.Is(err, reason) || got.Kind != "" || got.Items != nil || !got.CarriedItem.Empty() {
			t.Fatalf("%s 长度 %d/%d 应拒绝整包，期望 %v，实际 %v", name, len(input), len(body), reason, err)
		}
	}
	for i := range body {
		bad(body[:i], ErrContainerTruncated)
	}
	bad(append(bytes.Clone(body), 0), ErrContainerTrailing)
	return e
}

func TestDecodeContainerEventsCrossVersion(t *testing.T) {
	for _, c := range containerVersions {
		t.Run(strconv.Itoa(int(c.protocol)), func(t *testing.T) {
			v, peer := payloadPair(t, c.protocol)
			id, prefix := c.id()
			title := []byte{8, 0, 3, 'B', 'o', 'x'}
			if c.protocol < 765 {
				title = []byte{5, '"', 'B', 'o', 'x', '"'}
			}
			open := requireContainerEvent(t, v, c.open, "open_window", append(append(bytes.Clone(prefix), 5), title...), ContainerEventOpen)
			if !open.HasWindowID || open.WindowID != id || open.InventoryType != 5 || string(open.Title) != "\"Box\"" || open.HasStateID {
				t.Fatal("开窗编号、类型或标题错误")
			}
			horse := requireContainerEvent(t, v, c.horse, "open_horse_window", binary.BigEndian.AppendUint32(append(bytes.Clone(prefix), 2), 42), ContainerEventOpenHorse)
			if horse.WindowID != id || horse.SlotCount != 2 || horse.EntityID != 42 {
				t.Fatal("坐骑窗口字段错误")
			}
			item := c.itemBytes()
			full := append(bytes.Clone(prefix), 0xac, 2, 2)
			full = append(full, item...)
			full = append(full, 0)
			full = append(full, item...)
			content := requireContainerEvent(t, v, c.items, "window_items", full, ContainerEventItems)
			clear(full)
			if content.WindowID != id || !content.HasStateID || content.StateID != 300 || len(content.Items) != 2 || !content.Items[1].Empty() || content.HasSlot {
				t.Fatal("全量更新边界或空槽错误")
			}
			c.checkItem(t, content.Items[0])
			c.checkItem(t, content.CarriedItem)
			slot := requireContainerEvent(t, v, c.slot, "set_slot", append(append(bytes.Clone(prefix), 0xad, 2, 0, 5), item...), ContainerEventSlot)
			if slot.WindowID != id || slot.StateID != 301 || !slot.HasStateID || !slot.HasSlot || slot.Slot != 5 {
				t.Fatal("单槽回写字段错误")
			}
			c.checkItem(t, slot.Item)
			c.checkSpecialSlots(t, v)
			c.checkClick(t, v, peer, slot.Item)
			closeEvent := requireContainerEvent(t, v, c.close, "close_window", prefix, ContainerEventClose)
			if closeEvent.WindowID != id || closeEvent.HasStateID || closeEvent.HasSlot {
				t.Fatal("关窗误带槽位或状态")
			}
			if err := v.CloseContainer(id); err != nil {
				t.Fatal(err)
			}
			peer.expect(append([]byte{c.closeUp}, prefix...))
			if _, known, err := v.DecodeContainerEvent("system_chat", nil); known || err != nil {
				t.Fatal("误把无关消息当作容器事件")
			}
		})
	}
}

func (c containerWire) checkSpecialSlots(t *testing.T, v *VersionedConn) {
	t.Helper()
	var cursor, inventory ContainerEvent
	if c.protocol < 768 {
		cursor = requireContainerEvent(t, v, c.slot, "set_slot", append([]byte{0xff, 0, 0xff, 0xff}, c.itemBytes()...), ContainerEventCursor)
		inventory = requireContainerEvent(t, v, c.slot, "set_slot", append([]byte{0xfe, 7, 0, 4}, c.itemBytes()...), ContainerEventInventorySlot)
		if cursor.WindowID != -1 || !cursor.HasWindowID || !cursor.HasStateID || cursor.StateID != 0 || cursor.Slot != -1 || inventory.WindowID != -2 || inventory.StateID != 7 {
			t.Fatal("旧版特殊编号错误")
		}
		if _, known, err := v.DecodeContainerEvent("set_cursor_item", []byte{0}); !known || !errors.Is(err, ErrPayloadProtocol) {
			t.Fatal("旧协议误收独立光标包")
		}
	} else {
		cursor = requireContainerEvent(t, v, c.cursor, "set_cursor_item", c.itemBytes(), ContainerEventCursor)
		inventory = requireContainerEvent(t, v, c.inventory, "set_player_inventory", append([]byte{4}, c.itemBytes()...), ContainerEventInventorySlot)
		if cursor.HasWindowID || cursor.HasStateID || cursor.HasSlot || inventory.HasWindowID || inventory.HasStateID {
			t.Fatal("新版独立包不应虚构窗口编号或状态编号")
		}
	}
	if !inventory.HasSlot || inventory.Slot != 4 {
		t.Fatal("玩家背包槽位错误")
	}
	c.checkItem(t, cursor.CarriedItem)
	c.checkItem(t, inventory.Item)
}

// 编号和内容都可能跨多字节，两个变化槽与非空光标分别验证。
func (c containerWire) checkClick(t *testing.T, v *VersionedConn, peer *payloadPeer, item ContainerItem) {
	t.Helper()
	id, prefix := c.id()
	wantItem := c.itemBytes()
	if c.protocol >= 770 {
		h := int32(0x12345678)
		item.Components[0].Hash = &h
		wantItem = []byte{1, 0xac, 2, 3, 1, 3, 0x12, 0x34, 0x56, 0x78, 1, 2}
	}
	click := ContainerClick{WindowID: id, StateID: 301, Slot: 5, MouseButton: 1, Mode: ClickNormal, ChangedSlots: []ContainerChange{{Location: 5}, {Location: 6, Item: item}}, CarriedItem: item}
	if err := v.SendContainerClick(click); err != nil {
		t.Fatal(err)
	}
	want := append([]byte{c.click}, prefix...)
	want = append(want, 0xad, 2, 0, 5, 1, 0, 2, 0, 5, 0, 0, 6)
	want = append(want, wantItem...)
	want = append(want, wantItem...)
	peer.expect(want)
	// 解码入口也使用独立构造的参考字节，而不使用上方实际发出的帧。
	raw := want[1:]
	got, err := v.DecodeContainerClick(raw)
	if err != nil || got.WindowID != id || got.StateID != 301 || got.Slot != 5 || got.MouseButton != 1 || got.Mode != ClickNormal ||
		len(got.ChangedSlots) != 2 || got.ChangedSlots[0].Location != 5 || !got.ChangedSlots[0].Item.Empty() || got.ChangedSlots[1].Location != 6 {
		t.Fatalf("点击头或变化槽位错误: %v", err)
	}
	for _, stack := range []ContainerItem{got.ChangedSlots[1].Item, got.CarriedItem} {
		if c.protocol < 770 {
			c.checkItem(t, stack)
			continue
		}
		if stack.ItemID != 300 || stack.Count != 3 || len(stack.Components) != 1 || stack.Components[0].Type != "damage" ||
			stack.Components[0].Hash == nil || *stack.Components[0].Hash != 0x12345678 || len(stack.Components[0].Data) != 0 ||
			len(stack.RemovedComponents) != 1 || stack.RemovedComponents[0] != "max_damage" {
			t.Fatal("点击哈希或组件移除顺序错误")
		}
	}
	for i := range raw {
		partial, err := v.DecodeContainerClick(raw[:i])
		if !errors.Is(err, ErrContainerTruncated) || partial.ChangedSlots != nil || partial.WindowID != 0 {
			t.Fatalf("长度 %d 的点击残帧被接受或分类错误: %v", i, err)
		}
	}
	if _, err := v.DecodeContainerClick(append(raw, 0)); !errors.Is(err, ErrContainerTrailing) {
		t.Fatal("点击尾部冗余未拒绝")
	}
}

// 工具组件的规则含两个集合。标签和多编号列表任一处错位，都会破坏后一槽或光标。
func TestContainerToolComponents(t *testing.T) {
	for _, c := range containerVersions[3:] {
		v, _ := payloadPair(t, c.protocol)
		tool := byte(22)
		switch {
		case c.protocol >= 774:
			tool = 28
		case c.protocol >= 770:
			tool = 25
		case c.protocol >= 768:
			tool = 26
		}
		payload := []byte{2, 0, 3, 'a', ':', 'b', 0, 0, 3, 0, 0xac, 2, 0, 0, 0x3f, 0x80, 0, 0, 2}
		if c.protocol >= 770 {
			payload = append(payload, 1)
		}
		body := append([]byte{1, 7, 2, 1, 5, 1, 0, tool}, payload...)
		body = append(body, 0, 7, 42, 0, 0)
		content := requireContainerEvent(t, v, c.items, "window_items", body, ContainerEventItems)
		if len(content.Items) != 2 || len(content.Items[0].Components) != 1 || content.Items[0].Components[0].Type != "tool" || !bytes.Equal(content.Items[0].Components[0].Data, payload) ||
			!content.Items[1].Empty() || content.CarriedItem.ItemID != 42 || content.CarriedItem.Count != 7 {
			t.Fatalf("%d 工具物品后的槽位错位", c.protocol)
		}
	}
}
