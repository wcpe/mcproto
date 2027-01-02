package testkit

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"

	"github.com/wcpe/mcproto/profile"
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
	// OnlineMode 模拟正版验证：RSA 加密请求、校验应答、AES/CFB8 密文。
	// 仅模拟仍使用传统验证器的协议，测试不访问外部会话服务。
	OnlineMode bool
	// Configuration 模拟普通 Paper/Folia 的 configuration 阶段：
	// 764+ 登录成功后下发 finish_configuration，不主动发 Forge/NeoForge 握手。
	// 用于验证 mod 客户端画像对 vanilla 服务端的兼容，而非模拟 mod 服务端。
	Configuration bool
	// KnownPacks 要求客户端先应答数据包清单，再完成配置。
	KnownPacks bool
	// OnSessionJoin 客户端完成 session join 时回调 serverId 哈希
	// （假服务器在此替代 Mojang session server 的角色）。
	OnSessionJoin func(serverHash string)
	// OnForgeValidation FML 验证结果回调。
	OnForgeValidation func(conn net.Conn, pass bool, detail string)
	// ModContent 模拟 mock mod 内容流量：play 态向客户端发
	// testmod:sync ping（custom_payload 字节手工构造），验证 pong 应答。
	// 由独立的对端编号表选择包号。
	ModContent bool
	// OnModValidation mod 内容验证结果回调。
	OnModValidation func(conn net.Conn, pass bool, detail string)
	// OnConfigurationFrame 观察配置阶段上行帧，避免与 play 阶段的同号包混淆。
	OnConfigurationFrame func(conn net.Conn, frame []byte)
	// OnServerboundFrame 只观察 play 阶段上行帧。观察回调在读循环内同步调用，不得阻塞。
	OnServerboundFrame func(conn net.Conn, frame []byte)

	ln             net.Listener
	forgePass      atomic.Int64
	forgeFail      atomic.Int64
	modPass        atomic.Int64
	modFail        atomic.Int64
	encryptionPass atomic.Int64
	encryptionFail atomic.Int64
	connections    atomic.Int64
}

// ModStats mod 内容验证计数。
func (s *MockServer) ModStats() (pass, fail int64) {
	return s.modPass.Load(), s.modFail.Load()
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
	handshake, err := readFrame(c)
	if err != nil { // handshake
		return
	}
	protocol := protocolFromHandshake(handshake)
	if _, ok := playProtocols[protocol]; !ok {
		return
	}
	if _, err := readFrame(c); err != nil { // login start
		return
	}
	if s.OnlineMode {
		encrypted := s.doEncryption(c, protocol)
		if encrypted == nil {
			return
		}
		c = encrypted
	}
	if s.Forge {
		if !s.doForgeHandshake(c) {
			return
		}
	}
	// login success 前缀从字符串 UUID 切换到原始 16 字节，后缀按版本逐项出现。
	body := []byte{2}
	layout := profile.For(protocol)
	if layout.StringUUID {
		uuid := "00000000-0000-0000-0000-000000000000"
		if protocol == 4 {
			uuid = "00000000000000000000000000000000"
		}
		body = append(appendVarint(body, len(uuid)), uuid...)
	} else {
		body = append(body, make([]byte, 16)...)
	}
	name := "mockbot"
	body = append(appendVarint(body, len(name)), name...)
	if layout.ProfileProperties {
		body = append(body, 0)
	}
	if layout.StrictErrors {
		body = append(body, 0)
	}
	if layout.SessionID {
		body = append(body, make([]byte, 16)...)
	}
	if layout.LoginOptions {
		body = append(body, 0)
	}
	writeFrame(c, body)

	if s.Configuration && layout.Configuration && !s.traverseConfiguration(c, protocol) {
		return
	}
	s.loop(c, protocol)
}

func protocolFromHandshake(frame []byte) int32 {
	id, n := consumeVarint(frame)
	if n <= 0 || id != 0 {
		return 0
	}
	value, n := consumeVarint(frame[n:])
	if n <= 0 {
		return 0
	}
	return int32(value)
}

func (s *MockServer) traverseConfiguration(c net.Conn, protocol int32) bool {
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	defer c.SetDeadline(time.Time{})
	// 766 起登录确认和配置完成确认的包号都是 0x03，必须分阶段分别读取。
	loginAck, err := readFrame(c)
	if err != nil || len(loginAck) != 1 || loginAck[0] != 0x03 {
		return false
	}
	finishID := byte(0x02)
	if profile.For(protocol).KnownPacks {
		finishID = 0x03
	}
	awaitPacks := s.KnownPacks && profile.For(protocol).KnownPacks
	if awaitPacks {
		packs := byte(14)
		if profile.KnownPacksV2(protocol) {
			packs = 15
		}
		writeFrame(c, []byte{packs, 0})
	} else {
		writeFrame(c, []byte{finishID})
	}
	for {
		frame, err := readFrame(c)
		if err != nil || len(frame) == 0 {
			return false
		}
		if s.OnConfigurationFrame != nil {
			s.OnConfigurationFrame(c, frame)
		}
		if awaitPacks && frame[0] == 7 {
			if len(frame) != 2 || frame[1] != 0 {
				return false
			}
			awaitPacks = false
			writeFrame(c, []byte{finishID})
			continue
		}
		if frame[0] == finishID {
			if awaitPacks {
				return false
			}
			return len(frame) == 1
		}
	}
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

func keepAliveFrame(protocol int32, now int64) []byte {
	body := []byte{playProtocols[protocol].keepAlive}
	switch {
	case protocol <= 5:
		return binary.BigEndian.AppendUint32(body, uint32(now))
	case profile.VarIntKeepAlive(protocol):
		return appendVarint(body, int(now&0x7fffffff))
	default:
		return binary.BigEndian.AppendUint64(body, uint64(now))
	}
}

func (s *MockServer) loop(c net.Conn, protocol int32) {
	ka := time.NewTicker(5 * time.Second)
	defer ka.Stop()
	var noiseTick *time.Ticker
	if s.NoisePerSec > 0 {
		noiseTick = time.NewTicker(time.Second / time.Duration(s.NoisePerSec))
		defer noiseTick.Stop()
	}
	errCh := make(chan error, 1)
	framesCh := make(chan []byte, 64)
	go func() {
		for {
			f, err := readFrame(c)
			if err != nil {
				errCh <- err
				return
			}
			select {
			case framesCh <- f:
			default:
			}
		}
	}()
	var modPing *modPingExpect
	var modTimer *time.Timer
	var modTimeout <-chan time.Time
	if s.ModContent {
		modPing = sendTestmodPing(c, protocol, 1)
		modTimer = time.NewTimer(3 * time.Second)
		modTimeout = modTimer.C
		defer modTimer.Stop()
	}
	for {
		select {
		case <-errCh:
			return
		case frame := <-framesCh:
			if s.OnServerboundFrame != nil {
				s.OnServerboundFrame(c, frame)
			}
			if s.ModContent && modPing != nil {
				if pass, detail, done := validateTestmodPong(frame, modPing); done {
					if pass {
						s.modPass.Add(1)
					} else {
						s.modFail.Add(1)
					}
					if s.OnModValidation != nil {
						s.OnModValidation(c, pass, detail)
					}
					modPing = nil
					if modTimer != nil {
						modTimer.Stop()
					}
				}
			}
		case <-modTimeout:
			s.modFail.Add(1)
			if s.OnModValidation != nil {
				s.OnModValidation(c, false, "pong 应答超时")
			}
			modPing = nil
			modTimeout = nil
		case <-ka.C:
			writeFrame(c, keepAliveFrame(protocol, time.Now().UnixMilli()))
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

// ---- mock mod 内容协议 testmod:sync（字节手工构造，763 钉版）----
// 协议规格（示例 mock mod，供客户端对接验证）：
//   S→C ping: varint(1) + varint(pingId) + int64be(timestamp)
//   C→S pong: varint(2) + varint(pingId 回显) + int64be(timestamp 回显)

// TestmodSyncChannel mock mod 内容通道名。
const TestmodSyncChannel = "testmod:sync"

type modPingExpect struct {
	protocol int32
	id       int
	ts       int64
}

func sendTestmodPing(c net.Conn, protocol int32, pingID int) *modPingExpect {
	ts := time.Now().UnixMilli()
	payload := appendVarint(nil, 1) // msgType ping
	payload = appendVarint(payload, pingID)
	var v [8]byte
	binary.BigEndian.PutUint64(v[:], uint64(ts))
	payload = append(payload, v[:]...)
	// custom_payload 包体：id + string(channel) + opaque data
	body := []byte{playProtocols[protocol].payload}
	body = appendVarint(body, len(TestmodSyncChannel))
	body = append(body, TestmodSyncChannel...)
	if protocol <= 5 {
		body = binary.BigEndian.AppendUint16(body, uint16(len(payload)))
	}
	body = append(body, payload...)
	writeFrame(c, body)
	return &modPingExpect{protocol: protocol, id: pingID, ts: ts}
}

// validateTestmodPong 校验一帧是否为期望的 pong。
// done=false 表示该帧与本协议无关（其他流量），继续等待。
func validateTestmodPong(frame []byte, expect *modPingExpect) (pass bool, detail string, done bool) {
	if len(frame) < 2 || frame[0] != playProtocols[expect.protocol].payloadReply {
		return false, "", false
	}
	rest := frame[1:]
	chLen, n := consumeVarint(rest)
	if n <= 0 || len(rest) < n+chLen {
		return false, "", false
	}
	channel := string(rest[n : n+chLen])
	if channel != TestmodSyncChannel {
		return false, "", false // 其他通道流量（register/brand 等）与本协议无关
	}
	data := rest[n+chLen:]
	if expect.protocol <= 5 {
		if len(data) < 2 || int(binary.BigEndian.Uint16(data)) != len(data)-2 {
			return false, "插件消息长度无效", true
		}
		data = data[2:]
	}
	msgType, m := consumeVarint(data)
	if m <= 0 {
		return false, "pong 负载为空或畸形", true
	}
	if msgType != 2 {
		return false, fmt.Sprintf("消息类型 %d 非 pong(2)", msgType), true
	}
	pongID, k := consumeVarint(data[m:])
	if k <= 0 || len(data) < m+k+8 {
		return false, "pong 负载截断", true
	}
	ts := int64(binary.BigEndian.Uint64(data[m+k : m+k+8]))
	if pongID != expect.id {
		return false, fmt.Sprintf("pingId 回显 %d != 期望 %d", pongID, expect.id), true
	}
	if ts != expect.ts {
		return false, "时间戳未回显", true
	}
	return true, "pong 回显正确", true
}

func consumeVarint(buf []byte) (int, int) {
	var v int
	for i := 0; i < 5 && i < len(buf); i++ {
		v |= int(buf[i]&0x7f) << (7 * i)
		if buf[i]&0x80 == 0 {
			return v, i + 1
		}
	}
	return 0, -1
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
