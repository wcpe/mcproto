package session

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

// fakeLoginServer 实现最小协议应答：读握手与登录开始，按需下发
// set compression 或直接 login success。脚本化行为由脚本函数注入。
func fakeLoginServer(t *testing.T, script func(conn net.Conn, rd *wire.Reader, frames [][]byte)) (string, func()) {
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
				dec := wireDecoderForTest(-1)
				buf := make([]byte, 8192)
				var all [][]byte
				for {
					n, err := c.Read(buf)
					if err != nil {
						c.Close()
						return
					}
					frames, err := dec.Feed(buf[:n])
					if err != nil {
						c.Close()
						return
					}
					all = append(all, frames...)
					if len(all) >= 2 {
						script(c, nil, all[:2])
						return
					}
				}
			}(nc)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func wireDecoderForTest(threshold int) *wire.FrameDecoder {
	return wire.NewFrameDecoder(threshold)
}

// writeRawFrame 直接构造无压缩帧写入连接（测试辅助）。
func writeRawFrame(c net.Conn, payload []byte) {
	w := wire.NewWriterCap(len(payload) + 5)
	w.VarInt(int32(len(payload)))
	w.Write(payload)
	c.Write(w.Bytes())
}

func TestOfflineLoginSuccess(t *testing.T) {
	var gotHandshake struct {
		protocol int32
		address  string
		port     uint16
		next     int32
	}
	var gotUsername string
	addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, frames [][]byte) {
		// 校验握手包内容
		r := wire.NewReader(frames[0])
		id := r.VarInt()
		if id != 0x00 {
			t.Errorf("握手包 id = %x", id)
		}
		gotHandshake.protocol = r.VarInt()
		gotHandshake.address = r.String(255)
		gotHandshake.port = r.Uint16()
		gotHandshake.next = r.VarInt()

		r2 := wire.NewReader(frames[1])
		if r2.VarInt() != 0x00 {
			t.Errorf("登录开始包 id = %x", r2.VarInt())
		}
		gotUsername = r2.String(16)

		// 直接 login success：uuid + username + 0 properties
		uuid := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
		p := wire.NewWriterCap(64)
		p.VarInt(cbLoginSuccess)
		p.Write(uuid[:])
		p.String(gotUsername)
		p.VarInt(0) // properties count
		writeRawFrame(c, p.Bytes())
		c.Close()
	})
	defer stop()

	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := PerformHandshakeAndLogin(c, LoginRequest{
		ProtocolVersion: 763,
		Address:         "localhost",
		Port:            25565,
		Username:        "TestBot",
	})
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if res.Username != "TestBot" {
		t.Errorf("username = %s", res.Username)
	}
	if !bytes.Equal(res.UUID[:3], []byte{1, 2, 3}) {
		t.Errorf("uuid 前 3 字节不符: %x", res.UUID[:3])
	}
	// 验证握手内容确实上了线
	if gotHandshake.protocol != 763 || gotHandshake.address != "localhost" || gotHandshake.port != 25565 || gotHandshake.next != 2 {
		t.Errorf("握手内容不符: %+v", gotHandshake)
	}
	if gotUsername != "TestBot" {
		t.Errorf("服务器收到 username = %s", gotUsername)
	}
}

func TestLoginIDsFromRegistryUsesSemanticNames(t *testing.T) {
	for _, protocol := range data.Versions {
		reg, err := version.NewRegistry().Load(protocol)
		if err != nil {
			t.Fatalf("加载协议 %d 失败: %v", protocol, err)
		}
		ids, err := LoginIDsFromRegistry(reg, protocol)
		if err != nil {
			t.Fatalf("协议 %d 构造登录包 ID 失败: %v", protocol, err)
		}
		if ids.ClientboundSuccess < 0 || ids.ServerboundEncryptionResp < 0 || protocol >= 764 && ids.ServerboundAcknowledged < 0 {
			t.Fatalf("协议 %d 登录包 ID 不完整: %+v", protocol, ids)
		}
	}
}

func TestServerDisconnectReason(t *testing.T) {
	addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, frames [][]byte) {
		p := wire.NewWriterCap(64)
		p.VarInt(cbLoginDisconnect)
		p.String(`{"text":"离线模式禁止测试"}`)
		writeRawFrame(c, p.Bytes())
		c.Close()
	})
	defer stop()
	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = PerformHandshakeAndLogin(c, LoginRequest{
		ProtocolVersion: 763, Address: "localhost", Port: 25565, Username: "X",
	})
	if err == nil {
		t.Fatal("期望登录失败")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("离线模式禁止测试")) {
		t.Errorf("错误未含断开原因: %v", err)
	}
}

func TestEncryptionRequestError(t *testing.T) {
	addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, frames [][]byte) {
		p := wire.NewWriterCap(64)
		p.VarInt(cbLoginEncryptionReq)
		p.String("") // server id
		p.VarInt(4)  // public key len（伪）
		p.Write([]byte{1, 2, 3, 4})
		p.VarInt(4)
		p.Write([]byte{5, 6, 7, 8})
		writeRawFrame(c, p.Bytes())
		c.Close()
	})
	defer stop()
	c, err := Dial(addr, 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = PerformHandshakeAndLogin(c, LoginRequest{
		ProtocolVersion: 763, Address: "localhost", Port: 25565, Username: "X",
	})
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("正版验证")) {
		t.Errorf("期望正版验证报错, 得到 %v", err)
	}
}

func readNextClientFrame(c net.Conn, dec *wire.FrameDecoder) ([]byte, error) {
	buf := make([]byte, 4096)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		frames, err := dec.Feed(buf[:n])
		if err != nil {
			return nil, err
		}
		if len(frames) > 0 {
			return frames[0], nil
		}
	}
}

func writeLoginSuccess(c net.Conn, protocol int32, username string, uuid [16]byte) {
	p := wire.NewWriterCap(128)
	p.VarInt(cbLoginSuccess)
	p.Write(uuid[:])
	p.String(username)
	p.VarInt(2)
	p.String("textures")
	p.String("value1")
	p.Bool(true)
	p.String("sig1")
	p.String("extra")
	p.String("value2")
	p.Bool(false)
	if protocol >= 766 && protocol <= 767 {
		p.Bool(true)
	}
	if protocol >= 776 && protocol <= 779 {
		p.Write(make([]byte, 16))
	}
	if protocol >= 778 && protocol <= 779 {
		p.Byte(0)
	}
	writeRawFrame(c, p.Bytes())
}

func TestLoginSuccessParsesServerFields(t *testing.T) {
	for _, proto := range []int32{763, 764, 766, 767, 768, 774, 775, 776, 777, 778, 779} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			uuid := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
			serverDone := make(chan struct{})
			addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, frames [][]byte) {
				defer c.Close()
				defer close(serverDone)
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				writeLoginSuccess(c, proto, "ServerName", uuid)
				if proto >= 764 {
					dec := wire.NewFrameDecoder(-1)
					frame, err := readNextClientFrame(c, dec)
					if err != nil || !bytes.Equal(frame, []byte{sbLoginAcknowledged}) {
						t.Errorf("%d ack=%x err=%v", proto, frame, err)
					}
				}
			})
			defer stop()
			c, err := Dial(addr, 2*time.Second, 16)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			res, err := PerformHandshakeAndLogin(c, LoginRequest{ProtocolVersion: proto, Address: "localhost", Port: 25565, Username: "RequestName"})
			if err != nil {
				t.Fatalf("登录失败: %v", err)
			}
			select {
			case <-serverDone:
			case <-time.After(3 * time.Second):
				t.Fatal("等待服务端读取 login_acknowledged 超时")
			}
			if res.Username != "ServerName" || res.UUID != uuid {
				t.Errorf("%d 返回 %+v，期望 ServerName %x", proto, res, uuid)
			}
		})
	}
}

func TestLoginCookieRequestResponse(t *testing.T) {
	for _, proto := range []int32{766, 768, 774} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			uuid := [16]byte{9, 8, 7}
			serverDone := make(chan struct{})
			addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, frames [][]byte) {
				defer c.Close()
				defer close(serverDone)
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				req := wire.NewWriterCap(32)
				req.VarInt(cbLoginCookieRequest)
				req.String("session-cookie")
				writeRawFrame(c, req.Bytes())
				dec := wire.NewFrameDecoder(-1)
				frame, err := readNextClientFrame(c, dec)
				if err != nil {
					t.Errorf("读 cookie_response 失败: %v", err)
					return
				}
				r := wire.NewReader(frame)
				if r.VarInt() != sbLoginCookieResponse || r.String(64) != "session-cookie" || r.Bool() || r.Remaining() != 0 {
					t.Errorf("cookie_response = %x", frame)
					return
				}
				writeLoginSuccess(c, proto, "CookieOK", uuid)
				ack, err := readNextClientFrame(c, dec)
				if err != nil || !bytes.Equal(ack, []byte{sbLoginAcknowledged}) {
					t.Errorf("ack = %x err=%v", ack, err)
				}
			})
			defer stop()
			c, err := Dial(addr, 2*time.Second, 16)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			res, err := PerformHandshakeAndLogin(c, LoginRequest{ProtocolVersion: proto, Address: "localhost", Port: 25565, Username: "RequestName"})
			if err != nil || res.Username != "CookieOK" || res.UUID != uuid {
				t.Fatalf("登录返回 %+v err=%v", res, err)
			}
			select {
			case <-serverDone:
			case <-time.After(3 * time.Second):
				t.Fatal("等待服务端完成 cookie/ack 流程超时")
			}
		})
	}
}

func TestReadLoginSuccessRejectsMalformed(t *testing.T) {
	valid := func(proto int32) []byte {
		w := wire.NewWriterCap(128)
		w.Write(make([]byte, 16))
		w.String("name")
		w.VarInt(1)
		w.String("textures")
		w.String("value")
		w.Bool(false)
		if proto >= 766 && proto <= 767 {
			w.Bool(false)
		}
		return w.Bytes()
	}
	if out, err := readLoginSuccess(wire.NewReader(valid(763)), 763); err != nil || out.Username != "name" {
		t.Fatalf("合法 763 失败: %+v %v", out, err)
	}
	if _, err := readLoginSuccess(wire.NewReader(append(valid(763), 0)), 763); err == nil {
		t.Fatal("尾部多余字节应被拒绝")
	}
	if _, err := readLoginSuccess(wire.NewReader(valid(766)[:len(valid(766))-1]), 766); err == nil {
		t.Fatal("766 缺 strictErrorHandling 应被拒绝")
	}
	if _, err := readLoginSuccess(wire.NewReader(append(valid(768), 0)), 768); err == nil {
		t.Fatal("768 额外 strictErrorHandling 应被拒绝")
	}
}

func TestLoginProfileUsesHistoricalLayouts(t *testing.T) {
	tests := []struct {
		protocol int32
		remain   int
	}{
		{protocol: 47, remain: 0},
		{protocol: 758, remain: 0},
		{protocol: 759, remain: 1},
		{protocol: 760, remain: 2},
		{protocol: 761, remain: 1},
		{protocol: 763, remain: 1},
		{protocol: 764, remain: 16},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			r := wire.NewReader(encodeLoginStart("Steve", LoginProfileFor(tc.protocol)))
			if got := r.VarInt(); got != 0 {
				t.Fatalf("login start id=%d", got)
			}
			if got := r.String(16); got != "Steve" {
				t.Fatalf("username=%q", got)
			}
			if r.Err() != nil || !bytes.Equal(r.Rest(), make([]byte, tc.remain)) {
				t.Fatalf("登录开始包应带 %d 个零字节", tc.remain)
			}
		})
	}
}

func TestReadLoginSuccessHistoricalUUIDLayouts(t *testing.T) {
	var uuid [16]byte
	for i := range uuid {
		uuid[i] = byte(i + 1)
	}
	stringFrame := wire.NewWriterCap(64)
	stringFrame.String("01020304-0506-0708-090a-0b0c0d0e0f10")
	stringFrame.String("Legacy")
	legacy, err := readLoginSuccess(wire.NewReader(stringFrame.Bytes()), 47)
	if err != nil || legacy.Username != "Legacy" || legacy.UUID != uuid {
		t.Fatalf("旧版 login success=%+v err=%v", legacy, err)
	}

	rawFrame := wire.NewWriterCap(64)
	rawFrame.Write(uuid[:])
	rawFrame.String("Modern")
	modern, err := readLoginSuccess(wire.NewReader(rawFrame.Bytes()), 756)
	if err != nil || modern.Username != "Modern" || modern.UUID != uuid {
		t.Fatalf("1.17 login success=%+v err=%v", modern, err)
	}

	propertyFrame := wire.NewWriterCap(64)
	propertyFrame.Write(uuid[:])
	propertyFrame.String("Current")
	propertyFrame.VarInt(0)
	current, err := readLoginSuccess(wire.NewReader(propertyFrame.Bytes()), 763)
	if err != nil || current.Username != "Current" || current.UUID != uuid {
		t.Fatalf("1.20 login success=%+v err=%v", current, err)
	}
}

var _ = binary.BigEndian // 占位防误删 import（测试演进期）
