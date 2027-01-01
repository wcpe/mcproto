package session

import (
	"bytes"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// 登录完成后立即停止 Worker 时，初始区块可能仍在到达。对端应观察到有序离场。
func TestCloseWithUnreadTCPData(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for i := 0; i < 8; i++ {
		client, err := net.DialTimeout("tcp4", ln.Addr().String(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		peer, err := ln.Accept()
		if err != nil {
			client.Close()
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		_ = client.SetDeadline(deadline)
		_ = peer.SetDeadline(deadline)
		c := NewConn(client, 4)
		data := bytes.Repeat([]byte{1, 1}, 4096)
		if _, err = peer.Write(data); err != nil {
			peer.Close()
			c.Close()
			t.Fatal(err)
		}
		// 只消费第一个字节，保证已有未读下行流量，无需依赖延时。
		var one [1]byte
		if _, err = io.ReadFull(client, one[:]); err != nil {
			peer.Close()
			c.Close()
			t.Fatal(err)
		}
		closed := make(chan error, 1)
		go func() { closed <- c.Close() }()
		_, err = peer.Read(one[:])
		if err != io.EOF {
			peer.Close()
			t.Fatalf("第 %d 次对端未收到正常 EOF，错误类型 %T", i+1, err)
		}
		if _, err = peer.Write(data); err != nil {
			peer.Close()
			t.Fatal("服务端尾帧被中断")
		}
		peer.Close()
		select {
		case err := <-closed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("未完成主动断开")
		}
	}
}

func TestCloseBoundedWhenTCPPeerStaysOpen(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := Dial(ln.Addr().String(), 2*time.Second, 4)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := ln.Accept()
	if err != nil {
		c.Close()
		t.Fatal(err)
	}
	defer peer.Close()
	read := make(chan error, 1)
	go func() { _, err := c.ReadPayload(make([]byte, 512)); read <- err }()
	done := make(chan struct{})
	go func() { c.Close(); c.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("对端没有关闭时回收超时")
	}
	if err := <-read; err != net.ErrClosed {
		t.Fatalf("关闭后仍在投递下行帧 %v", err)
	}
	if err := c.Send([]byte{1}); err != ErrConnClosed {
		t.Fatal("关闭的连接仍接受写入")
	}
}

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

// TestPushbackFramesOrdering 状态迁移回吐语义：
// 批量帧中迁移点后的帧必须保序活到下次 ReadPayload。
func TestPushbackFramesOrdering(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 8)
	defer c.Close()

	// 对端一次性写入三帧（模拟 login success + 两个 play 帧同段 flush）
	frame := func(b ...byte) []byte {
		var out []byte
		out = appendVarintT(out, len(b))
		return append(out, b...)
	}
	payload := append(append(frame(0x02), frame(0x17, 0x01)...), frame(0x17, 0x02)...)
	go func() { server.Write(payload) }()

	buf := make([]byte, 1024)
	frames, err := c.ReadPayload(buf)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if len(frames) != 3 {
		t.Fatalf("帧数 %d != 3", len(frames))
	}
	// 消费首帧（login success），剩余两帧回吐——模拟迁移点语义
	c.PushbackFrames(frames[1:])

	// 回吐批须立即交付且不得等 socket 新字节——net.Pipe 无新数据时
	// 若实现仍先 Read 阻塞，本断言会因超时失败（真机实证 2.5s+ 滞留）。
	type result struct {
		frames [][]byte
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		f, err := c.ReadPayload(buf)
		resCh <- result{f, err}
	}()
	select {
	case res := <-resCh:
		if res.err != nil {
			t.Fatalf("二次读取失败: %v", res.err)
		}
		if len(res.frames) != 2 {
			t.Fatalf("回吐批帧数 %d != 2", len(res.frames))
		}
		for i, want := range []byte{0x01, 0x02} {
			if len(res.frames[i]) < 2 || res.frames[i][1] != want {
				t.Errorf("回吐帧 %d 乱序: %x 期望末字节 %#x", i, res.frames[i], want)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("回吐批被 nc.Read 阻塞卡住——迁移点后帧滞留缺陷回归")
	}

	// 后续新帧按序正常交付
	go func() { server.Write(frame(0x17, 0x03)) }()
	frames3, err := c.ReadPayload(buf)
	if err != nil {
		t.Fatalf("三次读取失败: %v", err)
	}
	if len(frames3) != 1 || len(frames3[0]) < 2 || frames3[0][1] != 0x03 {
		t.Fatalf("新帧交付异常: %x", frames3)
	}
}

func appendVarintT(b []byte, v int) []byte {
	for {
		x := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			x |= 0x80
		}
		b = append(b, x)
		if v == 0 {
			return b
		}
	}
}
