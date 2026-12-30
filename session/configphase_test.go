package session

import (
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

func readConnFrames(c *Conn, n int) ([][]byte, error) {
	buf := make([]byte, 4096)
	var out [][]byte
	for len(out) < n {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			return out, err
		}
		out = append(out, frames...)
	}
	return out[:n], nil
}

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
	defer c.Close()
	enterTestPhase(t, c, server, 765, false)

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

// TestConfigurationStartHookSendsBeforeReadLoop 首发协商必须发生在读循环之前：
// 假服务器先收到客户端主动包，才发 finish 收尾。
func TestConfigurationStartHookSendsBeforeReadLoop(t *testing.T) {
	reg, err := version.NewRegistry().Load(765)
	if err != nil {
		t.Fatalf("装载 765 失败: %v", err)
	}
	serverRaw, clientRaw := net.Pipe()
	server := NewConn(serverRaw, 16)
	client := NewConn(clientRaw, 16)
	defer server.Close()
	defer client.Close()
	enterTestPhase(t, client, serverRaw, 765, false)
	_ = serverRaw.SetDeadline(time.Now().Add(5 * time.Second))
	_ = clientRaw.SetDeadline(time.Now().Add(5 * time.Second))

	finishID, _ := reg.PacketID("configuration", "toClient", "finish_configuration")
	serverResult := make(chan error, 1)
	go func() {
		frames, err := server.ReadPayload(make([]byte, 4096))
		if err != nil {
			serverResult <- fmt.Errorf("读取首发协商失败: %w", err)
			return
		}
		if len(frames) != 1 {
			serverResult <- fmt.Errorf("首发帧数量 %d != 1", len(frames))
			return
		}
		r := wire.NewReader(frames[0])
		id := r.VarInt()
		name, _ := reg.PacketName("configuration", "toServer", id)
		channel := r.String(32767)
		data := r.Rest()
		if name != "custom_payload" || channel != "test:register" || !bytes.Equal(data, []byte{1, 2, 3}) {
			serverResult <- fmt.Errorf("首发包不符: name=%s channel=%s data=%v", name, channel, data)
			return
		}
		finish := wire.NewWriterCap(4)
		finish.VarInt(finishID)
		if err := server.Send(finish.Bytes()); err != nil {
			serverResult <- fmt.Errorf("发送 finish 失败: %w", err)
			return
		}
		// 读走 finish ack，避免 net.Pipe 上客户端写阻塞。
		if _, err := server.ReadPayload(make([]byte, 4096)); err != nil {
			serverResult <- fmt.Errorf("读取 finish ack 失败: %w", err)
			return
		}
		serverResult <- nil
	}()

	hooks := &ConfigHooks{OnStart: func(send func(string, []byte) error) error {
		return send("test:register", []byte{1, 2, 3})
	}}
	if err := TraverseConfiguration(client, reg, 765, hooks); err != nil {
		t.Fatalf("穿越失败: %v", err)
	}
	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}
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
	defer c.Close()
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
	defer c.Close()
	enterTestPhase(t, c, server, 765, false)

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

// TestConfigurationResourcePackAndCookie 覆盖 764 无 UUID 与 765+ 带 UUID
// 的资源包应答，以及 766+ 的 cookie_request 空值应答。
func TestConfigurationResourcePackAndCookie(t *testing.T) {
	for _, proto := range []int32{764, 765, 766, 768} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			reg, err := version.NewRegistry().Load(proto)
			if err != nil {
				t.Fatal(err)
			}
			serverRaw, clientRaw := net.Pipe()
			server := NewConn(serverRaw, 32)
			client := NewConn(clientRaw, 32)
			enterTestPhase(t, client, serverRaw, proto, false)
			_ = serverRaw.SetDeadline(time.Now().Add(15 * time.Second))
			_ = clientRaw.SetDeadline(time.Now().Add(15 * time.Second))
			defer server.Close()
			defer client.Close()

			packID, ok := reg.PacketID("configuration", "toClient", map[bool]string{true: "add_resource_pack", false: "resource_pack_send"}[proto >= 765])
			if !ok {
				t.Fatalf("%d 缺资源包下行包", proto)
			}
			recvID, ok := reg.PacketID("configuration", "toServer", "resource_pack_receive")
			if !ok {
				t.Fatalf("%d 缺资源包上行包", proto)
			}
			finishID, _ := reg.PacketID("configuration", "toClient", "finish_configuration")
			finishAckID, _ := reg.PacketID("configuration", "toServer", "finish_configuration")

			resourceUUID := [16]byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f}
			pack := wire.NewWriterCap(128)
			pack.VarInt(packID)
			if proto >= 765 {
				pack.Write(resourceUUID[:])
			}
			pack.String("https://example.invalid/pack.zip")
			pack.String("digest")
			pack.Bool(false)
			pack.Bool(false)

			serverErr := make(chan error, 1)
			go func() {
				fail := func(format string, args ...any) {
					serverErr <- fmt.Errorf(format, args...)
				}
				if err := server.Send(pack.Bytes()); err != nil {
					fail("发送资源包失败: %v", err)
					return
				}
				frames, err := readConnFrames(server, 2)
				if err != nil {
					fail("读取资源包应答失败: %v", err)
					return
				}
				wantStatus := []int32{3, 0}
				for i, frame := range frames {
					r := wire.NewReader(frame)
					if r.VarInt() != recvID {
						fail("资源包应答 %d 包 id 错误: %x", i, frame)
						return
					}
					if proto >= 765 {
						if got := r.Bytes(16); !bytes.Equal(got, resourceUUID[:]) {
							fail("资源包应答 UUID = %x，期望 %x", got, resourceUUID)
							return
						}
					}
					if got := r.VarInt(); got != wantStatus[i] || r.Remaining() != 0 {
						fail("资源包应答 %d status=%d rem=%d", i, got, r.Remaining())
						return
					}
				}
				if proto >= 766 {
					req, ok := reg.PacketID("configuration", "toClient", "cookie_request")
					if !ok {
						fail("766+ 缺 cookie_request")
						return
					}
					cw := wire.NewWriterCap(32)
					cw.VarInt(req)
					cw.String("session")
					if err := server.Send(cw.Bytes()); err != nil {
						fail("发送 cookie_request 失败: %v", err)
						return
					}
					cf, err := readConnFrames(server, 1)
					if err != nil {
						fail("读取 cookie_response 失败: %v", err)
						return
					}
					respID, _ := reg.PacketID("configuration", "toServer", "cookie_response")
					r := wire.NewReader(cf[0])
					if r.VarInt() != respID || r.String(64) != "session" || r.Bool() || r.Remaining() != 0 {
						fail("cookie_response 载荷错误: %x", cf[0])
						return
					}
				}
				fw := wire.NewWriterCap(8)
				fw.VarInt(finishID)
				if err := server.Send(fw.Bytes()); err != nil {
					fail("发送 finish 失败: %v", err)
					return
				}
				fin, err := readConnFrames(server, 1)
				if err != nil {
					fail("读取 finish ack 失败: %v", err)
					return
				}
				if len(fin[0]) != 1 || int32(fin[0][0]) != finishAckID {
					fail("finish ack = %x，期望 %d", fin[0], finishAckID)
					return
				}
				serverErr <- nil
			}()

			if err := TraverseConfiguration(client, reg, proto, nil); err != nil {
				t.Fatalf("穿越失败: %v", err)
			}
			if err := <-serverErr; err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestConfigurationCodeOfConduct 验证 773+ 行为准则下发必须回空包确认，
// 否则服务器停在配置阶段等待客户端。
func TestConfigurationCodeOfConduct(t *testing.T) {
	for _, proto := range []int32{773, 774} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			reg, err := version.NewRegistry().Load(proto)
			if err != nil {
				t.Fatal(err)
			}
			serverRaw, clientRaw := net.Pipe()
			server := NewConn(serverRaw, 32)
			client := NewConn(clientRaw, 32)
			enterTestPhase(t, client, serverRaw, proto, false)
			_ = serverRaw.SetDeadline(time.Now().Add(10 * time.Second))
			_ = clientRaw.SetDeadline(time.Now().Add(10 * time.Second))
			defer server.Close()
			defer client.Close()

			codeID, ok := reg.PacketID("configuration", "toClient", "code_of_conduct")
			if !ok {
				t.Fatalf("%d 缺 code_of_conduct", proto)
			}
			acceptID, ok := reg.PacketID("configuration", "toServer", "accept_code_of_conduct")
			if !ok {
				t.Fatalf("%d 缺 accept_code_of_conduct", proto)
			}
			finishID, _ := reg.PacketID("configuration", "toClient", "finish_configuration")
			finishAckID, _ := reg.PacketID("configuration", "toServer", "finish_configuration")

			serverErr := make(chan error, 1)
			go func() {
				w := wire.NewWriterCap(64)
				w.VarInt(codeID)
				w.String("遵守服务器行为准则")
				if err := server.Send(w.Bytes()); err != nil {
					serverErr <- fmt.Errorf("发送 code_of_conduct 失败: %w", err)
					return
				}
				frames, err := readConnFrames(server, 1)
				if err != nil {
					serverErr <- fmt.Errorf("读取 accept_code_of_conduct 失败: %w", err)
					return
				}
				r := wire.NewReader(frames[0])
				if r.VarInt() != acceptID || r.Remaining() != 0 {
					serverErr <- fmt.Errorf("accept_code_of_conduct 载荷错误: %x", frames[0])
					return
				}

				fw := wire.NewWriterCap(8)
				fw.VarInt(finishID)
				if err := server.Send(fw.Bytes()); err != nil {
					serverErr <- fmt.Errorf("发送 finish_configuration 失败: %w", err)
					return
				}
				fin, err := readConnFrames(server, 1)
				if err != nil {
					serverErr <- fmt.Errorf("读取 finish ack 失败: %w", err)
					return
				}
				if len(fin[0]) != 1 || int32(fin[0][0]) != finishAckID {
					serverErr <- fmt.Errorf("finish ack = %x，期望 %d", fin[0], finishAckID)
					return
				}
				serverErr <- nil
			}()

			if err := TraverseConfiguration(client, reg, proto, nil); err != nil {
				t.Fatalf("穿越失败: %v", err)
			}
			if err := <-serverErr; err != nil {
				t.Fatal(err)
			}
		})
	}
}
