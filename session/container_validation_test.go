package session

import (
	"errors"
	"math"
	"testing"
)

func TestContainerEventRejectsTruncatedPayload(t *testing.T) {
	v, _ := payloadPair(t, 767)
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{
		{"open_window", []byte{1}, ErrContainerTruncated},
		{"open_window", []byte{1, 1, 0}, ErrContainerField},
		{"window_items", []byte{1}, ErrContainerTruncated},
		{"window_items", []byte{1, 7, 2, 0, 0}, ErrContainerTruncated},
		{"window_items", []byte{1, 7, 0xff, 0xff, 0xff, 0xff, 7}, ErrContainerField},
		{"window_items", []byte{1, 7, 2, 0, 1, 42, 1, 0, 127, 0}, ErrUnknownSlotComponent},
		{"set_slot", []byte{1}, ErrContainerTruncated},
		{"set_slot", []byte{1, 0, 0xff, 0xff, 0}, ErrContainerField},
		{"set_slot", []byte{0xff, 0, 0, 0, 0}, ErrContainerField},
		{"set_slot", []byte{1, 7, 0, 3, 1, 42, 0, 1, 127}, ErrUnknownSlotComponent},
		{"set_slot", []byte{1, 7, 0, 3, 1, 42, 1, 1, 3, 7, 3}, ErrContainerItem},
		{"set_slot", []byte{1, 7, 0, 3, 1, 42, 1, 0, 5, 0}, ErrContainerItem},
		{"set_slot", []byte{1, 7, 0, 3, 1, 42, 0xff, 0xff, 0xff, 0xff, 7, 0}, ErrContainerItem},
		{"close_window", nil, ErrContainerTruncated},
		{"close_window", []byte{1, 2}, ErrContainerTrailing},
	} {
		got, known, err := v.DecodeContainerEvent(tc.name, tc.body)
		if !known || !errors.Is(err, tc.want) || got.Kind != "" || got.Items != nil || got.HasStateID {
			t.Fatalf("%s 长度 %d 期望 %v 且无部分结果，得到 %v", tc.name, len(tc.body), tc.want, err)
		}
	}
	old, _ := payloadPair(t, 763)
	for _, body := range [][]byte{{1, 1, 0, 1, 2}, {1, 1, 0, 1, 1, 42, 0, 0}, {1, 1, 0, 1, 1, 42, 1, 1, 0, 0, 7}} {
		if _, _, err := old.DecodeContainerEvent("set_slot", body); !errors.Is(err, ErrContainerItem) {
			t.Errorf("旧物品格式异常: %v", err)
		}
	}
}

func TestContainerClickValidationBeforeEnqueue(t *testing.T) {
	v, peer := payloadPair(t, 767)
	for _, c := range []ContainerClick{
		{WindowID: -1}, {WindowID: 256}, {Slot: -3}, {StateID: -1}, {Mode: 7},
		{ChangedSlots: []ContainerChange{{Location: -1}}},
		{ChangedSlots: []ContainerChange{{Location: 7}, {Location: 7}}},
	} {
		if err := v.SendContainerClick(c); !errors.Is(err, ErrContainerField) {
			t.Fatalf("事务参数没有在入队前拒绝: %v", err)
		}
	}
	if !errors.Is(v.CloseContainer(256), ErrContainerField) {
		t.Fatal("旧协议关窗编号被截断")
	}
	for _, item := range []ContainerItem{
		{ItemID: 1, Count: -1}, {ItemID: -1, Count: 1}, {ItemID: 1, Count: 0},
		{ItemID: 1, Count: 1, NBT: map[string]any{"unsupported": "legacy"}},
		{ItemID: 1, Count: 1, Components: []ContainerComponent{{Type: "damage"}}},
		{ItemID: 1, Count: 1, Components: []ContainerComponent{{Type: "damage", Data: []byte{7, 8}}}},
		{ItemID: 1, Count: 1, Components: []ContainerComponent{{Type: "damage", Data: []byte{7}}}, RemovedComponents: []string{"damage"}},
	} {
		if err := v.SendContainerClick(ContainerClick{WindowID: 1, CarriedItem: item}); !errors.Is(err, ErrContainerItem) {
			t.Fatalf("无效的物品仍可发送: %v", err)
		}
	}
	for _, n := range []any{math.NaN(), math.Inf(1), 1.5, uint64(1) << 40} {
		if err := v.WindowClick(1, 0, 0, 0, ClickNormal, nil, map[string]any{"itemId": 1, "itemCount": n}); !errors.Is(err, ErrContainerItem) {
			t.Fatalf("数值被静默截断: %v", err)
		}
	}
	if err := v.CloseWindow(7); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0f, 7})
}

func TestContainerClickPhaseAndDisconnect(t *testing.T) {
	v, peer := payloadPair(t, 767)
	peer.success(767, peer.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	if err := v.SendContainerClick(ContainerClick{WindowID: 1}); !errors.Is(err, ErrPayloadPhase) {
		t.Fatalf("配置中发出点击: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
	peer.write([]byte{3})
	peer.expect([]byte{3})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := v.CloseContainer(1); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0f, 1})
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	if err := v.WindowClick(1, 2, 3, 0, ClickNormal, nil, EmptySlot()); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("断线后接受旧事务: %v", err)
	}
}

func TestContainerRejectsInvalidNBTBeforeSending(t *testing.T) {
	v, peer := payloadPair(t, 763)
	for _, value := range []any{[]any{int32(1), "mixed"}, map[string]any{"value": struct{}{}}} {
		item := ContainerItem{ItemID: 42, Count: 1, NBT: map[string]any{"data": value}}
		if err := v.SendContainerClick(ContainerClick{WindowID: 1, CarriedItem: item}); !errors.Is(err, ErrContainerItem) {
			t.Errorf("物品中的非法标签未被拒绝: %v", err)
		}
	}
	if err := v.CloseContainer(3); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0c, 3})
}
