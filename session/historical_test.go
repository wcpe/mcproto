package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

func TestLegacyActionAndTransactionBytes(t *testing.T) {
	for _, p := range []int32{4, 5} {
		v, peer := wirePair(t, p)
		if _, consumed, err := v.HandleFrame([]byte{1, 0, 0, 0, 42}); err != nil || consumed {
			t.Fatal("加入世界包必须保留给上层")
		}
		if err := v.SwingArm(0); err != nil {
			t.Fatal(err)
		}
		if err := v.OpenMountInventory(42); err != nil {
			t.Fatal(err)
		}
		if err := v.UseItem(0, 1); err != nil {
			t.Fatal(err)
		}
		if err := v.WindowClick(1, 300, 5, 0, ClickNormal, nil, nil); err != nil {
			t.Fatal(err)
		}
		if _, consumed, err := v.HandleFrame([]byte{0x32, 1, 1, 44, 0}); err != nil || !consumed {
			t.Fatal("未处理拒绝交易")
		}
		expectFrames(t, peer,
			[]byte{10, 0, 0, 0, 42, 1}, []byte{11, 0, 0, 0, 42, 7, 0, 0, 0, 0},
			append(append([]byte{8}, bytes.Repeat([]byte{255}, 12)...), 0, 0, 0),
			[]byte{14, 1, 0, 5, 0, 1, 44, 0, 255, 255}, []byte{15, 1, 1, 44, 1})
		for _, err := range []error{v.SwingArm(1), v.InteractAt(3, 1, 2, 3, 0, false), v.SwapHands(), v.StopRidingJump(42)} {
			if !errors.Is(err, profile.ErrUnsupported) {
				t.Errorf("%d 应拒绝旧版缺失动作，得到 %v", p, err)
			}
		}
	}
}

func TestModernActionBytes(t *testing.T) {
	for _, tc := range []struct {
		p    int32
		swap byte
	}{{775, 6}, {776, 6}, {777, 7}, {778, 8}, {779, 8}} {
		v, peer := wirePair(t, tc.p)
		if err := v.Attack(300, false); err != nil {
			t.Fatal(err)
		}
		if err := v.SwapHands(); err != nil {
			t.Fatal(err)
		}
		expected := [][]byte{{1, 0xac, 2}, {0x29, tc.swap, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}
		if tc.p >= 777 {
			if err := v.SwingArm(0); err != nil {
				t.Fatal(err)
			}
			expected = append(expected, []byte{0x2e})
		}
		expectFrames(t, peer, expected...)
	}
}

// 按原版的字段顺序独立造帧，避免解释器与生成器对同一个错误定义达成一致。
func TestLegacyMovementStanceAndPluginLength(t *testing.T) {
	for _, protocol := range []int32{4, 5} {
		t.Run(fmt.Sprint(protocol), func(t *testing.T) {
			v, peer := compatibilityPair(t, protocol)
			enterTestPhase(t, v.Conn, peer.nc, protocol, true)
			pose := PlayerPose{X: 8.25, Y: 64, Z: -2.5, Yaw: 90, Pitch: 12}
			want := []byte{6}
			for _, x := range []float64{8.25, 64, 65.62000000476837, -2.5} {
				want = binary.BigEndian.AppendUint64(want, math.Float64bits(x))
			}
			want = binary.BigEndian.AppendUint32(want, math.Float32bits(90))
			want = binary.BigEndian.AppendUint32(want, math.Float32bits(12))
			want = append(want, 0)
			v.OnCorrection = func(c PositionCorrection) error {
				if c.PlayerPose != pose {
					t.Fatalf("脚底坐标或朝向错误 %+v", c)
				}
				return v.ConfirmPosition(c.ID, c.PlayerPose)
			}
			serverPose := pose
			serverPose.Y = 65.62000000476837
			if _, _, err := v.HandleFrame(append(appendPose([]byte{8}, serverPose, false), 1)); err != nil {
				t.Fatal(err)
			}
			expectFrames(t, peer, want)
			if err := v.SendCustomPayload("TEST", []byte{0xaa, 0xbb}); err != nil {
				t.Fatal(err)
			}
			expectFrames(t, peer, []byte("\x17\x04TEST\x00\x02\xaa\xbb"))
			seen := 0
			v.OnCustomPayload = func(ch string, data []byte) bool {
				if ch != "TEST" || !bytes.Equal(data, []byte{0xaa, 0xbb}) {
					t.Fatal("通道名或数据错误")
				}
				seen++
				return true
			}
			if _, ok, err := v.HandleFrame([]byte("\x3f\x04TEST\x00\x02\xaa\xbb")); err != nil || !ok || seen != 1 {
				t.Fatalf("插件负载 %v", err)
			}
			if _, _, err := v.HandleFrame([]byte("\x3f\x04TEST\x00\x03\xaa\xbb")); err == nil || seen != 1 {
				t.Fatal("错误长度未拦截")
			}
			if err := v.SendCustomPayload("TEST", make([]byte, 32768)); err == nil {
				t.Fatal("超长负载会使长度回绕")
			}
		})
	}
}

func TestHistoricalKeepAliveBytes(t *testing.T) {
	for _, tc := range []struct {
		p         int32
		in, out   byte
		challenge []byte
	}{
		{4, 0, 0, []byte{0xfe, 0xfe, 0xfa, 0xce}},
		{47, 0, 0, []byte{0xac, 2}},
		{107, 0x1f, 0xb, []byte{0}},
		{338, 0x1f, 0xb, []byte{0xff, 0xff, 0xff, 0xff, 15}},
		{340, 0x1f, 0xb, []byte{7, 6, 5, 4, 3, 2, 1, 0}},
	} {
		t.Run(fmt.Sprint(tc.p), func(t *testing.T) {
			v, peer := compatibilityPair(t, tc.p)
			frame := append([]byte{tc.in}, tc.challenge...)
			for _, bad := range [][]byte{frame[:len(frame)-1], append(bytes.Clone(frame), 0)} {
				if _, _, err := v.HandleFrame(bad); err == nil {
					t.Fatalf("不应接受长度 %d", len(bad)-1)
				}
			}
			if _, ok, err := v.HandleFrame(frame); err != nil || !ok {
				t.Fatal("保活处理失败", err)
			}
			expectFrames(t, peer, append([]byte{tc.out}, tc.challenge...))
		})
	}
}

func TestHistoricalClientInformationAndChat(t *testing.T) {
	for _, tc := range []struct {
		p              int32
		settings, chat byte
		tail           []byte
	}{
		{4, 0x15, 1, []byte{0, 1}},
		{47, 0x15, 1, []byte{127}},
		{107, 4, 2, []byte{127, 1}},
		{485, 5, 3, []byte{127, 1}},
		{755, 5, 3, []byte{127, 1, 1}},
		{757, 5, 3, []byte{127, 1, 0, 1}},
	} {
		t.Run(fmt.Sprint(tc.p), func(t *testing.T) {
			v, peer := compatibilityPair(t, tc.p)
			if err := v.SendClientInformation(4); err != nil {
				t.Fatal(err)
			}
			if err := v.Chat("ok"); err != nil {
				t.Fatal(err)
			}
			if err := v.Command("list"); err != nil {
				t.Fatal(err)
			}
			expectFrames(t, peer,
				append([]byte{tc.settings, 5, 'e', 'n', '_', 'u', 's', 4, 0, 1}, tc.tail...),
				[]byte{tc.chat, 2, 'o', 'k'}, []byte{tc.chat, 5, '/', 'l', 'i', 's', 't'})
		})
	}
}

func TestHistoricalMessageChannels(t *testing.T) {
	for _, tc := range []struct {
		p    int32
		name string
		tail []byte
		kind MessageKind
	}{
		{4, "chat", nil, MessageChat},
		{47, "chat", []byte{1}, MessageSystem},
		{340, "chat", []byte{2}, MessageActionBar},
		{735, "chat", make([]byte, 17), MessageChat},
		{759, "system_chat", []byte{1}, MessageSystem},
		{759, "system_chat", []byte{2}, MessageActionBar},
	} {
		v, _ := compatibilityPair(t, tc.p)
		body := append(messageString("{\"text\":\"ok\"}"), tc.tail...)
		m, ok, err := v.DecodeMessage(tc.name, body, false)
		if err != nil || !ok || m.Kind != tc.kind || m.Text != "ok" || !m.Literal {
			t.Fatalf("%d 下行消息分类错误 %v", tc.p, err)
		}
		if _, _, err := v.DecodeMessage(tc.name, body[:len(body)-1], false); err == nil {
			t.Fatalf("%d 截断消息不应命中", tc.p)
		}
	}
	v, _ := compatibilityPair(t, 759)
	// 1.19 未带 unsignedChatContent 时取带签名的 JSON 正文，后面是发送者和空签名。
	body := append(messageString("{\"text\":\"ok\"}"), 0, 0)
	body = append(body, make([]byte, 16)...)
	body = append(body, messageString("\"sender\"")...)
	body = append(body, make([]byte, 18)...)
	if m, ok, err := v.DecodeMessage("player_chat", body, true); !ok || err != nil || m.Text != "ok" || m.Kind != MessageChat {
		t.Fatalf("1.19 聊天正文丢失 %v", err)
	}
}

func TestHistoricalLoginSuccessBoundaries(t *testing.T) {
	for _, p := range []int32{4, 578, 735, 736, 751, 754, 758} {
		w := wire.NewWriter()
		if p < 735 {
			w.String("00000000000000000000000000000001")
		} else {
			w.Write(make([]byte, 15))
			w.Byte(1)
		}
		w.String("Local")
		got, err := readLoginSuccess(wire.NewReader(w.Bytes()), p)
		if err != nil || got.UUID[15] != 1 || got.Username != "Local" {
			t.Fatalf("%d 登录成功字段错位 %v", p, err)
		}
	}
}
