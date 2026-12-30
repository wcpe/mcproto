package session

import (
	"errors"
	"io"
	"net"
	"testing"

	"github.com/wcpe/mcproto/genproto/p767"
)

// 767 的位置校正和心跳即使字段完整，在配置阶段也不能触发游戏回调或游戏应答。
func TestLifecycleWrongPhase(t *testing.T) {
	v, peer := payloadPair(t, 767)
	login := peer.login(v.Conn, LoginRequest{ProtocolVersion: 767})
	calls := 0
	v.OnCorrection = func(c PositionCorrection) error {
		calls++
		return v.ConfirmPosition(c.ID, c.PlayerPose)
	}
	position := append(appendPose([]byte{0x40}, PlayerPose{X: 2, Y: 76}, false), 0, 3)
	check := func(stage State) {
		t.Helper()
		if v.State() != stage {
			t.Fatalf("期望 %v，实际 %v", stage, v.State())
		}
		for _, frame := range [][]byte{position, {0x26, 0, 0, 0, 0, 0, 0, 0, 1}} {
			if _, _, err := v.HandleFrame(frame); !errors.Is(err, ErrPayloadPhase) {
				t.Errorf("在 %v 仍处理游戏包 %#x: %v", stage, frame[0], err)
			}
		}
		for _, send := range []func() error{
			v.Respawn,
			func() error { return v.SendMovement(PlayerPose{}, true, false, true, false) },
			func() error { return v.SendPlayTyped("arm_animation", &p767.C2SArmAnimation{}) },
		} {
			if err := send(); !errors.Is(err, ErrPayloadPhase) {
				t.Errorf("在 %v 仍接受游戏上行: %v", stage, err)
			}
		}
		if calls != 0 {
			t.Fatalf("错误阶段触发 %d 次校正", calls)
		}
	}
	check(StateLogin)
	peer.success(767, login)
	check(StateConfiguration)
	finish := func() {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
		peer.write([]byte{3})
		peer.expect([]byte{3})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	finish()
	if err := v.SendClientInformation(4); !errors.Is(err, ErrPayloadPhase) {
		t.Fatal("767 在 play 使用了配置阶段的设置包号")
	}
	if _, used, err := v.HandleFrame([]byte{0x69}); err != nil || used {
		t.Fatalf("没有保留应用层的重配置处理权: %v", err)
	}
	check(StateReconfiguring)
	if err := v.SendPlay("configuration_acknowledged", nil); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x0c})
	check(StateConfiguration)
	finish()
	if _, _, err := v.HandleFrame(position); err != nil || calls != 1 {
		t.Fatalf("重新配置后未恢复正常分派: %v", err)
	}
	peer.expect([]byte{0, 3})
	peer.expect(append(appendPose([]byte{0x1b}, PlayerPose{X: 2, Y: 76}, false), 0))
}

func TestLifecycleDisconnectBeforeWorld(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		protocol             int32
		pos                  byte
		reject, config, kick bool
	}{
		{"refused763", 763, 0x3c, true, false, false},
		{"refused767", 767, 0x40, true, false, false},
		{"configEOF", 767, 0x40, false, true, false},
		{"playKick", 763, 0x3c, false, false, true},
		{"playEOF", 763, 0x3c, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, p := payloadPair(t, tc.protocol)
			login := p.login(v.Conn, LoginRequest{ProtocolVersion: tc.protocol})
			if tc.reject {
				p.write([]byte("\x00\x04\"no\""))
				if !errors.Is(<-login, ErrLoginDisconnected) {
					t.Fatal("登录拒绝未识别")
				}
			} else {
				p.success(tc.protocol, login)
				switch {
				case tc.config:
					p.Close()
					if err := TraverseConfiguration(v.Conn, v.Reg, tc.protocol, nil); !errors.Is(err, io.EOF) {
						t.Fatal("配置中断未识别")
					}
				case tc.kick:
					if _, _, err := v.HandleFrame([]byte("\x1a\x05\"bye\"")); err == nil {
						t.Fatal("进入世界前被踢出仍显示成功")
					}
				default:
					p.Close()
					if _, err := v.ReadPayload(make([]byte, 256)); !errors.Is(err, io.EOF) {
						t.Fatal("登录后断开未识别")
					}
				}
			}
			if v.State() != StateClosed {
				t.Fatal("失败后仍保留活动阶段")
			}
			called := false
			v.OnTeleport = func(x, y, z float64) { called = true }
			frame := append(appendPose([]byte{tc.pos}, PlayerPose{}, false), 0, 1)
			if _, _, err := v.HandleFrame(frame); !errors.Is(err, ErrConnClosed) || called {
				t.Fatal("已关闭连接仍派发迟到的校正")
			}
			if tc.kick || tc.reject {
				if _, err := p.in.ReadByte(); !errors.Is(err, io.EOF) {
					t.Fatal("失败路径发出了多余确认")
				}
			}
		})
	}
}

func TestLifecycleLegacyHandler(t *testing.T) {
	v, p := payloadPair(t, 763)
	h := NewPlayHandler(v.Conn, IDs763())
	var teleports int
	h.OnTeleport = func(_, _, _ float64, id int32) { teleports++ }
	start := p.login(v.Conn, LoginRequest{ProtocolVersion: 763})
	position := worldVersions[0].correction(18)
	if _, err := h.HandleFrame(position); !errors.Is(err, ErrPayloadPhase) || teleports != 0 {
		t.Fatal("旧入口在登录阶段仍发出传送确认")
	}
	p.success(763, start)
	if _, err := h.HandleFrame(position); err != nil || teleports != 1 {
		t.Fatal("进入游戏后未恢复旧入口")
	}
	p.expect([]byte{0, 18})
	if _, err := h.HandleFrame(append(position, 1)); err == nil || teleports != 1 {
		t.Fatal("多余字节被视为完整校正")
	}
	if _, err := h.HandleFrame([]byte{0x23, 1}); err == nil {
		t.Fatal("截断的心跳被确认")
	}
	if _, err := h.HandleFrame([]byte{0x23, 0, 0, 0, 0, 0, 0, 0, 7}); err != nil {
		t.Fatal(err)
	}
	p.expect([]byte{0x12, 0, 0, 0, 0, 0, 0, 0, 7})
	v.Close()
	if _, err := h.HandleFrame(position); !errors.Is(err, ErrConnClosed) || teleports != 1 {
		t.Fatal("关闭后仍触发传送回调")
	}
}

func TestLifecycleLoginEOFAndConfigRefusal(t *testing.T) {
	for _, protocol := range []int32{763, 767} {
		v, p := payloadPair(t, protocol)
		done := p.login(v.Conn, LoginRequest{ProtocolVersion: protocol})
		p.Close()
		if !errors.Is(<-done, io.EOF) || v.State() != StateClosed || v.PendingWorldChange() != WorldChangeNone {
			t.Fatal("登录成功前断开未进入关闭状态")
		}
	}
	v, p := payloadPair(t, 767)
	p.success(767, p.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	if err := TraverseConfiguration(v.Conn, v.Reg, 763, nil); err == nil {
		t.Fatal("已绑定 767 的连接不能借旧版入口跳过配置")
	}
	done := make(chan error, 1)
	go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
	// 767 配置阶段拒绝，后缀伪造配置完成和世界进入，不能继续确认或者派发。
	p.write([]byte{2, 8, 0, 2, 'n', 'o'}, []byte{3}, worldVersions[4].worldPacket(true))
	if <-done == nil || v.State() != StateClosed || v.PendingWorldChange() != WorldChangeNone {
		t.Fatal("配置拒绝后仍然进入世界")
	}
	if _, err := p.in.ReadByte(); !errors.Is(err, io.EOF) {
		t.Fatal("配置拒绝后仍发送了完成确认")
	}
}

func BenchmarkLifecycleDispatch(b *testing.B) {
	reg := loadBenchReg(b, 763)
	client, server := net.Pipe()
	c := NewConn(client, 8)
	defer c.Close()
	defer server.Close()
	go writeLoginSuccess(server, 763, "Probe", [16]byte{})
	if _, err := PerformHandshakeAndLogin(c, LoginRequest{ProtocolVersion: 763, Username: "Probe", Address: "localhost"}); err != nil {
		b.Fatal(err)
	}
	v := NewVersionedConn(c, reg, 763)
	v.OnCorrection = func(c PositionCorrection) error { return nil }
	for _, tc := range []struct {
		name  string
		frame []byte
	}{
		{"unhandled", []byte{0x00}},
		{"position", append(appendPose([]byte{0x3c}, PlayerPose{Y: 64}, false), 0, 2)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if name, _, err := v.HandleFrame(tc.frame); err != nil || name == "" {
					b.Fatal(err)
				}
			}
		})
	}
}
