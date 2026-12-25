package modproto

import "testing"

func TestFabricNegotiationState(t *testing.T) {
	state := NewFabricNegotiation(SimProfile{Channels: []string{"test:sync", "", "test:sync"}})
	channel, initial := state.InitialRegistration()
	if channel != RegisterChannel {
		t.Fatalf("Fabric 首发通道=%q", channel)
	}
	registered := ParseChannelRegistration(initial)
	if len(registered) != 1 || registered[0] != "test:sync" {
		t.Fatalf("Fabric 首发通道=%v", registered)
	}
	for _, ch := range []string{"test:sync", "minecraft:brand", "test:sync"} {
		if reply, respond := state.HandleConfigPayload(RegisterChannel, []byte(ch)); respond || reply != nil {
			t.Fatalf("注册不应触发回包: %x", reply)
		}
	}
	if got := state.RegisteredChannels(); len(got) != 2 || got[0] != "minecraft:brand" || got[1] != "test:sync" {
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
	for _, ch := range []string{"minecraft:brand", "minecraft:register", "test:sync"} {
		if got := state.HandleConfigPayloads(ch, nil); len(got) != 0 {
			t.Fatalf("普通服务器通道 %s 不应产生额外应答: %+v", ch, got)
		}
	}
	response, respond := state.HandleConfigPayload("neoforge:feature_flags", nil)
	if !respond || len(response) != 0 {
		t.Fatalf("兼容单应答接口=%v,%v", response, respond)
	}
}

func TestForgePlayHandshakeState(t *testing.T) {
	state := NewForgePlayHandshake(SimProfile{Mods: []ModDefinition{{ID: "testmod", Version: "1"}}})
	query := append([]byte{1}, encodeFakeS2CModList([]string{"minecraft"}, map[string]string{"test:sync": "3"}, nil)...)
	reply, ok := state.Handle(query)
	if !ok || len(reply) < 2 || reply[0] != 2 {
		t.Fatalf("模组列表应答无效: %x", reply)
	}
	list, err := ParseForgeModListReply(reply[1:])
	if err != nil || len(list.Mods) != 1 || list.Mods[0] != "testmod" || list.Channels["test:sync"] != "3" || list.Channels["fml:handshake"] != "FML3" {
		t.Fatalf("模组列表或通道版本错误: %+v, %v", list, err)
	}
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
