package session

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

func TestIDsFromRegistryUsesSemanticPacketNames(t *testing.T) {
	for _, protocol := range data.Versions {
		reg, err := version.NewRegistry().Load(protocol)
		if err != nil {
			t.Fatalf("加载协议 %d 失败: %v", protocol, err)
		}
		ids, err := IDsFromRegistry(reg, protocol)
		if err != nil {
			t.Fatalf("协议 %d 构造生存包 ID 失败: %v", protocol, err)
		}
		for name, id := range map[string]int32{
			"keepalive clientbound": ids.ClientboundKeepalive,
			"keepalive serverbound": ids.ServerboundKeepalive,
			"position clientbound":  ids.ClientboundSyncPosition,
			"teleport serverbound":  ids.ServerboundConfirmTp,
		} {
			if name == "teleport serverbound" && protocol < 107 {
				if id != -1 {
					t.Errorf("%d 旧版不能发送传送确认", protocol)
				}
				continue
			}
			if id < 0 {
				t.Errorf("协议 %d %s 得到非法包 ID %d", protocol, name, id)
			}
		}
	}
}

func TestKeepaliveEchoesValue(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 16)
	defer c.Close()
	h := NewPlayHandler(c, IDs763())

	result := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		frame := wire.NewWriterCap(16)
		frame.VarInt(0x23)
		frame.Int64(0x0102030405060708)
		w := wire.NewWriterCap(32)
		w.VarInt(int32(len(frame.Bytes())))
		w.Write(frame.Bytes())
		if _, err := server.Write(w.Bytes()); err != nil {
			result <- "服务器写入失败: " + err.Error()
			return
		}
		server.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := server.Read(buf)
		if err != nil || n == 0 {
			result <- "未收到 keepalive 回包"
			return
		}
		dec := wire.NewFrameDecoder(-1)
		frames, _ := dec.Feed(buf[:n])
		if len(frames) == 0 {
			result <- "回包无完整帧"
			return
		}
		r := wire.NewReader(frames[0])
		if r.VarInt() != 0x12 {
			result <- "回包 id 非 0x12"
			return
		}
		if r.Int64() != 0x0102030405060708 {
			result <- "keepalive 值未原样回传"
			return
		}
		result <- ""
	}()

	buf := make([]byte, 4096)
	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for time.Now().Before(deadline) && !seen {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			break
		}
		for _, f := range frames {
			consumed, err := h.HandleFrame(f)
			if err != nil {
				t.Fatalf("HandleFrame 出错: %v", err)
			}
			if !consumed {
				t.Error("keepalive 帧应被消费")
			}
			seen = true
		}
	}
	if !seen {
		t.Error("未收到服务器 keepalive")
	}
	if msg := <-result; msg != "" {
		t.Error(msg)
	}
}

func TestTeleportConfirmAndCallback(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 16)
	defer c.Close()
	var tp struct {
		x, y, z float64
		id      int32
		called  bool
	}
	h := NewPlayHandler(c, IDs763())
	h.OnTeleport = func(x, y, z float64, id int32) {
		tp.x, tp.y, tp.z, tp.id, tp.called = x, y, z, id, true
	}

	result := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		frame := wire.NewWriterCap(64)
		frame.VarInt(0x3C)
		frame.Float64(100.5)
		frame.Float64(64.0)
		frame.Float64(-200.25)
		frame.Float32(90.0)
		frame.Float32(0.0)
		frame.Byte(0)
		frame.VarInt(42)
		w := wire.NewWriterCap(80)
		w.VarInt(int32(len(frame.Bytes())))
		w.Write(frame.Bytes())
		if _, err := server.Write(w.Bytes()); err != nil {
			result <- "服务器写入失败: " + err.Error()
			return
		}
		server.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := server.Read(buf)
		if err != nil || n == 0 {
			result <- "未收到传送确认"
			return
		}
		dec := wire.NewFrameDecoder(-1)
		frames, _ := dec.Feed(buf[:n])
		if len(frames) == 0 {
			result <- "回包无完整帧"
			return
		}
		r := wire.NewReader(frames[0])
		if r.VarInt() != 0x00 {
			result <- "确认包 id 非 0x00"
			return
		}
		if r.VarInt() != 42 {
			result <- "teleport id 未原样确认"
			return
		}
		result <- ""
	}()

	buf := make([]byte, 4096)
	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for time.Now().Before(deadline) && !seen {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			break
		}
		for _, f := range frames {
			if _, err := h.HandleFrame(f); err != nil {
				t.Fatalf("HandleFrame 出错: %v", err)
			}
			seen = true
		}
	}
	if !seen {
		t.Fatal("未收到传送包")
	}
	if !tp.called {
		t.Error("OnTeleport 回调未触发")
	}
	if tp.x != 100.5 || tp.y != 64.0 || tp.z != -200.25 || tp.id != 42 {
		t.Errorf("回调参数不符: %+v", tp)
	}
	if msg := <-result; msg != "" {
		t.Error(msg)
	}
}

func TestUnknownPacketPassthrough(t *testing.T) {
	c := NewConn(nil, 16) // 无连接，仅测分发逻辑（不发送应答）
	// net.Conn 为 nil 时 Send 会 panic——绕开：只测 unknown 路径不触发发送
	h := NewPlayHandler(c, IDs763())
	var gotID int32 = -1
	h.OnUnknownPacket = func(id int32, payload []byte) { gotID = id }
	frame := wire.NewWriterCap(8)
	frame.VarInt(0x55) // 未知包
	consumed, err := h.HandleFrame(frame.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if consumed {
		t.Error("未知包不应被生存层消费")
	}
	if gotID != 0x55 {
		t.Errorf("OnUnknownPacket 收到 id = %x", gotID)
	}
}

func TestWatchdogExpiry(t *testing.T) {
	w := NewTimeoutWatchdog(50 * time.Millisecond)
	if w.Expired() {
		t.Error("刚创建不应超时")
	}
	time.Sleep(60 * time.Millisecond)
	if !w.Expired() {
		t.Error("静默超期应判超时")
	}
	w.Touch()
	if w.Expired() {
		t.Error("Touch 后不应超时")
	}
}

var _ = bytes.MinRead
