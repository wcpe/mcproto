package session

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

// 手写参考包体。空槽和末尾光标在各版本并非同一种标记。
func TestLegacyContainerFields(t *testing.T) {
	for _, tc := range []struct {
		p      int32
		body   []byte
		damage int16
		state  bool
	}{
		{4, []byte{1, 0, 2, 255, 255, 0, 9, 3, 0, 5, 255, 255}, 5, false},
		{47, []byte{1, 0, 2, 255, 255, 0, 9, 3, 0, 5, 0}, 5, false},
		{393, []byte{1, 0, 2, 255, 255, 0, 9, 3, 0}, 0, false},
		{404, []byte{1, 0, 2, 0, 1, 9, 3, 0}, 0, false},
		{755, []byte{1, 0, 2, 0, 1, 9, 3, 0}, 0, false},
		{756, []byte{1, 0, 2, 0, 1, 9, 3, 0, 0}, 0, true},
	} {
		t.Run(fmt.Sprint(tc.p), func(t *testing.T) {
			v, _ := wirePair(t, tc.p)
			e, ok, err := v.DecodeContainerEvent("window_items", tc.body)
			if !ok || err != nil || e.WindowID != 1 || e.HasStateID != tc.state || len(e.Items) != 2 || !e.Items[0].Empty() || e.Items[1].ItemID != 9 || e.Items[1].Count != 3 || e.Items[1].Damage != tc.damage {
				t.Fatalf("窗口物品 %v %v", e, err)
			}
			if _, ok := e.StateFor(1); ok != tc.state {
				t.Fatal("窗口状态编号存在性不符")
			}
			for i := 0; i < len(tc.body); i++ {
				if _, _, err := v.DecodeContainerEvent("window_items", tc.body[:i]); err == nil {
					t.Fatalf("接受截断包 %d", i)
				}
			}
			if _, _, err := v.DecodeContainerEvent("window_items", append(bytes.Clone(tc.body), 0)); !errors.Is(err, ErrContainerTrailing) {
				t.Fatalf("多余字段未拒绝 %v", err)
			}
		})
	}
}

func TestLegacyWindowTypeAndTransaction(t *testing.T) {
	v, peer := wirePair(t, 4)
	e, _, err := v.DecodeContainerEvent("open_window", []byte{1, 11, 1, 'X', 3, 1, 0, 0, 0, 9})
	if err != nil || e.InventoryType != 11 || e.EntityID != 9 || string(e.Title) != "\"X\"" || !e.UseProvidedTitle {
		t.Fatalf("旧坐骑窗口 %v %v", e, err)
	}
	body := []byte{1, 0, 5, 0, 1, 44, 0, 0, 9, 3, 0, 5, 255, 255}
	want := ContainerClick{WindowID: 1, Slot: 5, TransactionID: 300, ClickedItem: ContainerItem{ItemID: 9, Count: 3, Damage: 5}}
	if err := v.SendContainerClick(want); err != nil {
		t.Fatal(err)
	}
	expectFrames(t, peer, append([]byte{14}, body...))
	got, err := v.DecodeContainerClick(body)
	if err != nil || got.StateID != 0 || got.TransactionID != 300 || got.ClickedItem.Damage != 5 || got.ClickedItem.Count != 3 {
		t.Fatalf("旧交易号或物品损伤值错误 %v %v", got, err)
	}
	want.StateID = 1
	if err := v.SendContainerClick(want); !errors.Is(err, ErrContainerField) {
		t.Fatal("旧交易不能混入状态编号")
	}
	v, _ = wirePair(t, 47)
	e, _, err = v.DecodeContainerEvent("open_window", []byte("\x01\x0bEntityHorse\x03\"A\"\x04\x00\x00\x00\x08"))
	if err != nil || e.LegacyType != "EntityHorse" || e.EntityID != 8 || e.SlotCount != 4 {
		t.Fatalf("字符串类型窗口 %v %v", e, err)
	}
	v, _ = wirePair(t, 755)
	click, err := v.DecodeContainerClick([]byte{1, 0, 5, 0, 0, 1, 0, 4, 0, 0})
	if err != nil || len(click.ChangedSlots) != 1 || click.ChangedSlots[0].Location != 4 || click.StateID != 0 {
		t.Fatalf("1.17 点击错位 %v", err)
	}
}

func TestLegacyPluginAnnouncements(t *testing.T) {
	v, peer := payloadPair(t, 4)
	enterTestPhase(t, v.Conn, peer.Conn, 4, true)
	if err := v.SendCustomPayload("REGISTER", []byte("MC|Brand\x00TEST")); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte("\x17\x08REGISTER\x00\x0dMC|Brand\x00TEST"))
	if ch := v.PluginChannels().Local; len(ch) != 2 || ch[0] != "MC|Brand" || ch[1] != "TEST" {
		t.Fatalf("本地声明 %v", ch)
	}
	if err := v.SendCustomPayload("UNREGISTER", []byte("TEST")); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte("\x17\x0aUNREGISTER\x00\x04TEST"))
	if ch := v.PluginChannels().Local; len(ch) != 1 || ch[0] != "MC|Brand" {
		t.Fatalf("注销 %v", ch)
	}
	if _, _, err := v.HandleFrame([]byte("\x3f\x08REGISTER\x00\x04TEST")); err != nil {
		t.Fatal(err)
	}
	if ch := v.PluginChannels().Peer; len(ch) != 1 || ch[0] != "TEST" {
		t.Fatalf("对端声明 %v", ch)
	}
	for _, ch := range []string{"", "BAD\x00NAME", "123456789012345678901"} {
		if err := v.SendCustomPayload(ch, nil); !errors.Is(err, ErrPayloadChannel) {
			t.Fatalf("接受错误频道名 %v", err)
		}
	}
}

func TestLegacyBlockEventLayouts(t *testing.T) {
	v, _ := wirePair(t, 4)
	single := []byte{0, 0, 0, 3, 64, 0, 0, 0, 2, 9, 3}
	e, known, err := v.DecodeBlockEvent("block_change", single)
	want := BlockChange{X: 3, Y: 64, Z: 2, StateID: 147}
	if !known || err != nil || e.Change != want {
		t.Fatalf("旧版方块 %v %v", e, err)
	}
	bulk := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 4, 0x32, 64, 0, 147}
	e, known, err = v.DecodeBlockEvent("multi_block_change", bulk)
	if !known || err != nil || len(e.Changes) != 1 || e.Changes[0] != want {
		t.Fatalf("旧版批量方块 %v %v", e, err)
	}
	v, _ = wirePair(t, 754)
	ack := append(blockPositionWire(3, 64, 2), 0x93, 1, 2, 0)
	e, known, err = v.DecodeBlockEvent("acknowledge_player_digging", ack)
	if !known || err != nil || e.LegacyAck == nil || e.LegacyAck.Status != 2 || e.LegacyAck.Successful || e.Change != want {
		t.Fatalf("旧版挖掘回滚 %v %v", e, err)
	}
	ack[len(ack)-1] = 2
	if _, _, err := v.DecodeBlockEvent("acknowledge_player_digging", ack); err == nil {
		t.Fatal("旧版接受非法成功标志")
	}
}
