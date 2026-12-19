package testkit

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// MockServer 可编程假服务器：离线登录全放行 + keepalive + 可选噪声流量
// + 可选 FML3 握手验证。零依赖 schema 层——字节手工构造，作为协议实现的
// 交叉验证对端（双方都用 schema 等于自证）。
type MockServer struct {
	Addr string
	// NoisePerSec 每连接每秒噪声包数（模拟广播负载）。
	NoisePerSec int
	// Forge 模拟 FML3 握手：登录态发 S2CModList 并验证客户端应答。
	Forge bool
	// OnForgeValidation FML 验证结果回调。
	OnForgeValidation func(conn net.Conn, pass bool, detail string)

	ln          net.Listener
	forgePass   atomic.Int64
	forgeFail   atomic.Int64
	connections atomic.Int64
}

// ForgeStats FML 验证计数。
func (s *MockServer) ForgeStats() (pass, fail int64) {
	return s.forgePass.Load(), s.forgeFail.Load()
}

// Connections 历史连接数。
func (s *MockServer) Connections() int64 {
	return s.connections.Load()
}

// Listen 启动监听（后台 accept 循环）。
func (s *MockServer) Listen() error {
	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	s.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.connections.Add(1)
			go s.handle(c)
		}
	}()
	return nil
}

// Close 关闭监听（已有连接随客户端断开自然终结）。
func (s *MockServer) Close() error {
	if s.ln != nil {
		return s.ln.Close()
	}
	return nil
}

func (s *MockServer) handle(c net.Conn) {
	defer c.Close()
	if _, err := readFrame(c); err != nil { // handshake
		return
	}
	if _, err := readFrame(c); err != nil { // login start
		return
	}
	if s.Forge {
		if !s.doForgeHandshake(c) {
			return
		}
	}
	// login success 0x02: uuid + username + properties count 0
	var body []byte
	body = append(body, 0x02)
	body = append(body, make([]byte, 16)...)
	name := "mockbot"
	body = appendVarint(body, len(name))
	body = append(body, name...)
	body = appendVarint(body, 0)
	writeFrame(c, body)

	s.loop(c)
}

// doForgeHandshake 发 S2CModList 登录请求并验证应答。false=连接失败终止。
func (s *MockServer) doForgeHandshake(c net.Conn) bool {
	pkt := buildForgeModListRequest()
	writeFrame(c, pkt)
	resp, err := readFrame(c)
	if err != nil {
		return false
	}
	pass, detail := ValidateForgeReply(resp)
	if pass {
		s.forgePass.Add(1)
	} else {
		s.forgeFail.Add(1)
	}
	if s.OnForgeValidation != nil {
		s.OnForgeValidation(c, pass, detail)
	}
	return true
}

func (s *MockServer) loop(c net.Conn) {
	ka := time.NewTicker(5 * time.Second)
	defer ka.Stop()
	var noiseTick *time.Ticker
	if s.NoisePerSec > 0 {
		noiseTick = time.NewTicker(time.Second / time.Duration(s.NoisePerSec))
		defer noiseTick.Stop()
	}
	errCh := make(chan error, 1)
	go func() {
		for {
			if _, err := readFrame(c); err != nil {
				errCh <- err
				return
			}
		}
	}()
	for {
		select {
		case <-errCh:
			return
		case <-ka.C:
			kb := []byte{0x23}
			var v [8]byte
			binary.BigEndian.PutUint64(v[:], uint64(time.Now().UnixMilli()))
			kb = append(kb, v[:]...)
			writeFrame(c, kb)
		default:
			if noiseTick != nil {
				select {
				case <-noiseTick.C:
					nb := make([]byte, 100)
					nb[0] = 0x7e
					writeFrame(c, nb)
				default:
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// ---- 底层 varint 帧读写（独立实现，交叉验证）----

func appendVarint(b []byte, v int) []byte {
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

func readVarint(r io.Reader) (int, error) {
	var v int
	for i := 0; i < 5; i++ {
		var b [1]byte
		if _, err := r.Read(b[:]); err != nil {
			return 0, err
		}
		v |= int(b[0]&0x7f) << (7 * i)
		if b[0]&0x80 == 0 {
			return v, nil
		}
	}
	return v, fmt.Errorf("varint overflow")
}

func writeFrame(w io.Writer, body []byte) {
	var frame []byte
	frame = appendVarint(frame, len(body))
	frame = append(frame, body...)
	w.Write(frame)
}

func readFrame(r io.Reader) ([]byte, error) {
	l, err := readVarint(r)
	if err != nil {
		return nil, err
	}
	if l > 1<<21 {
		return nil, fmt.Errorf("帧超长 %d", l)
	}
	buf := make([]byte, l)
	_, err = io.ReadFull(r, buf)
	return buf, err
}

// BoundAddr 实际监听地址（:0 随机端口场景取用）。
func (s *MockServer) BoundAddr() net.Addr {
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}
