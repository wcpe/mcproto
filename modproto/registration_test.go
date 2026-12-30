package modproto

import (
	"bytes"
	"slices"
	"sync"
	"testing"
)

func TestRegistrationSamples(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{"b:two\x00a:one", []string{"b:two", "a:one"}},
		{"b:two\x00a:one\x00", []string{"b:two", "a:one"}},
		{"\x00b:two\x00\x00a:one\x00b:two\x00\x00", []string{"b:two", "a:one"}},
		{"\x00\x00", nil},
		{"b:two\x00Bad:x\x00:x\x00a:\x00a:b:c\x00no_namespace\x00\xff\x00d.d:sub/path-2_3", []string{"b:two", "d.d:sub/path-2_3"}},
	} {
		if got := ParseChannelRegistration([]byte(tc.raw)); !slices.Equal(got, tc.want) {
			t.Errorf("公告解析不符 %q", got)
		}
	}
	input := []string{"b:two", "", "bad:up\x00t:injected", "a:one", "b:two", "bad:Upper"}
	if data := ChannelRegistration(input); !bytes.Equal(data, []byte("b:two\x00a:one\x00")) {
		t.Error("编码顺序、去重或分隔符错误")
	}
	for _, ch := range []string{"bad:Upper", "bad:x\x00t:injected", "missing", ":path", "a:b:c", "b:", "b:z y"} {
		if err := (SimProfile{Channels: []string{ch}}).Validate(); err == nil {
			t.Error("非法频道未被拒绝")
		}
	}
}

func TestFabricRoundScope(t *testing.T) {
	profile := SimProfile{Loader: LoaderFabric, Channels: []string{"z:local", "a:local", "z:local", ""}}
	state := NewFabricNegotiation(profile)
	profile.Channels[0] = "changed:later"
	local := state.LocalChannels()
	if !slices.Equal(local, []string{"a:local", "z:local"}) {
		t.Fatal("本地声明受画像后续修改影响")
	}
	local[0] = "changed:local"
	ch, body := state.BeginConfiguration()
	if ch != RegisterChannel || string(body) != "z:local\x00a:local\x00" || len(state.RegisteredChannels()) != 0 {
		t.Fatal("本地公告混入对端视图")
	}
	body[0] = 'x'
	for _, raw := range []string{"peer:b\x00peer:a", "peer:c\x00\x00peer:b\x00", "peer:a", "bad\x00peer:c"} {
		if b, reply := state.HandleConfigPayload(RegisterChannel, []byte(raw)); reply || b != nil {
			t.Fatal("注册不应自动回复")
		}
	}
	_, _ = state.InitialRegistration()
	got := state.RegisteredChannels()
	if !slices.Equal(got, []string{"peer:a", "peer:b", "peer:c"}) {
		t.Fatal("注册未累加或重读本地公告清空了对端")
	}
	got[0] = "changed:peer"
	for range 2 {
		state.HandleConfigPayload(UnregisterChannel, []byte("peer:b\x00missing:x\x00"))
	}
	state.HandleConfigPayload("other:register", []byte("peer:x"))
	if !slices.Equal(state.RegisteredChannels(), []string{"peer:a", "peer:c"}) {
		t.Fatal("注销影响了其他频道")
	}
	_, body = state.BeginConfiguration()
	if string(body) != "z:local\x00a:local\x00" || len(state.RegisteredChannels()) != 0 {
		t.Fatal("新配置轮次继承了旧状态")
	}
}

func TestFabricConcurrentSessions(t *testing.T) {
	a := NewFabricNegotiation(SimProfile{Channels: []string{"local:a"}})
	b := NewFabricNegotiation(SimProfile{Channels: []string{"local:b"}})
	var wg sync.WaitGroup
	for state, id := range map[*FabricNegotiationState]string{a: "peer:a", b: "peer:b"} {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 200 {
				state.HandleConfigPayload(RegisterChannel, []byte(id+"\x00peer:extra"))
				state.HandleConfigPayload(UnregisterChannel, []byte("peer:extra"))
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				for _, name := range state.RegisteredChannels() {
					if name != id && name != "peer:extra" {
						t.Error("不同会话互相污染")
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	if !slices.Equal(a.RegisteredChannels(), []string{"peer:a"}) || !slices.Equal(b.RegisteredChannels(), []string{"peer:b"}) {
		t.Fatal("并发会话的结果不符")
	}
}
