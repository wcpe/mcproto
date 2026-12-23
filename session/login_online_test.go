package session

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/testkit"
)

// recordingAuth 记录客户端上报的 serverId 哈希。
type recordingAuth struct {
	hash string
	err  error
}

func (a *recordingAuth) JoinServer(serverHash string) error {
	a.hash = serverHash
	return a.err
}

// TestOnlineModeLogin 全链路：RSA 加密请求 → session join →
// AES/CFB8 双向密文 → 登录成功 → play 态双向通信。
func TestOnlineModeLogin(t *testing.T) {
	srv := &testkit.MockServer{Addr: "127.0.0.1:0", OnlineMode: true}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	joined := make(chan string, 1)
	srv.OnSessionJoin = func(serverHash string) { joined <- serverHash }
	received := make(chan []byte, 1)
	reply := []byte{0x7e, 0xde, 0xad, 0xbe, 0xef}
	srv.OnServerboundFrame = func(conn net.Conn, frame []byte) {
		select {
		case received <- append([]byte(nil), frame...):
		default:
		}
		writeRawFrame(conn, reply)
	}

	c, err := Dial(srv.BoundAddr().String(), 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	auth := &recordingAuth{}
	res, err := PerformHandshakeAndLogin(c, LoginRequest{
		ProtocolVersion: 763, Address: "localhost", Port: 25565,
		Username: "OnlineBot", OnlineMode: auth,
	})
	if err != nil {
		t.Fatalf("在线模式登录失败: %v", err)
	}
	if res.Username != "mockbot" {
		t.Fatalf("登录结果 username=%q", res.Username)
	}
	if auth.hash == "" {
		t.Fatal("客户端未调用 session join")
	}
	select {
	case serverHash := <-joined:
		if serverHash != auth.hash {
			t.Fatalf("服务端独立算出的哈希 %q != 客户端上报 %q", serverHash, auth.hash)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("假服务器未完成加密握手")
	}
	if pass, fail := srv.EncryptionStats(); pass != 1 || fail != 0 {
		t.Fatalf("加密握手计数 pass=%d fail=%d", pass, fail)
	}

	// 客户端 → 服务端：密文通道上服务端仍能读出原文明文帧。
	payload := []byte{0x0d, 0x05, 'h', 'e', 'l', 'l', 'o'}
	if err := c.Send(payload); err != nil {
		t.Fatal(err)
	}
	select {
	case frame := <-received:
		if !bytes.Equal(frame, payload) {
			t.Fatalf("服务端收到明文不符: %x != %x", frame, payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("服务端未收到上行帧")
	}

	// 服务端 → 客户端：回帧经密文通道由客户端解出。
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	frames, err := c.ReadPayload(make([]byte, 4096))
	if err != nil {
		t.Fatalf("读取下行密文失败: %v", err)
	}
	if len(frames) != 1 || !bytes.Equal(frames[0], reply) {
		t.Fatalf("客户端解出的下行帧不符: %v", frames)
	}
}

// TestOnlineModeJoinFailure 验证 session join 失败时登录中止且错误可读。
func TestOnlineModeJoinFailure(t *testing.T) {
	srv := &testkit.MockServer{Addr: "127.0.0.1:0", OnlineMode: true}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	c, err := Dial(srv.BoundAddr().String(), 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	auth := &recordingAuth{err: errors.New("令牌过期")}
	_, err = PerformHandshakeAndLogin(c, LoginRequest{
		ProtocolVersion: 763, Address: "localhost", Port: 25565,
		Username: "OnlineBot", OnlineMode: auth,
	})
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("令牌过期")) {
		t.Fatalf("期望 session 验证失败错误，得到 %v", err)
	}
}
