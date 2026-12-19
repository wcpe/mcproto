package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

func frameBytes(payloads ...[]byte) []byte {
	out := []byte{}
	for _, p := range payloads {
		w := wire.NewWriterCap(len(p) + 8)
		w.VarInt(int32(len(p)))
		w.Write(p)
		out = append(out, w.Bytes()...)
	}
	return out
}

// TestConfigurationTraversal765 验证 765 configuration 阶段穿越：
// 假服务器发 registry_data+keepalive+custom_payload+finish，
// 客户端须回声 keepalive、应答 custom_payload、回 finish ack 后返回。
func TestConfigurationTraversal765(t *testing.T) {
	reg, err := version.NewRegistry().Load(765)
	if err != nil {
		t.Fatalf("装载 765 失败: %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 16)

	finishID, _ := reg.PacketID("configuration", "toClient", "finish_configuration")
	keepID, _ := reg.PacketID("configuration", "toClient", "keep_alive")
	payloadID, _ := reg.PacketID("configuration", "toClient", "custom_payload")

	// 服务端：读循环全程后台运行（net.Pipe 同步语义防死锁——
	// 客户端回声与服务器写互相等待是经典坑），写帧用独立短延迟后注入。
	readDone := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 4096)
		server.SetReadDeadline(time.Now().Add(3 * time.Second))
		got := []byte{}
		for {
			n, err := server.Read(buf)
			if err != nil {
				break
			}
			got = append(got, buf[:n]...)
		}
		readDone <- got
	}()
	go func() {
		kw := wire.NewWriterCap(16)
		kw.VarInt(keepID)
		kw.Write([]byte{1, 2, 3, 4, 5, 6, 7, 8}) // keepalive long

		cw := wire.NewWriterCap(32)
		cw.VarInt(payloadID)
		cw.String("test:negotiate")
		cw.Write([]byte{9, 9})

		fw := wire.NewWriterCap(4)
		fw.VarInt(finishID)

		server.Write(frameBytes(kw.Bytes(), cw.Bytes(), fw.Bytes()))
		// 写完不立刻关——等客户端 finish ack 应答流走完
		time.Sleep(300 * time.Millisecond)
		server.Close()
	}()

	var payloadSeen string
	hooks := &ConfigHooks{
		OnPayload: func(channel string, data []byte, send func(ch string, payload []byte) error) ([]byte, bool) {
			payloadSeen = channel
			return []byte{7, 7}, true
		},
	}
	if err := TraverseConfiguration(c, reg, 765, hooks); err != nil {
		t.Fatalf("穿越失败: %v", err)
	}
	if payloadSeen != "test:negotiate" {
		t.Errorf("custom_payload 未分派: %q", payloadSeen)
	}

	select {
	case got := <-readDone:
		// 断言客户端发出了 keepalive 回声与 finish ack 与 custom_payload 应答
		keepAckID, _ := reg.PacketID("configuration", "toServer", "keep_alive")
		finAckID, _ := reg.PacketID("configuration", "toServer", "finish_configuration")
		outPayloadID, _ := reg.PacketID("configuration", "toServer", "custom_payload")
		if !containsByte(got, byte(keepAckID)) {
			t.Errorf("缺 keepalive 回声")
		}
		if !containsByte(got, byte(finAckID)) {
			t.Errorf("缺 finish ack")
		}
		if !containsByte(got, byte(outPayloadID)) {
			t.Errorf("缺 custom_payload 应答")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("服务端未收到客户端应答")
	}
}

func containsByte(b []byte, v byte) bool {
	for _, x := range b {
		if x == v {
			return true
		}
	}
	return false
}

// TestConfigurationSkipPre765 765 以下版本直接返回无操作。
func TestConfigurationSkipPre765(t *testing.T) {
	reg, err := version.NewRegistry().Load(763)
	if err != nil {
		t.Fatalf("装载 763 失败: %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 16)
	if err := TraverseConfiguration(c, reg, 763, nil); err != nil {
		t.Fatalf("765 以下应直接通过: %v", err)
	}
}

// TestConfigurationDisconnect 服务端 configuration 阶段踢出须报错。
func TestConfigurationDisconnect(t *testing.T) {
	reg, err := version.NewRegistry().Load(765)
	if err != nil {
		t.Fatalf("装载 765 失败: %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 16)

	disID, _ := reg.PacketID("configuration", "toClient", "disconnect")
	go func() {
		defer server.Close()
		w := wire.NewWriterCap(32)
		w.VarInt(disID)
		w.String(`{"text":"bye"}`)
		server.Write(frameBytes(w.Bytes()))
	}()
	if err := TraverseConfiguration(c, reg, 765, nil); err == nil {
		t.Fatalf("disconnect 应报错")
	}
}
