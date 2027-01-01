package session

import (
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

type testPlayer struct {
	uuid        byte
	name        string
	props       int
	chat        bool
	mode        int32
	listed      int32
	latency     int32
	display     bool
	displayComp bool
	listOrder   int32
	showHat     bool
}

func testPlayerUUID(b byte) [16]byte {
	var u [16]byte
	u[15] = b
	return u
}

func writeTestPlayers(t *testing.T, protocol int32, action byte, players []testPlayer) []byte {
	t.Helper()
	w := wire.NewWriterCap(256)
	w.Byte(action)
	w.VarInt(int32(len(players)))
	for _, p := range players {
		u := testPlayerUUID(p.uuid)
		w.Write(u[:])
		if action&1 != 0 {
			w.String(p.name)
			w.VarInt(int32(p.props))
			for i := 0; i < p.props; i++ {
				w.String("textures")
				w.String("value")
				w.Bool(i%2 == 0)
				if i%2 == 0 {
					w.String("signature")
				}
			}
		}
		if action&2 != 0 {
			w.Bool(p.chat)
			if p.chat {
				chatUUID := testPlayerUUID(p.uuid ^ 0x80)
				w.Write(chatUUID[:])
				w.Int64(123456789)
				w.VarBytes([]byte{1, 2, 3})
				w.VarBytes([]byte{4, 5})
			}
		}
		if action&4 != 0 {
			w.VarInt(p.mode)
		}
		if action&8 != 0 {
			w.VarInt(p.listed)
		}
		if action&16 != 0 {
			w.VarInt(p.latency)
		}
		if action&32 != 0 {
			w.Bool(p.display)
			if p.display {
				if protocol < 765 {
					w.String("display")
				} else if p.displayComp {
					// anonymousNbt：tag=Compound, text="ok"
					w.Write([]byte{10, 8, 0, 4, 't', 'e', 'x', 't', 0, 2, 'o', 'k', 0})
				} else {
					// anonymousNbt：tag=String, "ok"
					w.Write([]byte{8, 0, 2, 'o', 'k'})
				}
			}
		}
		if protocol == 768 && action&64 != 0 {
			w.VarInt(p.listOrder)
		}
		if protocol >= 769 && action&128 != 0 {
			w.VarInt(p.listOrder)
		}
		if protocol >= 769 && action&64 != 0 {
			w.Bool(p.showHat)
		}
	}
	return w.Bytes()
}

func TestPlayerInfoActionMatrix(t *testing.T) {
	for _, tc := range []struct {
		protocol int32
		action   byte
	}{
		{763, 0x3f}, {764, 0x3f}, {765, 0x3f}, {767, 0x3f},
		{768, 0x7f}, {769, 0xff}, {774, 0xff},
	} {
		v := VersionedConn{Protocol: tc.protocol}
		body := writeTestPlayers(t, tc.protocol, tc.action, []testPlayer{
			{uuid: 1, name: "A", props: 2, chat: true, mode: 3, listed: 2, latency: 37, display: true, displayComp: true, listOrder: 11, showHat: true},
			{uuid: 2, name: "B", props: 0, chat: false, mode: 0, listed: 0, latency: 0, display: false, listOrder: 0, showHat: false},
		})
		got, err := v.ReadPlayers(body)
		if err != nil {
			t.Fatalf("%d: %v", tc.protocol, err)
		}
		if len(got) != 2 || got[0].Name != "A" || got[1].Name != "B" ||
			got[0].UUID != testPlayerUUID(1) || got[1].UUID != testPlayerUUID(2) ||
			got[0].GameMode != 3 || got[1].GameMode != 0 || !got[0].HasGameMode || !got[1].HasGameMode {
			t.Errorf("%d: %+v", tc.protocol, got)
		}
		if _, err := v.ReadPlayers(body[:len(body)-1]); err == nil {
			t.Errorf("%d: 截断列表应被拒绝", tc.protocol)
		}
		if _, err := v.ReadPlayers(append(append([]byte(nil), body...), 0)); err == nil {
			t.Errorf("%d: 尾部多余字节应被拒绝", tc.protocol)
		}
	}
}

func TestPlayerInfoRejectsInvalidDisplayName(t *testing.T) {
	for _, proto := range []int32{765, 768, 774} {
		v := VersionedConn{Protocol: proto}
		// 仅 update_display_name，present=true 后直接给 TAG_End。
		body := []byte{0x20, 1}
		body = append(body, make([]byte, 16)...)
		body = append(body, 1, 0)
		if _, err := v.ReadPlayers(body); err == nil {
			t.Errorf("%d: 显示名 TAG_End 应被拒绝", proto)
		}
		// 截断的 compound 网络 NBT。
		bad := []byte{0x20, 1}
		bad = append(bad, make([]byte, 16)...)
		bad = append(bad, 1, 10, 8, 0, 1, 'a')
		if _, err := v.ReadPlayers(bad); err == nil {
			t.Errorf("%d: 截断显示名应被拒绝", proto)
		}
	}
}

func TestDecodePlayerInfoThroughSchema(t *testing.T) {
	for _, proto := range []int32{763, 765, 768, 774} {
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatal(err)
		}
		action := byte(0x3f)
		if proto == 768 {
			action = 0x7f
		} else if proto >= 769 {
			action = 0xff
		}
		body := writeTestPlayers(t, proto, action, []testPlayer{
			{uuid: 7, name: "Schema", props: 1, chat: true, mode: 2, listed: 2, latency: 44, display: true, listOrder: 9, showHat: true},
		})
		v := VersionedConn{Reg: reg, Protocol: proto}
		vals, ok, err := v.DecodeClientbound("player_info", body)
		if err != nil || !ok {
			t.Fatalf("%d 解码失败: ok=%v err=%v", proto, ok, err)
		}
		dataArray, ok := vals["data"].([]any)
		if !ok || len(dataArray) != 1 {
			t.Fatalf("%d data = %#v", proto, vals["data"])
		}
		entry := dataArray[0].(map[string]any)
		profile, ok := entry["player"].(map[string]any)
		if !ok || profile["name"] != "Schema" {
			t.Errorf("%d add_player 分支未解析: %#v", proto, entry)
		}
		if entry["chatSession"] == nil || entry["gamemode"] != int32(2) ||
			entry["listed"] != int32(2) || entry["latency"] != int32(44) ||
			entry["displayName"] == nil {
			t.Errorf("%d switch 字段错误: %#v", proto, entry)
		}
		if proto == 768 && entry["listPriority"] != int32(9) {
			t.Errorf("768 listPriority = %#v", entry["listPriority"])
		}
		if proto >= 769 && (entry["listPriority"] != int32(9) || entry["showHat"] != true) {
			t.Errorf("%d 769+ 字段错误: %#v", proto, entry)
		}
	}
}

func TestReadModernKickReason(t *testing.T) {
	for _, body := range [][]byte{{8, 0, 3, 'b', 'y', 'e'}, {10, 8, 0, 4, 't', 'e', 'x', 't', 0, 3, 'b', 'y', 'e', 0}} {
		if got := readReasonText(765, wire.NewReader(body)); got != "bye" {
			t.Fatalf("%x: %q", body, got)
		}
	}
}

func TestPlayerListLegacyActions(t *testing.T) {
	for _, protocol := range []int32{4, 5, 47, 107, 340, 404, 754, 755, 759, 760} {
		v := VersionedConn{Protocol: protocol}
		w := wire.NewWriterCap(50)
		if protocol <= 5 {
			w.String("Sample")
			w.Bool(true)
			w.Int16(7)
		} else {
			w.VarInt(0)
			w.VarInt(1)
			w.Write(make([]byte, 16))
			w.String("Sample")
			w.VarInt(0)
			w.VarInt(3)
			w.VarInt(22)
			w.Bool(false)
			if protocol >= 759 {
				w.Bool(false)
			}
		}
		entries, err := v.ReadPlayers(w.Bytes())
		if err != nil || len(entries) != 1 || entries[0].Name != "Sample" || (protocol > 5 && entries[0].GameMode != 3) {
			t.Fatalf("%d 旧版列表 %+v %v", protocol, entries, err)
		}
		if _, err = v.ReadPlayers(w.Bytes()[:len(w.Bytes())-1]); err == nil {
			t.Errorf("%d 截断未拒绝", protocol)
		}
		if protocol > 5 {
			entries, err = v.ReadPlayers(append([]byte{4, 1}, make([]byte, 16)...))
			if err != nil || len(entries) != 1 || !entries[0].Removed {
				t.Errorf("%d 未识别移除玩家", protocol)
			}
		}
	}
}

func TestPlayerListPriorityFlags(t *testing.T) {
	for _, p := range []int32{768, 769, 777, 778, 779} {
		flag := byte(64)
		if p >= 769 && p < 778 {
			flag = 128
		}
		body := append([]byte{flag, 1}, make([]byte, 16)...)
		got, err := (&VersionedConn{Protocol: p}).ReadPlayers(append(body, 0xac, 2))
		if err != nil || len(got) != 1 {
			t.Errorf("%d 玩家顺序位解析错误 %v", p, err)
		}
	}
}
