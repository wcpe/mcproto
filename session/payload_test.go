package session

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wcpe/mcproto/genproto"
	_ "github.com/wcpe/mcproto/genproto/p764"
	_ "github.com/wcpe/mcproto/genproto/p767"
	_ "github.com/wcpe/mcproto/genproto/p774"
	"github.com/wcpe/mcproto/modproto"
	"github.com/wcpe/mcproto/version"
)

// 按原版服务端的报文顺序手写，不从待测注册表获取预期包号，也不使用本库的帧编解码器。
type payloadWire struct {
	protocol                     int32
	cfgDown, cfgUp, finish       byte
	playDown, playUp, start, ack byte
}

var payloadVersions = []payloadWire{
	{763, 0, 0, 0, 0x17, 0x0d, 0, 0},
	{764, 0, 1, 2, 0x18, 0x0f, 0x65, 0x0b},
	{767, 1, 2, 3, 0x19, 0x12, 0x69, 0x0c},
	{774, 1, 2, 3, 0x18, 0x15, 0x74, 0x0f},
}

type payloadPeer struct {
	net.Conn
	in *bufio.Reader
	t  *testing.T
}

func newPayloadPeer(t *testing.T, conn net.Conn) *payloadPeer {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(12 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return &payloadPeer{conn, bufio.NewReader(conn), t}
}

func (p *payloadPeer) read() []byte {
	p.t.Helper()
	n, err := binary.ReadUvarint(p.in)
	if err != nil || n == 0 || n > 2<<20 {
		p.t.Fatalf("参考对端读帧失败，长度 %d，错误 %v", n, err)
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(p.in, b); err != nil {
		p.t.Fatal(err)
	}
	return b
}

func (p *payloadPeer) expect(want []byte) {
	p.t.Helper()
	if got := p.read(); !bytes.Equal(got, want) {
		p.t.Fatalf("参考对端期望包 %#x 长度 %d，实际包 %#x 长度 %d", want[0], len(want), got[0], len(got))
	}
}

func (p *payloadPeer) write(frames ...[]byte) {
	p.t.Helper()
	var data []byte
	for _, b := range frames {
		data = binary.AppendUvarint(data, uint64(len(b)))
		data = append(data, b...)
	}
	if n, err := p.Write(data); err != nil || n != len(data) {
		p.t.Fatalf("写入参考帧失败: %v", err)
	}
}

func (p *payloadPeer) login(c *Conn, req LoginRequest) <-chan error {
	p.t.Helper()
	req.Username = "Probe"
	req.Address = "localhost"
	done := make(chan error, 1)
	go func() { _, err := PerformHandshakeAndLogin(c, req); done <- err }()
	if p.read()[0] != 0 || p.read()[0] != 0 {
		p.t.Fatal("握手或登录开始包号错误")
	}
	return done
}

func (p *payloadPeer) success(protocol int32, done <-chan error) {
	p.t.Helper()
	// 独立参考帧按线上字段顺序构造，不能让旧版测试复用现代版的身份字段。
	success := []byte{2}
	if protocol < 735 {
		success = append(success, 32)
		success = append(success, bytes.Repeat([]byte{'0'}, 32)...)
	} else {
		success = append(success, make([]byte, 16)...)
	}
	success = append(success, "\x05Probe"...)
	if protocol >= 759 {
		success = append(success, 0)
	}
	if protocol == 766 || protocol == 767 {
		success = append(success, 0)
	}
	if protocol >= 776 {
		success = append(success, make([]byte, 16)...)
	}
	if protocol >= 778 {
		success = append(success, 0)
	}
	p.write(success)
	if protocol >= 764 {
		p.expect([]byte{3})
	}
	if err := <-done; err != nil {
		p.t.Fatal(err)
	}
}

func payloadPair(t *testing.T, protocol int32) (*VersionedConn, *payloadPeer) {
	t.Helper()
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		t.Fatal(err)
	}
	client, other := net.Pipe()
	c := NewConn(client, 64)
	t.Cleanup(func() { c.Close(); other.Close() })
	return NewVersionedConn(c, reg, protocol), newPayloadPeer(t, other)
}

// 已有配置和动作夹具以 net.Pipe 从指定阶段开始。先通过真实登录入口到达该阶段，
// 不为测试连接开放未经握手的写入特例。
func enterTestPhase(t *testing.T, c *Conn, server net.Conn, protocol int32, play bool) {
	t.Helper()
	p := newPayloadPeer(t, server)
	p.success(protocol, p.login(c, LoginRequest{ProtocolVersion: protocol}))
	if !play || protocol < 764 {
		return
	}
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- TraverseConfiguration(c, reg, protocol, nil) }()
	id := byte(3)
	if protocol < 766 {
		id = 2
	}
	if protocol >= 778 {
		p.expect([]byte("\x02\x12minecraft:mod_list\x00"))
	}
	p.write([]byte{id})
	p.expect([]byte{id})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPayloadBeforeLogin(t *testing.T) {
	v, p := payloadPair(t, 767)
	if err := v.SendCustomPayload("test:sync", []byte{9}); err == nil {
		t.Fatal("未登录就写出了游戏阶段插件消息")
	}
	// 紧接着读取握手包，若错误分支曾写入数据，实际首帧与握手包不符。
	done := p.login(v.Conn, LoginRequest{ProtocolVersion: v.Protocol})
	p.success(v.Protocol, done)
}

func TestPayloadConfigSenderLifetime(t *testing.T) {
	for _, tc := range payloadVersions[1:] {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			v, p := payloadPair(t, tc.protocol)
			p.success(tc.protocol, p.login(v.Conn, LoginRequest{ProtocolVersion: tc.protocol}))
			var send func(string, []byte) error
			done := make(chan error, 1)
			go func() {
				done <- TraverseConfiguration(v.Conn, v.Reg, tc.protocol, &ConfigHooks{OnStart: func(s func(string, []byte) error) error { send = s; return nil }})
			}()
			p.write([]byte{tc.finish})
			p.expect([]byte{tc.finish})
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if err := send("test:stale", nil); err == nil {
				t.Fatal("结束配置后旧回调仍能写出")
			}
		})
	}
}

func pluginFrame(id byte, channel string, data ...byte) []byte {
	frame := binary.AppendUvarint([]byte{id}, uint64(len(channel)))
	frame = append(frame, channel...)
	return append(frame, data...)
}

func wantPayloadError(t *testing.T, err error, proto int32, phase State, cause error) {
	t.Helper()
	var pe *PayloadError
	if !errors.As(err, &pe) || pe.Protocol != proto || pe.Phase != phase || !errors.Is(err, cause) ||
		!strings.Contains(err.Error(), fmt.Sprint(proto)) || !strings.Contains(err.Error(), phase.String()) || strings.Contains(err.Error(), "private-fixture") {
		t.Fatalf("协议 %d 阶段 %s 期望 %v，实际错误分类或脱敏不符", proto, phase, cause)
	}
}

func TestPayloadStageSequence(t *testing.T) {
	for _, tc := range payloadVersions {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			v, p := payloadPair(t, tc.protocol)
			if tc.protocol >= 764 {
				wantPayloadError(t, TraverseConfiguration(v.Conn, v.Reg, tc.protocol, nil), tc.protocol, StateConfiguration, ErrPayloadPhase)
			}
			var calls int
			done := p.login(v.Conn, LoginRequest{ProtocolVersion: tc.protocol, LoginPluginHandler: func(id int32, ch string, b []byte) ([]byte, bool) {
				calls++
				if ch != "demo:query" || !bytes.Equal(b, []byte{3, 4}) || v.State() != StateLogin {
					t.Error("询问通道、内容或阶段不符")
				}
				if id == 300 {
					return []byte{7, 8}, true
				}
				return []byte("private-fixture"), false
			}})
			wantPayloadError(t, v.SendPlay("custom_payload", map[string]any{"channel": "test:sync"}), tc.protocol, StatePlay, ErrPayloadPhase)
			// 两次询问共用通道。响应只关联各自的 VarInt 编号，不回传通道，拒绝时无正文。
			p.write([]byte("\x04\xac\x02\x0ademo:query\x03\x04"), []byte("\x04\x02\x0ademo:query\x03\x04"))
			p.expect([]byte{2, 0xac, 2, 1, 7, 8})
			p.expect([]byte{2, 2, 0})
			p.success(tc.protocol, done)
			if calls != 2 {
				t.Fatal("询问次数有误")
			}

			var seen []string
			hooks := &ConfigHooks{
				OnStart: func(send func(string, []byte) error) error { return send("demo:start", []byte{5}) },
				OnPayload: func(ch string, data []byte, send func(string, []byte) error) ([]byte, bool) {
					seen = append(seen, ch)
					if ch == "demo:same" && bytes.Equal(data, []byte{1, 2}) {
						return []byte{3}, true
					}
					if ch == "demo:skip" {
						return []byte{99}, false
					}
					neo := modproto.NewNeoForgeNegotiation(modproto.SimProfile{})
					for _, reply := range neo.HandleConfigPayloads(ch, data) {
						if err := send(reply.Channel, reply.Data); err != nil {
							t.Errorf("异名应答失败: %v", err)
						}
					}
					return nil, false
				},
			}
			if tc.protocol == 763 {
				if err := TraverseConfiguration(v.Conn, v.Reg, 763, hooks); err != nil || len(seen) != 0 {
					t.Fatal("763 不应调用配置钩子")
				}
			} else {
				if v.State() != StateConfiguration {
					t.Fatal("登录确认未进入配置阶段")
				}
				wantPayloadError(t, v.SendCustomPayload("demo:bad", nil), tc.protocol, StatePlay, ErrPayloadPhase)
				finished := make(chan error, 1)
				go func() { finished <- TraverseConfiguration(v.Conn, v.Reg, tc.protocol, hooks) }()
				p.expect(pluginFrame(tc.cfgUp, "demo:start", 5))
				// 末尾同时发送 play 数据，检验 finish 的确认顺序和未消费帧的交接。
				p.write(pluginFrame(tc.cfgDown, "demo:skip"), pluginFrame(tc.cfgDown, "demo:same", 1, 2),
					pluginFrame(tc.cfgDown, "neoforge:feature_flags"), pluginFrame(tc.cfgDown, "neoforge:known_registry_data_maps"),
					[]byte{tc.finish}, pluginFrame(tc.playDown, "demo:data", 9, 0, 8))
				p.expect(pluginFrame(tc.cfgUp, "demo:same", 3))
				p.expect(pluginFrame(tc.cfgUp, "neoforge:feature_flags_ack"))
				p.expect(pluginFrame(tc.cfgUp, "neoforge:known_registry_data_maps_reply", 0))
				p.expect([]byte{tc.finish})
				if err := <-finished; err != nil || strings.Join(seen, ",") != "demo:skip,demo:same,neoforge:feature_flags,neoforge:known_registry_data_maps" {
					t.Fatalf("配置处理顺序错误: %v", err)
				}
			}
			if v.State() != StatePlay {
				t.Fatal("未进入游戏阶段")
			}
			var frames [][]byte
			var err error
			if tc.protocol == 763 {
				frames = [][]byte{pluginFrame(tc.playDown, "demo:data", 9, 0, 8)}
			} else {
				frames, err = v.ReadPayload(make([]byte, 512))
			}
			if err != nil || len(frames) != 1 {
				t.Fatalf("首条 play 消息丢失: %v", err)
			}
			delivered := 0
			v.OnCustomPayload = func(ch string, b []byte) bool {
				delivered++
				if ch != "demo:data" || !bytes.Equal(b, []byte{9, 0, 8}) {
					t.Error("游戏阶段通道或二进制数据错误")
				}
				return true
			}
			if name, consumed, err := v.HandleFrame(frames[0]); name != "custom_payload" || !consumed || err != nil || delivered != 1 {
				t.Fatal("下行派发错误")
			}
			// consumed 只表示本地处理，无自动应答。下一条可见帧只能是下面的主动上行。
			if err := v.SendPlay("custom_payload", map[string]any{"channel": "demo:send", "data": []byte{6, 0, 7}}); err != nil {
				t.Fatal(err)
			}
			p.expect(pluginFrame(tc.playUp, "demo:send", 6, 0, 7))
		})
	}
}

func TestPayloadReconfiguration(t *testing.T) {
	for _, tc := range payloadVersions[1:] {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			v, p := payloadPair(t, tc.protocol)
			p.success(tc.protocol, p.login(v.Conn, LoginRequest{ProtocolVersion: tc.protocol}))
			var oldConfig, oldPlay func(string, []byte) error
			for round := byte(1); round <= 3; round++ {
				if round > 1 {
					if _, _, err := v.HandleFrame([]byte{tc.start, 1}); !errors.Is(err, ErrPayloadMalformed) || v.State() != StatePlay {
						t.Fatal("非法重配置包改变了阶段")
					}
					if name, used, err := v.HandleFrame([]byte{tc.start}); err != nil || name != "start_configuration" || used || v.State() != StateReconfiguring {
						t.Fatal("未暂停游戏阶段发送")
					}
					wantPayloadError(t, oldPlay("demo:late", nil), tc.protocol, StatePlay, ErrPayloadPhase)
					wantPayloadError(t, TraverseConfiguration(v.Conn, v.Reg, tc.protocol, nil), tc.protocol, StateConfiguration, ErrPayloadPhase)
					var err error
					if round == 2 {
						err = v.SendPlay("configuration_acknowledged", nil)
					} else {
						codec, ok := genproto.Lookup(tc.protocol, "toServer", "configuration_acknowledged")
						if !ok {
							t.Fatal("缺少重配置确认的静态编解码器")
						}
						err = v.SendPlayTyped("configuration_acknowledged", codec.New())
					}
					if err != nil {
						t.Fatal(err)
					}
					p.expect([]byte{tc.ack})
					if err := v.SendPlay("configuration_acknowledged", nil); !errors.Is(err, ErrPayloadPhase) {
						t.Fatal("重复确认")
					}
				}
				done := make(chan error, 1)
				bound := make(chan func(string, []byte) error, 1)
				hooks := &ConfigHooks{OnStart: func(send func(string, []byte) error) error { bound <- send; return nil }}
				go func() { done <- TraverseConfiguration(v.Conn, v.Reg, tc.protocol, hooks) }()
				var send func(string, []byte) error
				select {
				case send = <-bound:
				case err := <-done:
					t.Fatalf("配置提前退出: %v", err)
				}
				if oldConfig != nil {
					wantPayloadError(t, oldConfig("demo:late", nil), tc.protocol, StateConfiguration, ErrPayloadPhase)
				}
				wantPayloadError(t, TraverseConfiguration(v.Conn, v.Reg, tc.protocol, nil), tc.protocol, StateConfiguration, ErrPayloadPhase)
				if err := send("demo:now", []byte{round}); err != nil {
					t.Fatal(err)
				}
				p.expect(pluginFrame(tc.cfgUp, "demo:now", round))
				p.write([]byte{tc.finish})
				p.expect([]byte{tc.finish})
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				oldConfig = send
				if oldPlay != nil {
					wantPayloadError(t, oldPlay("demo:late", nil), tc.protocol, StatePlay, ErrPayloadPhase)
				}
				var err error
				oldPlay, err = v.PlayPayloadSender()
				if err != nil {
					t.Fatal(err)
				}
				if err := oldPlay("demo:now", []byte{round}); err != nil {
					t.Fatal(err)
				}
				p.expect(pluginFrame(tc.playUp, "demo:now", round))
			}
			if err := v.Close(); err != nil || v.State() != StateClosed {
				t.Fatal("关闭失败")
			}
			wantPayloadError(t, oldPlay("demo:closed", nil), tc.protocol, StatePlay, ErrConnClosed)
			wantPayloadError(t, oldConfig("demo:closed", nil), tc.protocol, StateConfiguration, ErrConnClosed)
		})
	}
}

func TestPayloadConfigAborted(t *testing.T) {
	v, p := payloadPair(t, 767)
	p.success(767, p.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	var stale func(string, []byte) error
	cause := errors.New("private-fixture")
	err := TraverseConfiguration(v.Conn, v.Reg, 767, &ConfigHooks{OnStart: func(send func(string, []byte) error) error { stale = send; return cause }})
	wantPayloadError(t, err, 767, StateConfiguration, cause)
	wantPayloadError(t, stale("demo:stale", nil), 767, StateConfiguration, ErrPayloadPhase)
	badReg, err := version.NewRegistry().Load(764)
	if err != nil {
		t.Fatal(err)
	}
	wantPayloadError(t, TraverseConfiguration(v.Conn, badReg, 767, nil), 767, StateConfiguration, ErrPayloadProtocol)
	wantPayloadError(t, TraverseConfiguration(v.Conn, badReg, 764, nil), 764, StateConfiguration, ErrPayloadProtocol)
	done := make(chan error, 1)
	go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
	p.write([]byte{3, 1})
	wantPayloadError(t, <-done, 767, StateConfiguration, ErrPayloadMalformed)
	if v.State() != StateConfiguration {
		t.Fatal("不完整的配置不能切入游戏阶段")
	}
}

func TestPayloadLoginLimits(t *testing.T) {
	big := bytes.Repeat([]byte{7}, 1<<20)
	for _, test := range []struct {
		label           string
		query           []byte
		response        []byte
		called, success bool
		cause           error
	}{
		{"limit", append([]byte("\x04\x01\x03t:q"), big...), big, true, true, nil},
		{"over-in", append(append([]byte("\x04\x01\x03t:q"), big...), 0), nil, false, false, ErrPayloadTooLarge},
		{"over-out", []byte("\x04\x01\x03t:q"), append(bytes.Clone(big), 0), true, false, ErrPayloadTooLarge},
		{"truncated", []byte{4, 0x80}, nil, false, false, ErrPayloadMalformed},
		{"bad-channel", []byte("\x04\x01\x0fprivate-fixture"), nil, false, false, ErrPayloadChannel},
	} {
		t.Run(test.label, func(t *testing.T) {
			v, p := payloadPair(t, 763)
			var called bool
			done := p.login(v.Conn, LoginRequest{ProtocolVersion: 763, LoginPluginHandler: func(id int32, ch string, b []byte) ([]byte, bool) {
				called = true
				if id != 1 || ch != "t:q" || test.success && !bytes.Equal(b, big) {
					t.Error("登录询问错误")
				}
				return test.response, true
			}})
			p.write(test.query)
			if test.success {
				p.expect(append([]byte{2, 1, 1}, big...))
				p.success(763, done)
			} else {
				wantPayloadError(t, <-done, 763, StateLogin, test.cause)
				// 低层标记只用来确认失败之前确实没有发出应答。
				if err := v.Send([]byte{0x7f}); err != nil {
					t.Fatal(err)
				}
				p.expect([]byte{0x7f})
			}
			if called != test.called {
				t.Fatal("登录钩子调用错误")
			}
		})
	}
}

func TestPayloadPlayLimits(t *testing.T) {
	v, p := payloadPair(t, 763)
	p.success(763, p.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
	for _, ch := range []string{"", ":a", "b:", "a:b:c", "a b:c", "private-fixture", "A:b", "a/1:b", "a:b\x00c", "t:中文", "a:" + strings.Repeat("b", 32766)} {
		wantPayloadError(t, v.SendCustomPayload(ch, nil), 763, StatePlay, ErrPayloadChannel)
	}
	wantPayloadError(t, v.SendPlay("custom_payload", map[string]any{"channel": "demo:ok", "data": "private-fixture"}), 763, StatePlay, ErrPayloadMalformed)
	wantPayloadError(t, v.SendCustomPayload("demo:ok", make([]byte, 32768)), 763, StatePlay, ErrPayloadTooLarge)
	b := bytes.Repeat([]byte{42}, 32767)
	want := pluginFrame(0x0d, "test.1:some/path-2_a", b...)
	if err := v.SendCustomPayload("test.1:some/path-2_a", b); err != nil {
		t.Fatal(err)
	}
	b[0] = 99
	p.expect(want)
	count := 0
	v.OnCustomPayload = func(ch string, data []byte) bool { count++; return len(data) == 1<<20 && ch == "t:q" }
	large := pluginFrame(0x17, "t:q", make([]byte, (1<<20)+1)...)
	for _, tc := range []struct {
		raw   []byte
		cause error
	}{
		{[]byte{0x17, 5, 1}, ErrPayloadMalformed}, {pluginFrame(0x17, "private-fixture"), ErrPayloadChannel}, {large, ErrPayloadTooLarge},
	} {
		_, _, err := v.HandleFrame(tc.raw)
		wantPayloadError(t, err, 763, StatePlay, tc.cause)
	}
	if _, consumed, err := v.HandleFrame(large[:len(large)-1]); err != nil || !consumed || count != 1 {
		t.Fatal("受损帧被派发或超限帧影响了后续消息")
	}
	other, err := version.NewRegistry().Load(767)
	if err != nil {
		t.Fatal(err)
	}
	wantPayloadError(t, NewVersionedConn(v.Conn, other, 763).SendCustomPayload("demo:ok", nil), 763, StatePlay, ErrPayloadProtocol)
	wantPayloadError(t, NewVersionedConn(v.Conn, other, 767).SendCustomPayload("demo:ok", nil), 767, StatePlay, ErrPayloadProtocol)
}

func TestPayloadConfigurationLimits(t *testing.T) {
	valid := pluginFrame(1, "t:q", make([]byte, 1<<20)...)
	for _, tc := range []struct {
		label string
		frame []byte
		reply int
		cause error
	}{
		{"limits", valid, 32767, nil},
		{"over-in", append(bytes.Clone(valid), 0), 0, ErrPayloadTooLarge},
		{"over-out", pluginFrame(1, "t:q"), 32768, ErrPayloadTooLarge},
		{"bad-channel", pluginFrame(1, "private-fixture"), 0, ErrPayloadChannel},
		{"truncated", []byte{1, 4, 1}, 0, ErrPayloadMalformed},
	} {
		t.Run(tc.label, func(t *testing.T) {
			v, p := payloadPair(t, 767)
			done := p.login(v.Conn, LoginRequest{ProtocolVersion: 767})
			// 未挂载处理器的询问仍应以原编号明确拒绝。
			p.write([]byte("\x04\x80\x01\x03t:q"))
			p.expect([]byte{2, 0x80, 1, 0})
			p.success(767, done)
			count := 0
			hooks := &ConfigHooks{
				OnPayload: func(ch string, b []byte, send func(string, []byte) error) ([]byte, bool) {
					count++
					if tc.cause == nil && len(b) != 1<<20 {
						t.Error("配置载荷边界错误")
					}
					return make([]byte, tc.reply), true
				},
			}
			configured := make(chan error, 1)
			go func() { configured <- TraverseConfiguration(v.Conn, v.Reg, 767, hooks) }()
			p.write(tc.frame)
			if tc.cause == nil {
				p.expect(pluginFrame(2, "t:q", make([]byte, 32767)...))
				p.write([]byte{3})
				p.expect([]byte{3})
				if err := <-configured; err != nil {
					t.Fatal(err)
				}
			} else {
				wantPayloadError(t, <-configured, 767, StateConfiguration, tc.cause)
				if err := v.Send([]byte{0x7f}); err != nil {
					t.Fatal(err)
				}
				p.expect([]byte{0x7f})
			}
			if (tc.reply == 0 && count != 0) || (tc.reply != 0 && count != 1) {
				t.Fatal("配置消息被错误派发")
			}
		})
	}
}

func TestPayloadConcurrentFinish(t *testing.T) {
	v, p := payloadPair(t, 767)
	p.success(767, p.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	for round := 0; round < 12; round++ {
		if round > 0 {
			if _, _, err := v.HandleFrame([]byte{0x69}); err != nil {
				t.Fatal(err)
			}
			if err := v.SendPlay("configuration_acknowledged", nil); err != nil {
				t.Fatal(err)
			}
			p.expect([]byte{0x0c})
		}
		started := make(chan func(string, []byte) error, 1)
		done := make(chan error, 1)
		go func() {
			done <- TraverseConfiguration(v.Conn, v.Reg, 767, &ConfigHooks{OnStart: func(send func(string, []byte) error) error { started <- send; return nil }})
		}()
		var send func(string, []byte) error
		select {
		case send = <-started:
		case err := <-done:
			t.Fatalf("尚未登记发送函数就退出了配置阶段: %v", err)
		}
		// 用实际入队成功数核对线上包数和顺序，不用时间窗口猜测是否有漏写。
		gate := make(chan struct{})
		writes := make(chan error, 24)
		for range cap(writes) {
			go func() { <-gate; writes <- send("t:q", []byte{11}) }()
		}
		close(gate)
		p.write([]byte{3})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		for range cap(writes) {
			if err := <-writes; err == nil {
				p.expect(pluginFrame(2, "t:q", 11))
			} else if !errors.Is(err, ErrPayloadPhase) {
				t.Fatal(err)
			}
		}
		p.expect([]byte{3})
		if err := v.SendCustomPayload("t:p", []byte{12}); err != nil {
			t.Fatal(err)
		}
		p.expect(pluginFrame(0x12, "t:p", 12))
	}
}

func TestPayloadRemoteEnd(t *testing.T) {
	for _, mode := range []string{"disconnect", "eof", "write-error"} {
		t.Run(mode, func(t *testing.T) {
			v, p := payloadPair(t, 763)
			p.success(763, p.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
			send, err := v.PlayPayloadSender()
			if err != nil {
				t.Fatal(err)
			}
			if err = send("minecraft:register", []byte("demo:before")); err != nil {
				t.Fatal(err)
			}
			p.expect(pluginFrame(0x0d, "minecraft:register", []byte("demo:before")...))
			switch mode {
			case "disconnect":
				if _, handled, err := v.HandleFrame([]byte("\x1a\x05\"bye\"")); !handled || err == nil {
					t.Fatal("断开通知未处理")
				}
			case "eof":
				p.Close()
				if _, err := v.ReadPayload(make([]byte, 64)); !errors.Is(err, io.EOF) {
					t.Fatalf("未收到对端 EOF: %v", err)
				}
			case "write-error":
				p.Close()
				if err := send("demo:detect", nil); err != nil {
					t.Fatal(err)
				}
				select {
				case <-v.writeDone:
				case <-time.After(3 * time.Second):
					t.Fatal("未结束写循环")
				}
				if v.WriteError() == nil {
					t.Fatal("未记录写错误")
				}
			}
			wantPayloadError(t, send("demo:late", nil), 763, StatePlay, ErrConnClosed)
			checkChannels(t, v.Conn, StateClosed, nil, nil)
		})
	}
}

func TestPayloadReadTimeoutKeepsPhase(t *testing.T) {
	v, p := payloadPair(t, 763)
	p.success(763, p.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
	if err := v.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	_, err := v.ReadPayload(make([]byte, 64))
	var temporary net.Error
	if !errors.As(err, &temporary) || !temporary.Timeout() || v.Closed() || v.State() != StatePlay {
		t.Fatal("读超时被误当作断线")
	}
	if err := v.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := v.SendCustomPayload("demo:retry", []byte{1}); err != nil {
		t.Fatal(err)
	}
	p.expect(pluginFrame(0x0d, "demo:retry", 1))
}

func TestPayloadPendingAckAndClose(t *testing.T) {
	v, p := payloadPair(t, 767)
	p.success(767, p.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	delivered := make(chan func(string, []byte) error, 1)
	done := make(chan error, 1)
	go func() {
		done <- TraverseConfiguration(v.Conn, v.Reg, 767, &ConfigHooks{OnPayload: func(_ string, _ []byte, send func(string, []byte) error) ([]byte, bool) {
			delivered <- send
			return nil, false
		}})
	}()
	p.write(pluginFrame(1, "demo:test", 4))
	var send func(string, []byte) error
	select {
	case send = <-delivered:
	case err := <-done:
		t.Fatalf("未进入配置回调: %v", err)
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("关闭后的配置循环误报成功")
	}
	wantPayloadError(t, send("demo:late", nil), 767, StateConfiguration, ErrConnClosed)
	checkChannels(t, v.Conn, StateClosed, nil, nil)

	// 无消费者的空容量队列可确定性地拒绝确认包，状态机必须停留在原阶段。
	c := &Conn{queue: make(chan writeItem), done: make(chan struct{})}
	if err := c.changePhase(767, StateHandshake, StateLogin, nil); err != nil {
		t.Fatal(err)
	}
	wantPayloadError(t, c.changePhase(767, StateLogin, StateConfiguration, []byte{3}), 767, StateLogin, ErrQueueFull)
	if c.State() != StateLogin {
		t.Fatal("确认没有入队却提前切换了阶段")
	}
}

// 在登录和首条公告成功后重置读端，避免依赖真实 TCP 的关闭时序。
type resetPayloadConn struct {
	net.Conn
	reset bool
}

func (c *resetPayloadConn) Read(b []byte) (int, error) {
	if c.reset {
		return 0, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	}
	return c.Conn.Read(b)
}

func TestPayloadResetRevokesSender(t *testing.T) {
	client, raw := net.Pipe()
	defer raw.Close()
	link := &resetPayloadConn{Conn: client}
	c := NewConn(link, 8)
	defer c.Close()
	p := newPayloadPeer(t, raw)
	p.success(763, p.login(c, LoginRequest{ProtocolVersion: 763}))
	v := NewVersionedConn(c, load763(t), 763)
	send, err := v.PlayPayloadSender()
	if err != nil {
		t.Fatal(err)
	}
	if err := send("minecraft:register", []byte("demo:before")); err != nil {
		t.Fatal(err)
	}
	p.expect(pluginFrame(0x0d, "minecraft:register", []byte("demo:before")...))
	link.reset = true
	if _, err := c.ReadPayload(make([]byte, 64)); !errors.Is(err, syscall.ECONNRESET) {
		t.Fatal("读错误未保留")
	}
	wantPayloadError(t, send("demo:late", nil), 763, StatePlay, ErrConnClosed)
	checkChannels(t, c, StateClosed, nil, nil)
}

func TestPayloadRejectsWrongInboundRegistry(t *testing.T) {
	other, err := version.NewRegistry().Load(767)
	if err != nil {
		t.Fatal(err)
	}
	for _, proto := range []int32{763, 767} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			v, p := payloadPair(t, 763)
			p.success(763, p.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
			wrong := NewVersionedConn(v.Conn, other, proto)
			// 0x1d 在错误的 767 表中是断开包，不能据此终止真实的 763 连接。
			_, used, err := wrong.HandleFrame([]byte{0x1d, 0})
			if used || v.Closed() {
				t.Fatal("错误的注册表改变了连接状态")
			}
			wantPayloadError(t, err, proto, StatePlay, ErrPayloadProtocol)
			wrong.Reg = nil
			_, _, err = wrong.HandleFrame(pluginFrame(0x17, "demo:in", 7))
			wantPayloadError(t, err, proto, StatePlay, ErrPayloadProtocol)
			if err := v.SendCustomPayload("demo:ok", []byte{8}); err != nil {
				t.Fatal(err)
			}
			p.expect(pluginFrame(0x0d, "demo:ok", 8))
		})
	}
}
