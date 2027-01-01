package session

import (
	"net"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
)

func roundTripOutboundPlay(
	t *testing.T,
	proto int32,
	name string,
	send func(*VersionedConn) error,
) map[string]any {
	t.Helper()
	reg, err := version.NewRegistry().Load(proto)
	if err != nil {
		t.Fatalf("装载协议 %d 失败: %v", proto, err)
	}
	return roundTripOutboundPlayReg(t, reg, proto, name, send)
}

func roundTripOutboundPlayReg(
	t *testing.T,
	reg *schema.Registry,
	proto int32,
	name string,
	send func(*VersionedConn) error,
) map[string]any {
	t.Helper()
	clientNet, serverNet := net.Pipe()
	client := NewConn(clientNet, 8)
	server := NewConn(serverNet, 8)
	defer client.Close()
	defer server.Close()

	vc := NewVersionedConn(client, reg, proto)
	if name == "custom_payload" {
		enterTestPhase(t, client, serverNet, proto, true)
	}
	if err := send(vc); err != nil {
		t.Fatalf("协议 %d 发送 %s 失败: %v", proto, name, err)
	}
	payloads, err := server.ReadPayload(make([]byte, 4096))
	if err != nil {
		t.Fatalf("协议 %d 读取 %s 失败: %v", proto, name, err)
	}
	if len(payloads) != 1 {
		t.Fatalf("协议 %d 期望 1 帧，实际 %d", proto, len(payloads))
	}

	wantID, ok := reg.PacketID("play", "toServer", name)
	if !ok {
		t.Fatalf("协议 %d 缺少包 %s", proto, name)
	}
	r := wire.NewReader(payloads[0])
	if gotID := r.VarInt(); r.Err() != nil || gotID != wantID {
		t.Fatalf("协议 %d 包 id=%d，期望 %d，错误=%v", proto, gotID, wantID, r.Err())
	}
	ty, ok := reg.PacketType("play", "toServer", name)
	if !ok {
		t.Fatalf("协议 %d 缺少包类型 %s", proto, name)
	}
	vals, err := schema.Read(reg, ty, r, nil)
	if err != nil {
		t.Fatalf("协议 %d 解码 %s 失败: %v", proto, name, err)
	}
	if r.Remaining() != 0 {
		t.Fatalf("协议 %d %s 仍余 %d 字节", proto, name, r.Remaining())
	}
	if vals == nil && name == "punch" {
		return map[string]any{}
	}
	m, ok := vals.(map[string]any)
	if !ok {
		t.Fatalf("协议 %d %s 解码结果类型 %T", proto, name, vals)
	}
	return m
}

func TestWindowClickHashedSlotEmptyOption(t *testing.T) {
	for _, proto := range data.Versions {
		if proto < 770 {
			continue
		}
		back := roundTripOutboundPlay(t, proto, "window_click", func(vc *VersionedConn) error {
			return vc.WindowClick(1, 3, 5, 0, ClickNormal, []ChangedSlot{
				{Location: 1, Item: EmptySlot()},
				{Location: 2, Item: ItemSlot(42, 3, nil)},
			}, EmptySlot())
		})
		if back["cursorItem"] != nil {
			t.Errorf("%d 空 cursorItem 应解码为 nil: %#v", proto, back["cursorItem"])
		}
		changed, _ := back["changedSlots"].([]any)
		if len(changed) != 2 {
			t.Fatalf("%d changedSlots 数量 %d", proto, len(changed))
		}
		first, _ := changed[0].(map[string]any)
		if first["item"] != nil {
			t.Errorf("%d 空 changedSlots item 应解码为 nil: %#v", proto, first["item"])
		}
		second, _ := changed[1].(map[string]any)
		item, _ := second["item"].(map[string]any)
		if item == nil || toI64(item["itemId"]) != 42 || toI64(item["itemCount"]) != 3 {
			t.Errorf("%d 非空 HashedSlot 回读异常: %#v", proto, second["item"])
		}
		if components, ok := item["components"].([]any); !ok || len(components) != 0 {
			t.Errorf("%d HashedSlot components 应为空数组: %#v", proto, item["components"])
		}
		if remove, ok := item["removeComponents"].([]any); !ok || len(remove) != 0 {
			t.Errorf("%d HashedSlot removeComponents 应为空数组: %#v", proto, item["removeComponents"])
		}
	}
}

func TestWindowClickHashedSlotRejectsNegativeCount(t *testing.T) {
	back := roundTripOutboundPlay(t, 770, "window_click", func(vc *VersionedConn) error {
		return vc.WindowClick(1, 3, 5, 0, ClickNormal, nil, ItemSlot(42, -1, nil))
	})
	if back["cursorItem"] != nil {
		t.Errorf("itemCount<=0 应按空槽编码为 nil: %#v", back["cursorItem"])
	}
}

func TestWindowClickLegacySlotStaysPresent(t *testing.T) {
	for _, proto := range data.Versions {
		if proto >= 770 {
			continue
		}
		if proto < 755 {
			back := roundTripOutboundPlay(t, proto, "window_click", func(vc *VersionedConn) error {
				return vc.WindowClick(1, 23, 5, 0, ClickNormal, nil, ItemSlot(42, 3, nil))
			})
			slot, _ := back["item"].(map[string]any)
			key := "itemId"
			if proto < 393 {
				key = "blockId"
			}
			if toI64(back["action"]) != 23 || toI64(slot[key]) != 42 || toI64(slot["itemCount"]) != 3 {
				t.Fatalf("%d 错误交易或物品 %+v", proto, back)
			}
			continue
		}
		back := roundTripOutboundPlay(t, proto, "window_click", func(vc *VersionedConn) error {
			return vc.WindowClick(1, 3, 5, 0, ClickNormal, []ChangedSlot{
				{Location: 1, Item: EmptySlot()},
				{Location: 2, Item: ItemSlot(42, 3, nil)},
			}, EmptySlot())
		})
		cursor, ok := back["cursorItem"].(map[string]any)
		if !ok || cursor == nil {
			t.Fatalf("%d cursorItem 应保持 Slot 形态: %#v", proto, back["cursorItem"])
		}
		if proto <= 765 {
			if cursor["present"] != false {
				t.Errorf("%d 空 Slot present 应为 false: %#v", proto, cursor)
			}
		} else if toI64(cursor["itemCount"]) != 0 {
			t.Errorf("%d 空 Slot itemCount 应为 0: %#v", proto, cursor)
		}
		changed, _ := back["changedSlots"].([]any)
		if len(changed) != 2 {
			t.Fatalf("%d changedSlots 数量 %d", proto, len(changed))
		}
		emptyEntry, _ := changed[0].(map[string]any)
		emptyItem, _ := emptyEntry["item"].(map[string]any)
		if emptyItem == nil {
			t.Fatalf("%d 空 changedSlots 应保持 Slot 形态", proto)
		}
		if proto <= 765 {
			if emptyItem["present"] != false {
				t.Errorf("%d 空 changedSlots present 应为 false: %#v", proto, emptyItem)
			}
		} else if toI64(emptyItem["itemCount"]) != 0 {
			t.Errorf("%d 空 changedSlots itemCount 应为 0: %#v", proto, emptyItem)
		}
		entry, _ := changed[1].(map[string]any)
		item, _ := entry["item"].(map[string]any)
		if item == nil || toI64(item["itemId"]) != 42 || toI64(item["itemCount"]) != 3 {
			t.Errorf("%d 非空 Slot 回读异常: %#v", proto, entry["item"])
		}
	}
}
