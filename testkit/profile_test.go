package testkit_test

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/modproto"
	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/testkit"
	"github.com/wcpe/mcproto/version"
)

// 直接穿越登录和配置阶段，防止只测配置函数而漏掉登录成功包版本差异。
func TestMockServerProfileLogin(t *testing.T) {
	for _, tc := range []struct {
		protocol                           int32
		configPayload, finish, playPayload byte
	}{
		{763, 0, 0, 0x0d}, {764, 1, 2, 0x0f}, {766, 2, 3, 0x12},
		{767, 2, 3, 0x12}, {768, 2, 3, 0x14}, {774, 2, 3, 0x15},
	} {
		protocol := tc.protocol
		t.Run(fmt.Sprint(protocol), func(t *testing.T) {
			const channel = "test:sync"
			cfg := make(chan []byte, 4)
			play := make(chan []byte, 4)
			s := &testkit.MockServer{
				Addr: "127.0.0.1:0", Configuration: true,
				OnConfigurationFrame: func(_ net.Conn, frame []byte) { cfg <- frame },
				OnServerboundFrame:   func(_ net.Conn, frame []byte) { play <- frame },
			}
			if err := s.Listen(); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			reg, err := version.NewRegistry().Load(protocol)
			if err != nil {
				t.Fatal(err)
			}
			c, err := session.Dial(s.BoundAddr().String(), 3*time.Second, 16)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
			if _, err = session.PerformHandshakeAndLogin(c, session.LoginRequest{ProtocolVersion: protocol, Address: "localhost", Username: "ProfileTest"}); err != nil {
				t.Fatal(err)
			}
			vc := session.NewVersionedConn(c, reg, protocol)
			if protocol >= 764 {
				if err := vc.SendClientInformation(4); err != nil {
					t.Fatal(err)
				}
			}
			state := modproto.NewFabricNegotiation(modproto.SimProfile{Loader: modproto.LoaderFabric, Channels: []string{channel, channel}})
			err = session.TraverseConfiguration(c, reg, protocol, &session.ConfigHooks{
				OnStart: func(send func(string, []byte) error) error { return send(state.InitialRegistration()) },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := vc.SendCustomPayload(channel, []byte{42}); err != nil {
				t.Fatal(err)
			}
			select {
			case frame := <-play:
				if len(frame) < 2 || frame[0] != tc.playPayload || string(frame[1:]) != "\x09test:sync\x2a" {
					t.Fatalf("首个 play 帧错误: %x", frame)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("未进入 play 阶段")
			}
			if protocol == 763 {
				if len(cfg) != 0 {
					t.Fatal("763 不应进入配置阶段")
				}
			} else {
				if len(cfg) != 3 {
					t.Fatalf("应收到设置、通道注册、配置确认三帧，实际 %d 帧", len(cfg))
				}
				settings, registration, finish := <-cfg, <-cfg, <-cfg
				if settings[0] != 0 || registration[0] != tc.configPayload || string(registration[1:]) != "\x12minecraft:registertest:sync\x00" || len(finish) != 1 || finish[0] != tc.finish {
					t.Fatalf("配置阶段上行错误: %x / %x / %x", settings, registration, finish)
				}
			}
		})
	}
}

func TestMockForgeLoginWrapper(t *testing.T) {
	s := &testkit.MockServer{Addr: "127.0.0.1:0", Forge: true}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := session.Dial(s.BoundAddr().String(), 2*time.Second, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	profile := modproto.SimProfile{Loader: modproto.LoaderForge, Mods: []modproto.ModDefinition{{ID: "examplemod"}}}
	_, err = session.PerformHandshakeAndLogin(c, session.LoginRequest{
		ProtocolVersion: 763, Address: "localhost", Username: "ForgeTest", LoginPluginHandler: modproto.LoginHandler(profile),
	})
	if err != nil {
		t.Fatal(err)
	}
	if pass, fail := s.ForgeStats(); pass != 1 || fail != 0 {
		t.Fatalf("FML3 登录应答未通过服务端验证：pass=%d fail=%d", pass, fail)
	}
}
