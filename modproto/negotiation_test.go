package modproto

import "testing"

func TestFabricNegotiationState(t *testing.T) {
	state := NewFabricNegotiation(SimProfile{Channels: []string{"test:sync", "test:sync"}})
	channel, initial := state.InitialRegistration()
	if channel != RegisterChannel {
		t.Fatalf("Fabric 首发通道=%q", channel)
	}
	registered := ParseChannelRegistration(initial)
	if len(registered) != 1 || registered[0] != "test:sync" {
		t.Fatalf("Fabric 首发通道=%v", registered)
	}
	state.HandleConfigPayload(RegisterChannel, ChannelRegistration([]string{"minecraft:brand", "test:sync"}))
	if got := state.RegisteredChannels(); len(got) != 2 {
		t.Fatalf("Fabric 注册状态=%v", got)
	}
	state.HandleConfigPayload("minecraft:unregister", ChannelRegistration([]string{"test:sync"}))
	if got := state.RegisteredChannels(); len(got) != 1 || got[0] != "minecraft:brand" {
		t.Fatalf("Fabric 注销状态=%v", got)
	}
}

func TestNeoForgeNegotiationStateDelegates(t *testing.T) {
	state := NewNeoForgeNegotiation(SimProfile{Channels: []string{"test:sync"}})
	responses := state.HandleConfigPayloads("neoforge:feature_flags", nil)
	if len(responses) != 1 || responses[0].Channel != "neoforge:feature_flags_ack" || len(responses[0].Data) != 0 {
		t.Fatalf("NeoForge feature_flags 应答=%+v", responses)
	}
	response, respond := state.HandleConfigPayload("neoforge:feature_flags", nil)
	if !respond || len(response) != 0 {
		t.Fatalf("兼容单应答接口=%v,%v", response, respond)
	}
}

func TestForgePlayHandshakeState(t *testing.T) {
	state := NewForgePlayHandshake(SimProfile{Mods: []ModDefinition{{ID: "testmod", Version: "1"}}})
	for _, test := range []struct {
		name       string
		body       []byte
		wantReply  bool
		wantOpcode byte
	}{
		{name: "registry", body: []byte{3}, wantReply: true, wantOpcode: 99},
		{name: "config", body: []byte{4}, wantReply: true, wantOpcode: 99},
		{name: "moddata", body: []byte{5}, wantReply: false},
		{name: "ack", body: []byte{99}, wantReply: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			response, recognized := state.Handle(test.body)
			if !recognized || (len(response) > 0) != test.wantReply {
				t.Fatalf("recognized=%v response=%x", recognized, response)
			}
			if test.wantReply && response[0] != test.wantOpcode {
				t.Fatalf("opcode=%d", response[0])
			}
		})
	}
	if response, recognized := state.Handle([]byte{127}); recognized || response != nil {
		t.Fatalf("未知 play 消息被识别: %x,%v", response, recognized)
	}
}
