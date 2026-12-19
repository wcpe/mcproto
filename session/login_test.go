package session

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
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

var _ = binary.BigEndian // 占位防误删 import（测试演进期）
