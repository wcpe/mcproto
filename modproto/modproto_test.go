package modproto

import (
	"testing"
)

func TestChannelRegistrationRoundTrip(t *testing.T) {
	channels := []string{"fml:handshake", "fml:play", "mymod:custom"}
	data := ChannelRegistration(channels)
	back := ParseChannelRegistration(data)
	if len(back) != len(channels) {
		t.Fatalf("通道数 %d vs %d", len(back), len(channels))
	}
	for i, c := range channels {
		if back[i] != c {
			t.Errorf("通道 %d %q vs %q", i, back[i], c)
		}
	}
}

func TestBrandRoundTrip(t *testing.T) {
	data := EncodeBrand("forge")
	if got := DecodeBrand(data); got != "forge" {
		t.Errorf("brand %q", got)
	}
}

func TestForgeWrapperRoundTrip(t *testing.T) {
	body := []byte{1, 2, 3, 4}
	data := EncodeForgeWrapper(ForgeHandshakeChannel, 7, body)
	w, err := ParseForgeWrapper(data)
	if err != nil {
		t.Fatalf("解包失败: %v", err)
	}
	if w.Channel != ForgeHandshakeChannel {
		t.Errorf("通道 %q", w.Channel)
	}
	if w.Index != 7 {
		t.Errorf("index %d", w.Index)
	}
	if len(w.Body) != 4 || w.Body[3] != 4 {
		t.Errorf("body %v", w.Body)
	}
}

func TestForgeModListRoundTrip(t *testing.T) {
	// 构造一份伪 server modlist（与 encode 对称的格式）
	mods := []string{"minecraft", "forge", "allincore"}
	channels := map[string]string{"fml:handshake": "FML3"}
	regs := []string{"minecraft:block", "minecraft:item"}
	reply := EncodeForgeModListReply(mods, channels, regs)
	// reply 与 S2CModList 同构（mod 串列表+通道表+注册表列表），用 parse 验证
	ml, err := ParseForgeModList(reply)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(ml.Mods) != 3 || ml.Mods[2] != "allincore" {
		t.Errorf("mods %+v", ml.Mods)
	}
	if ml.Channels["fml:handshake"] != "FML3" {
		t.Errorf("channels %+v", ml.Channels)
	}
	if len(ml.Registries) != 2 {
		t.Errorf("registries %+v", ml.Registries)
	}
}

func TestForgeHandshakeStateMachine(t *testing.T) {
	profile := SimProfile{
		Loader: LoaderForge,
		Mods:   []ModDefinition{{ID: "testmod", Version: "1.0"}},
	}
	hs := NewForgeHandshake(profile)

	// 模拟 server 第一条 S2CModList（用 reply 同构构造伪 server 负载）
	serverList := EncodeForgeModListReply([]string{"minecraft", "forge"}, map[string]string{"fml:handshake": "FML3"}, []string{"minecraft:block"})
	w := ForgeWrapper{Channel: ForgeHandshakeChannel, Index: 1, Body: serverList}
	resp, ok := hs.HandleLoginWrapper(w)
	if !ok {
		t.Fatalf("首条未应答")
	}
	// 应答应可解析且含 testmod
	ml, err := ParseForgeModList(resp)
	if err != nil {
		t.Fatalf("应答解析失败: %v", err)
	}
	found := false
	for _, m := range ml.Mods {
		if m == "testmod" {
			found = true
		}
	}
	if !found {
		t.Errorf("应答 modlist 缺 testmod: %+v", ml.Mods)
	}

	// 第二条 registry → ack 空体
	w2 := ForgeWrapper{Channel: ForgeHandshakeChannel, Index: 2, Body: []byte{9, 9}}
	resp2, ok := hs.HandleLoginWrapper(w2)
	if !ok || len(resp2) != 0 {
		t.Errorf("ack 应答异常 len=%d ok=%v", len(resp2), ok)
	}

	// 非握手通道不应答
	w3 := ForgeWrapper{Channel: "other:channel", Index: 3, Body: nil}
	if _, ok := hs.HandleLoginWrapper(w3); ok {
		t.Errorf("非握手通道误应答")
	}
}

func TestSimProfileValidate(t *testing.T) {
	good := SimProfile{Mods: []ModDefinition{{ID: "allincore_1", Version: "1"}}}
	if err := good.Validate(); err != nil {
		t.Errorf("合法画像误报: %v", err)
	}
	bad := SimProfile{Mods: []ModDefinition{{ID: "Bad-Mod", Version: "1"}}}
	if err := bad.Validate(); err == nil {
		t.Errorf("非法 modid 未检出")
	}
}

func TestChannelsForLoader(t *testing.T) {
	p := SimProfile{Loader: LoaderForge, Channels: []string{"mymod:net"}}
	ch := ChannelsForLoader(p)
	hasHandshake := false
	for _, c := range ch {
		if c == ForgeHandshakeChannel {
			hasHandshake = true
		}
	}
	if !hasHandshake {
		t.Errorf("forge 通道集缺握手通道: %v", ch)
	}
}
