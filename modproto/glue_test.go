package modproto

import (
	"testing"
)

func TestLoginHandlerForgeFlow(t *testing.T) {
	profile := SimProfile{
		Loader: LoaderForge,
		Mods:   []ModDefinition{{ID: "testmod", Version: "1.0"}},
	}
	h := LoginHandler(profile)

	// 伪 server 首条握手请求
	serverList := append([]byte{1}, encodeFakeS2CModList([]string{"minecraft"}, map[string]string{"fml:handshake": "FML3"}, nil)...)
	wrapped := EncodeForgeWrapper(ForgeHandshakeChannel, serverList)
	resp, ok := h(1, ForgeLoginWrapper, wrapped)
	if !ok {
		t.Fatalf("forge 登录请求未应答")
	}
	// 应答应是合法包裹且 body 可解
	w, err := ParseForgeWrapper(resp)
	if err != nil {
		t.Fatalf("应答解包失败: %v", err)
	}
	ml, err := ParseForgeModListReply(w.Body[1:])
	if err != nil {
		t.Fatalf("应答体解析失败: %v", err)
	}
	found := false
	for _, m := range ml.Mods {
		if m == "testmod" {
			found = true
		}
	}
	if !found {
		t.Errorf("应答缺 testmod")
	}

	// 非 forge 通道不理解
	if _, ok := h(2, "other:thing", nil); ok {
		t.Errorf("非 forge 通道误应答")
	}
}

func TestPlayAnnounceSequence(t *testing.T) {
	// forge 画像：FML3 协商在 login 完成，play 宣告跳过——
	// forge 服务端 play 早期 custom_payload 即踢出（真机实证，TODO 根因待查）
	forge := PlayAnnounce(SimProfile{Loader: LoaderForge, Channels: []string{"mymod:net"}})
	if forge != nil {
		t.Errorf("forge 画像应跳过 play 宣告: %v", forge)
	}
	// fabric 画像：register + brand 正常宣告
	seq := PlayAnnounce(SimProfile{Loader: LoaderFabric, Channels: []string{"mymod:net"}})
	if len(seq) != 2 {
		t.Fatalf("宣告序列长度 %d", len(seq))
	}
	if seq[0][0] != RegisterChannel {
		t.Errorf("首条应为 register: %q", seq[0][0])
	}
	if seq[1][0] != ClientBrandChannel {
		t.Errorf("次条应为 brand: %q", seq[1][0])
	}
	channels := ParseChannelRegistration([]byte(seq[0][1]))
	hasCustom := false
	for _, c := range channels {
		if c == "mymod:net" {
			hasCustom = true
		}
	}
	if !hasCustom {
		t.Errorf("注册列表缺自定义通道: %v", channels)
	}
}
