package session

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/modproto"
)

func checkChannels(t *testing.T, c *Conn, phase State, local, peer []string) {
	t.Helper()
	s := c.PluginChannels()
	if s.Phase != phase || !slices.Equal(s.Local, local) || !slices.Equal(s.Peer, peer) {
		t.Fatalf("频道快照不符，阶段 %s 本地 %d 对端 %d", s.Phase, len(s.Local), len(s.Peer))
	}
}

func TestChannelRoundIsolation(t *testing.T) {
	for _, tc := range payloadVersions {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			v, p := payloadPair(t, tc.protocol)
			p.success(tc.protocol, p.login(v.Conn, LoginRequest{ProtocolVersion: tc.protocol}))
			rounds := 2
			if tc.protocol == 763 {
				rounds = 1
			}
			for round := 1; round <= rounds; round++ {
				if round > 1 {
					if _, _, err := v.HandleFrame([]byte{tc.start}); err != nil {
						t.Fatal(err)
					}
					checkChannels(t, v.Conn, StateReconfiguring, nil, nil)
					if err := v.SendPlay("configuration_acknowledged", nil); err != nil {
						t.Fatal(err)
					}
					p.expect([]byte{tc.ack})
				}
				if tc.protocol >= 764 {
					checkChannels(t, v.Conn, StateConfiguration, nil, nil)
					var calls []string
					var during PluginChannels
					hooks := &ConfigHooks{
						OnStart: func(send func(string, []byte) error) error {
							return send(modproto.RegisterChannel, []byte("local:cfg\x00"))
						},
						OnPayload: func(ch string, data []byte, _ func(string, []byte) error) ([]byte, bool) {
							// 回调内也允许查询，且看到的必须已包含本次增量。
							during = v.PluginChannels()
							calls = append(calls, ch+"="+string(data))
							return nil, false
						},
					}
					done := make(chan error, 1)
					go func() { done <- TraverseConfiguration(v.Conn, v.Reg, tc.protocol, hooks) }()
					p.expect(pluginFrame(tc.cfgUp, "minecraft:register", []byte("local:cfg\x00")...))
					p.write(
						pluginFrame(tc.cfgDown, "minecraft:register", []byte("cfg:z\x00cfg:a")...),
						pluginFrame(tc.cfgDown, "minecraft:register", []byte("\x00cfg:a\x00cfg:z\x00\x00")...),
						pluginFrame(tc.cfgDown, "minecraft:register", []byte("cfg:a\x00bad\x00cfg:b\x00")...),
						pluginFrame(tc.cfgDown, "minecraft:unregister", []byte("cfg:z\x00other:no\x00")...),
						pluginFrame(tc.cfgDown, "minecraft:unregister", []byte("cfg:z")...),
						pluginFrame(tc.cfgDown, "other:register", 0, 255, 0),
						[]byte{tc.finish},
					)
					p.expect([]byte{tc.finish})
					if err := <-done; err != nil {
						t.Fatal(err)
					}
					want := []string{"minecraft:register=cfg:z\x00cfg:a\x00", "minecraft:register=cfg:b\x00", "minecraft:unregister=cfg:z\x00", "other:register=\x00\xff\x00"}
					if !slices.Equal(calls, want) || during.Phase != StateConfiguration || !slices.Equal(during.Local, []string{"local:cfg"}) || !slices.Equal(during.Peer, []string{"cfg:a", "cfg:b"}) {
						t.Fatal("配置增量、未知负载或阶段隔离错误")
					}
				}
				checkChannels(t, v.Conn, StatePlay, nil, nil)
				var calls []string
				v.OnCustomPayload = func(ch string, b []byte) bool {
					calls = append(calls, ch+"="+string(b))
					return true
				}
				receive := func(ch string, b string) {
					t.Helper()
					if _, ok, err := v.HandleFrame(pluginFrame(tc.playDown, ch, []byte(b)...)); err != nil || !ok {
						t.Fatalf("公告处理失败 %v", err)
					}
				}
				send := func(ch string, body string) {
					t.Helper()
					if err := v.SendCustomPayload(ch, []byte(body)); err != nil {
						t.Fatal(err)
					}
					p.expect(pluginFrame(tc.playUp, ch, []byte(body)...))
				}
				send("minecraft:register", "local:two\x00local:one")
				send("minecraft:unregister", "local:two\x00")
				receive("minecraft:register", "peer:b\x00peer:a\x00peer:b")
				receive("minecraft:register", "peer:c\x00peer:b\x00")
				receive("minecraft:register", "\x00\x00peer:b\x00\x00")
				receive("minecraft:register", "invalid\x00\x00")
				receive("minecraft:unregister", "peer:b\x00peer:b")
				receive("minecraft:unregister", "peer:b")
				receive("other:data", "\x00\xff\x00")
				receive("other:data", "\x00\xff\x00")
				want := []string{"minecraft:register=peer:b\x00peer:a\x00", "minecraft:register=peer:c\x00", "minecraft:unregister=peer:b\x00", "other:data=\x00\xff\x00", "other:data=\x00\xff\x00"}
				if !slices.Equal(calls, want) {
					t.Fatal("重复公告被派发或业务数据被改写")
				}
				snap := v.PluginChannels()
				if len(snap.Local) == 0 || len(snap.Peer) == 0 {
					t.Fatal("快照为空")
				}
				snap.Local[0], snap.Peer[0] = "changed:this", "changed:that"
				wantPayloadError(t, v.SendCustomPayload("minecraft:register", []byte("local:good\x00Bad:x")), tc.protocol, StatePlay, ErrPayloadChannel)
				checkChannels(t, v.Conn, StatePlay, []string{"local:one"}, []string{"peer:a", "peer:c"})
				send("demo:fence", "ok")
			}
			v.Close()
			checkChannels(t, v.Conn, StateClosed, nil, nil)
			// 复用注册表，不复用连接的公告集合。
			fresh, other := payloadPair(t, tc.protocol)
			fresh.Reg = v.Reg
			enterTestPhase(t, fresh.Conn, other.Conn, tc.protocol, true)
			checkChannels(t, fresh.Conn, StatePlay, nil, nil)
		})
	}
}

func TestChannelFailedSendAndDisconnect(t *testing.T) {
	v, p := payloadPair(t, 767)
	p.success(767, p.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	cause := errors.New("private-fixture")
	err := TraverseConfiguration(v.Conn, v.Reg, 767, &ConfigHooks{OnStart: func(send func(string, []byte) error) error {
		if err := send("minecraft:register", []byte("local:start")); err != nil {
			return err
		}
		return cause
	}})
	wantPayloadError(t, err, 767, StateConfiguration, cause)
	p.expect(pluginFrame(2, "minecraft:register", []byte("local:start")...))
	checkChannels(t, v.Conn, StateConfiguration, nil, nil)
	// 可控的未启动写队列使满队列结果与调度时序无关。
	c := &Conn{queue: make(chan writeItem), done: make(chan struct{})}
	if err := c.changePhase(763, StateHandshake, StateLogin, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.changePhase(763, StateLogin, StatePlay, nil); err != nil {
		t.Fatal(err)
	}
	r := load763(t)
	wantPayloadError(t, NewVersionedConn(c, r, 763).SendCustomPayload("minecraft:register", []byte("local:never")), 763, StatePlay, ErrQueueFull)
	checkChannels(t, c, StatePlay, nil, nil)
}

func TestChannelCapacityAtomic(t *testing.T) {
	v, p := payloadPair(t, 763)
	p.success(763, p.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
	register := func(b *bytes.Buffer) error {
		_, _, err := v.HandleFrame(pluginFrame(0x17, "minecraft:register", b.Bytes()...))
		return err
	}
	var names bytes.Buffer
	for i := range 8191 {
		fmt.Fprintf(&names, "t:%d\x00", i)
	}
	if err := register(&names); err != nil {
		t.Fatal(err)
	}
	wantPayloadError(t, register(bytes.NewBufferString("t:a\x00t:b")), 763, StatePlay, ErrChannelLimit)
	if got := len(v.PluginChannels().Peer); got != 8191 {
		t.Fatalf("超额公告部分写入了 %d 项", got)
	}
	if err := register(bytes.NewBufferString("t:0\x00t:a")); err != nil {
		t.Fatal(err)
	}
	// 已满时重复注册整批已有频道仍是有效的空操作。注销也只处理已登记的项。
	if err := register(&names); err != nil {
		t.Fatal(err)
	}
	missing := strings.Repeat("not:registered\x00", 10000)
	if _, _, err := v.HandleFrame(pluginFrame(0x17, "minecraft:unregister", []byte(missing)...)); err != nil {
		t.Fatal(err)
	}
	if got := len(v.PluginChannels().Peer); got != 8192 {
		t.Fatalf("未知注销影响了已登记的频道，剩余 %d 项", got)
	}
	if _, _, err := v.HandleFrame(pluginFrame(0x17, "minecraft:unregister", []byte("t:a")...)); err != nil {
		t.Fatal(err)
	}
	if err := register(bytes.NewBufferString("t:b")); err != nil {
		t.Fatal(err)
	}
	snap := v.PluginChannels()
	if len(snap.Peer) != 8192 || !slices.Contains(snap.Peer, "t:b") {
		t.Fatal("释放名额后无法注册")
	}
	other, peer := payloadPair(t, 763)
	peer.success(763, peer.login(other.Conn, LoginRequest{ProtocolVersion: 763}))
	for i := 0; i < 2; i++ {
		var block strings.Builder
		for j := 0; j < 17; j++ {
			fmt.Fprintf(&block, "%d:%02d%s\x00", i, j, strings.Repeat("x", 32000))
		}
		_, _, err := other.HandleFrame(pluginFrame(0x17, "minecraft:register", []byte(block.String())...))
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			wantPayloadError(t, err, 763, StatePlay, ErrChannelLimit)
		}
	}
	if len(other.PluginChannels().Peer) != 17 {
		t.Fatal("超出字节预算后部分更新")
	}
}

func TestChannelConcurrentSessions(t *testing.T) {
	a, pa := payloadPair(t, 763)
	b, pb := payloadPair(t, 763)
	b.Reg = a.Reg
	pa.success(763, pa.login(a.Conn, LoginRequest{ProtocolVersion: 763}))
	pb.success(763, pb.login(b.Conn, LoginRequest{ProtocolVersion: 763}))
	start := make(chan struct{})
	done := make(chan error, 2)
	for v, own := range map[*VersionedConn]string{a: "a:channel", b: "b:channel"} {
		go func() {
			<-start
			for range 100 {
				for _, item := range []struct{ ch, data string }{{"minecraft:register", own + "\x00shared:test"}, {"minecraft:unregister", "shared:test"}} {
					if _, _, err := v.HandleFrame(pluginFrame(0x17, item.ch, []byte(item.data)...)); err != nil {
						done <- err
						return
					}
				}
			}
			done <- nil
		}()
	}
	close(start)
	for range 100 {
		for _, entry := range []struct {
			v     *VersionedConn
			other string
		}{{a, "b:channel"}, {b, "a:channel"}} {
			if slices.Contains(entry.v.PluginChannels().Peer, entry.other) {
				t.Fatal("共享注册表的并发连接互相污染")
			}
		}
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	checkChannels(t, a.Conn, StatePlay, nil, []string{"a:channel"})
	checkChannels(t, b.Conn, StatePlay, nil, []string{"b:channel"})
}
