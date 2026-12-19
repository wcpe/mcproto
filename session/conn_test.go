package session

import (
	"bytes"
	"net"
	"sync"
	"testing"
	"time"
)

// echoServer 启动一个把收到的字节原样写回的 TCP 服务，返回地址与关闭函数。
func echoServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if err != nil {
						c.Close()
						return
					}
					if _, err := c.Write(buf[:n]); err != nil {
						c.Close()
						return
					}
				}
			}(nc)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func TestSendReceiveRoundtrip(t *testing.T) {
	addr, stop := echoServer(t)
	defer stop()
	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	payload := []byte{0x01, 0x02, 0x03, 0x04}
	if err := c.Send(payload); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) > 0 {
			if !bytes.Equal(frames[0], payload) {
				t.Fatalf("回显载荷不符: %x", frames[0])
			}
			return
		}
	}
	t.Fatal("超时未收到回显")
}

func TestSendAfterCloseReturnsErrorNotPanic(t *testing.T) {
	addr, stop := echoServer(t)
	defer stop()
	// 并发写与关闭竞态压测：go-mc 在此场景 panic，我们必须返回错误
	for round := 0; round < 200; round++ {
		c, err := Dial(addr, 2*time.Second, 4)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				err := c.Send([]byte{byte(i)})
				if err != nil && err != ErrConnClosed && err != ErrQueueFull {
					t.Errorf("意外错误类型: %v", err)
					return
				}
			}
		}()
		c.Close()
		wg.Wait()
		// 关闭后写入必须返回错误
		if err := c.Send([]byte{0x01}); err != ErrConnClosed {
			t.Errorf("第 %d 轮：关闭后 Send = %v, 期望 ErrConnClosed", round, err)
		}
	}
}

func TestQueueFullReturnsError(t *testing.T) {
	// 用不消费的连接填满队列：net.Pipe 对端不读
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 2)
	defer c.Close()
	// net.Pipe 写阻塞，第一个帧卡住写循环，随后 2 个占满队列，第 4 个必须 QueueFull
	var lastErr error
	for i := 0; i < 10; i++ {
		lastErr = c.Send(bytes.Repeat([]byte{0x42}, 100))
		if lastErr == ErrQueueFull {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("队列满未触发，最后错误: %v", lastErr)
}

func TestFrameDecodableAfterCompressionSwitch(t *testing.T) {
	addr, stop := echoServer(t)
	defer stop()
	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetCompression(32) // 阈值 32 字节
	payload := bytes.Repeat([]byte{0xAA}, 200)
	if err := c.Send(payload); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) > 0 {
			if !bytes.Equal(frames[0], payload) {
				t.Fatalf("压缩态回显不符")
			}
			return
		}
	}
	t.Fatal("压缩态超时未收到回显")
}

func TestCloseIdempotent(t *testing.T) {
	addr, stop := echoServer(t)
	defer stop()
	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	c.Close() // 第二次不得 panic/死锁
	if !c.Closed() {
		t.Error("Closed() 应为 true")
	}
}
