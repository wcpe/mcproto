package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

func load763(t *testing.T) *schema.Registry {
	t.Helper()
	raw, err := data.Protos.ReadFile("protos/763.json")
	if err != nil {
		t.Fatalf("数据缺失: %v", err)
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	return reg
}

func load4(t *testing.T) *schema.Registry {
	t.Helper()
	raw, err := data.Protos.ReadFile("protos/4.json")
	if err != nil {
		t.Fatalf("数据缺失: %v", err)
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	return reg
}

// 版本无关 keepalive：763 客户端 0x23 进、0x12 同值出。
func TestVersionedKeepaliveEcho(t *testing.T) {
	reg := load763(t)
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	conn := NewConn(client, 64)
	vc := NewVersionedConn(conn, reg, 763)

	// 服务端发 clientbound keepalive 0x23 + i64 值
	go func() {
		w := wire.NewWriterCap(16)
		w.VarInt(0x23)
		w.Int64(424242)
		frame := append([]byte{byte(len(w.Bytes()))}, w.Bytes()...)
		server.Write(frame)
	}()

	rbuf := make([]byte, 4096)
	payloads, err := conn.ReadPayload(rbuf)
	if err != nil || len(payloads) == 0 {
		t.Fatalf("读包失败: %v n=%d", err, len(payloads))
	}
	payload := payloads[0]
	done := make(chan struct{})
	go func() {
		// 服务端读回 serverbound keepalive 0x12
		buf := make([]byte, 64)
		server.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := server.Read(buf)
		if err != nil {
			t.Errorf("读回应失败: %v", err)
			close(done)
			return
		}
		r := wire.NewReader(buf[1:n]) // 跳长度前缀
		if id := r.VarInt(); id != 0x12 {
			t.Errorf("回应 id %#x, 期望 0x12", id)
		}
		if v := r.Int64(); v != 424242 {
			t.Errorf("keepalive 值 %d, 期望 424242", v)
		}
		close(done)
	}()

	name, consumed, err := vc.HandleFrame(payload)
	if err != nil {
		t.Fatalf("分派失败: %v", err)
	}
	if name != "keep_alive" || !consumed {
		t.Errorf("name=%q consumed=%v", name, consumed)
	}
	<-done
}

// 版本无关传送确认：763 sync position 0x3C 触发 teleport_confirm 0x00。
func TestVersionedTeleportConfirm(t *testing.T) {
	reg := load763(t)
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	conn := NewConn(client, 64)
	var gotX, gotY, gotZ float64
	vc := NewVersionedConn(conn, reg, 763)
	vc.OnTeleport = func(x, y, z float64) { gotX, gotY, gotZ = x, y, z }

	go func() {
		// packet_position 字段: x y z f64 + yaw pitch f32 + flags u8 + teleportId varint
		w := wire.NewWriterCap(64)
		w.VarInt(0x3C)
		w.Float64(100.5)
		w.Float64(64.0)
		w.Float64(-200.25)
		w.Float32(0)
		w.Float32(0)
		w.Byte(0)
		w.VarInt(77)
		frame := append([]byte{byte(len(w.Bytes()))}, w.Bytes()...)
		server.Write(frame)
	}()

	rbuf := make([]byte, 4096)
	payloads, err := conn.ReadPayload(rbuf)
	if err != nil || len(payloads) == 0 {
		t.Fatalf("读包失败: %v n=%d", err, len(payloads))
	}
	payload := payloads[0]
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 64)
		server.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := server.Read(buf)
		if err != nil {
			t.Errorf("读确认失败: %v", err)
			close(done)
			return
		}
		r := wire.NewReader(buf[1:n])
		if id := r.VarInt(); id != 0x00 {
			t.Errorf("确认包 id %#x, 期望 0x00", id)
		}
		if tp := r.VarInt(); tp != 77 {
			t.Errorf("teleportId %d, 期望 77", tp)
		}
		close(done)
	}()

	name, consumed, err := vc.HandleFrame(payload)
	if err != nil {
		t.Fatalf("分派失败: %v", err)
	}
	t.Logf("name=%q consumed=%v", name, consumed)
	<-done
	if gotX != 100.5 || gotY != 64.0 || gotZ != -200.25 {
		t.Errorf("坐标 (%v,%v,%v)", gotX, gotY, gotZ)
	}
}

func TestLegacyPositionHasNoTeleportConfirm(t *testing.T) {
	reg := load4(t)
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn := NewConn(client, 64)
	vc := NewVersionedConn(conn, reg, 4)
	var gotX, gotY, gotZ float64
	vc.OnTeleport = func(x, y, z float64) { gotX, gotY, gotZ = x, y, z }

	id, ok := reg.PacketID("play", "toClient", "position")
	if !ok {
		t.Fatal("协议 4 缺少 position")
	}
	w := wire.NewWriterCap(64)
	w.VarInt(id)
	w.Float64(12.5)
	w.Float64(64 + 1.6200000047683716)
	w.Float64(-3.25)
	w.Float32(90)
	w.Float32(0)
	w.Bool(true)
	name, consumed, err := vc.HandleFrame(w.Bytes())
	if err != nil || !consumed || name != "position" {
		t.Fatalf("协议 4 位置包处理失败 name=%q consumed=%v err=%v", name, consumed, err)
	}
	if gotX != 12.5 || gotY != 64 || gotZ != -3.25 {
		t.Fatalf("位置回调错误 (%v,%v,%v)", gotX, gotY, gotZ)
	}
	_ = server.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var buf [32]byte
	if _, err := server.Read(buf[:]); err == nil {
		t.Fatal("协议 4 不应发送 teleport_confirm")
	}
}
