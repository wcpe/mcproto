package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

func compatibilityPair(t *testing.T, protocol int32) (*VersionedConn, *Conn) {
	t.Helper()
	reg, err := version.NewRegistry().LoadImported(protocol)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	deadline := time.Now().Add(4 * time.Second)
	_ = a.SetDeadline(deadline)
	_ = b.SetDeadline(deadline)
	client, server := NewVersionedConn(NewConn(a, 16), reg, protocol), NewConn(b, 16)
	t.Cleanup(func() { client.Close(); server.Close() })
	return client, server
}

// 包号和字段取自 26.4/26.4.1 原版 ConfigurationProtocols、GameProtocols 和传送确认编码器。
// 对端在收到空的已知包列表之前绝不发送完成通知，避免错误表也能越过配置阶段。
func TestConfigurationKnownPacksAndPose26(t *testing.T) {
	for _, protocol := range []int32{778, 779} {
		t.Run(fmt.Sprint(protocol), func(t *testing.T) {
			v, peer := compatibilityPair(t, protocol)
			enterTestPhase(t, v.Conn, peer.nc, protocol, false)
			result := make(chan error, 1)
			go func() { result <- TraverseConfiguration(v.Conn, v.Reg, protocol, nil) }()
			expectFrames(t, peer, []byte("\x02\x12minecraft:mod_list\x00"))
			for _, frame := range [][]byte{
				[]byte("\x0d\x01\x11minecraft:vanilla"),
				[]byte("\x0f\x01\x09minecraft\x04core\x0626.4.1"),
				{0x04, 1, 2, 3, 4, 5, 6, 7, 8},
			} {
				if err := peer.Send(frame); err != nil {
					t.Fatal(err)
				}
			}
			expectFrames(t, peer, []byte{7, 0}, []byte{4, 1, 2, 3, 4, 5, 6, 7, 8})
			if err := peer.Send([]byte{3}); err != nil {
				t.Fatal(err)
			}
			expectFrames(t, peer, []byte{3})
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			old := PlayerPose{X: 10, Y: 60, Z: 9, Yaw: 80, Pitch: 5}
			target := PlayerPose{X: 12, Y: 60, Z: -3, Yaw: 90, Pitch: -5}
			v.OnCorrection = func(c PositionCorrection) error { return v.ConfirmPosition(c.ID, c.Resolve(old, protocol)) }
			raw := appendPose([]byte{0x4a, 0xac, 2}, PlayerPose{X: 2, Y: 60, Z: -3, Yaw: 10, Pitch: -5}, true)
			if name, handled, err := v.HandleFrame(binary.BigEndian.AppendUint32(raw, 9)); err != nil || !handled || name != "position" {
				t.Fatalf("校正分派错误 %s %v", name, err)
			}
			expectFrames(t, peer, appendPose([]byte{0, 0xac, 2}, target, false))
			if err := v.ConfirmTeleport(300); err == nil {
				t.Fatal("不应发送缺少姿态的确认帧")
			}
			if _, _, err := v.HandleFrame([]byte{0x2e, 1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
				t.Fatal(err)
			}
			expectFrames(t, peer, []byte{0x1c, 1, 2, 3, 4, 5, 6, 7, 8})
			if protocol == 779 {
				err := v.SendPlay("set_game_rule", map[string]any{"entries": []any{map[string]any{"id": int32(300), "value": "true"}}})
				if err != nil {
					t.Fatal(err)
				}
				expectFrames(t, peer, []byte("\x3a\x01\xac\x02\x04true"))
			}
		})
	}
}

// 只有确认帧沿用原格式。阈值 1 还能区分真实协商与误用默认阈值 256。
func TestLoginOptionsCompressionBoundary(t *testing.T) {
	for _, tc := range []struct{ separate, explicit bool }{{false, true}, {true, true}, {true, false}, {false, false}} {
		t.Run(fmt.Sprintf("separate=%t/explicit=%t", tc.separate, tc.explicit), func(t *testing.T) {
			// 独立选项包必须由默认协议注册表找到，不能沿用 763 的编号表。
			v, peer := compatibilityPair(t, 779)
			var ids *LoginPacketIDs
			if tc.explicit {
				explicit, err := LoginIDsFromRegistry(v.Reg, 779)
				if err != nil {
					t.Fatal(err)
				}
				ids = &explicit
			}
			result := make(chan error, 1)
			go func() {
				_, err := PerformHandshakeAndLogin(v.Conn, LoginRequest{ProtocolVersion: 779, Address: "localhost", Username: "Probe", PacketIDs: ids})
				if err == nil {
					err = v.SendClientInformation(4)
				}
				result <- err
			}()
			if _, err := readConnFrames(peer, 2); err != nil {
				t.Fatal(err)
			}
			if err := peer.Send([]byte{3, 1}); err != nil {
				t.Fatal(err)
			}
			options := byte(2)
			if tc.separate {
				if err := peer.Send([]byte{6, 2}); err != nil {
					t.Fatal(err)
				}
				expectFrames(t, peer, []byte{5})
				peer.SetCompression(1)
				options = 0
			}
			success := append([]byte{2}, make([]byte, 16)...)
			success = append(success, "\x05Probe\x00"...)
			success = append(success, make([]byte, 16)...)
			if err := peer.Send(append(success, options)); err != nil {
				t.Fatal(err)
			}
			// 逐帧读取，不能用旧阈值拆开同批的下一帧。
			frames, err := peer.readFrames(make([]byte, 1024), true)
			if err != nil || len(frames) != 1 || !bytes.Equal(frames[0], []byte{3}) {
				t.Fatalf("确认帧格式错误 %v", err)
			}
			peer.SetCompression(1)
			expectFrames(t, peer, []byte("\x00\x05en_us\x04\x00\x01\x7f\x01\x00\x01\x00"))
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSendSyncNotLostInBatch(t *testing.T) {
	v, peer := compatibilityPair(t, 779)
	// 暂停编码，让普通帧与同步确认同时位于队列中。
	v.encMu.Lock()
	first := v.Send([]byte{1})
	end := time.Now().Add(2 * time.Second)
	for len(v.queue) != 0 && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	done := make(chan error, 1)
	go func() { done <- v.SendSync([]byte{2}) }()
	for len(v.queue) != 1 && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	queued := len(v.queue)
	v.encMu.Unlock()
	if first != nil || queued != 1 {
		t.Fatalf("未能构造同步帧排在普通帧之后的条件：%v, 队列长度 %d", first, queued)
	}
	expectFrames(t, peer, []byte{1}, []byte{2})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("合批丢失了同步写入回执")
	}
}

func TestSendSyncReleasesWaiterOnWriteError(t *testing.T) {
	v, peer := compatibilityPair(t, 779)
	peer.Close()
	done := make(chan error, 1)
	go func() { done <- v.SendSync([]byte{2}) }()
	select {
	case err := <-done:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("同步写入错误 %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("写循环退出后仍在等待回执")
	}
}

// 同一个包号可能在不同版本表示不同动作，不能混用已绑定协议的注册表。
func TestRegistryVersionMismatch(t *testing.T) {
	reg, err := version.NewRegistry().Load(4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoginIDsFromRegistry(reg, 779); !errors.Is(err, ErrPayloadProtocol) {
		t.Errorf("登录入口接受了错配的注册表，得到 %v", err)
	}
	if _, err := IDsFromRegistry(reg, 779); !errors.Is(err, ErrPayloadProtocol) {
		t.Errorf("游戏入口接受了错配的注册表，得到 %v", err)
	}
}

func TestLoginRejectsAbsentPacketSentinel(t *testing.T) {
	v, peer := payloadPair(t, 4)
	ids, err := LoginIDsFromRegistry(v.Reg, 4)
	if err != nil || ids.ClientboundSetCompression != -1 {
		t.Fatal("1.7 不应有压缩协商")
	}
	done := peer.login(v.Conn, LoginRequest{ProtocolVersion: 4, PacketIDs: &ids})
	// 负包号只用于标记包表缺项。紧随其后的完整登录成功帧不能让错误被忽略。
	absent := []byte{255, 255, 255, 255, 15}
	success := append([]byte{2, 32}, bytes.Repeat([]byte{'0'}, 32)...)
	peer.write(append(absent, absent...), append(success, "\x05Probe"...))
	if err := <-done; !errors.Is(err, ErrPayloadMalformed) || v.State() == StatePlay {
		t.Fatalf("负包号未被拒绝，状态 %v，错误 %v", v.State(), err)
	}
}

func TestFailedWriteBarrierClosesSession(t *testing.T) {
	v, peer := compatibilityPair(t, 763)
	// 模拟应答前已读到下一帧的长度前缀。切换失败后不能再向无人消费的写队列提交。
	if _, err := v.dec.Feed([]byte{2}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- v.SendEncryptionResponse([]byte{1}, make([]byte, 16)) }()
	expectFrames(t, peer, []byte{1})
	if err := <-result; err == nil {
		t.Fatal("没有报告切换失败")
	}
	select {
	case <-v.writeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("写循环未停止")
	}
	if !v.Closed() || v.State() != StateClosed || v.WriteError() == nil || !errors.Is(v.Send([]byte{2}), ErrConnClosed) {
		t.Fatalf("写循环退出后仍可发送或丢失错误，状态 %v", v.State())
	}
}
