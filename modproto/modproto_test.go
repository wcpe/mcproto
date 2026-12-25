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
	data := EncodeForgeWrapper(ForgeHandshakeChannel, body)
	w, err := ParseForgeWrapper(data)
	if err != nil {
		t.Fatalf("解包失败: %v", err)
	}
	if w.Channel != ForgeHandshakeChannel {
		t.Errorf("通道 %q", w.Channel)
	}
	if len(w.Body) != 4 || w.Body[3] != 4 {
		t.Errorf("body %v", w.Body)
	}
}

func TestForgeModListRoundTrip(t *testing.T) {
	// 构造一份伪 server modlist（与 encode 对称的格式）
	mods := []string{"minecraft", "forge", "examplemod"}
	channels := map[string]string{"fml:handshake": "FML3"}
	regs := []string{"minecraft:block", "minecraft:item"}
	reply := encodeFakeS2CModList(mods, channels, regs)
	ml, err := ParseForgeModList(reply)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(ml.Mods) != 3 || ml.Mods[2] != "examplemod" {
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

	// S2CModList（鉴别符 1 + 四段式）→ 应答鉴别符 2 的 reply
	body := append([]byte{1}, encodeFakeS2CModList([]string{"minecraft", "forge"}, map[string]string{"fml:handshake": "FML3"}, []string{"minecraft:block"})...)
	w := ForgeWrapper{Channel: ForgeHandshakeChannel, Body: body}
	resp, ok := hs.HandleLoginWrapper(w)
	if !ok {
		t.Fatalf("modlist 未应答")
	}
	if len(resp) < 2 || resp[0] != 2 {
		t.Fatalf("应答鉴别符应为 2: %v", resp)
	}
	ml, err := ParseForgeModListReply(resp[1:])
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

	// S2CRegistry（鉴别符 3）→ ack（鉴别符 99 空体）
	w2 := ForgeWrapper{Channel: ForgeHandshakeChannel, Body: []byte{3, 9, 9}}
	resp2, ok := hs.HandleLoginWrapper(w2)
	if !ok || len(resp2) != 1 || resp2[0] != 99 {
		t.Errorf("registry ack 异常: %v ok=%v", resp2, ok)
	}

	// S2CConfigData（鉴别符 4）→ ack
	w3 := ForgeWrapper{Channel: ForgeHandshakeChannel, Body: []byte{4, 1}}
	resp3, ok := hs.HandleLoginWrapper(w3)
	if !ok || len(resp3) != 1 || resp3[0] != 99 {
		t.Errorf("config ack 异常: %v ok=%v", resp3, ok)
	}

	// S2CModData（鉴别符 5）→ 消费但不回包：respond=false 且 nil 体，
	// 胶水层依此不发出任何字节（空包裹会触发服务端 empty payload 错误）
	w4 := ForgeWrapper{Channel: ForgeHandshakeChannel, Body: []byte{5, 0}}
	resp4, ok := hs.HandleLoginWrapper(w4)
	if ok || resp4 != nil {
		t.Errorf("moddata 应不回包: %v ok=%v", resp4, ok)
	}

	// 非握手通道不应答
	w5 := ForgeWrapper{Channel: "other:channel", Body: nil}
	if _, ok := hs.HandleLoginWrapper(w5); ok {
		t.Errorf("非握手通道误应答")
	}
}

func TestSimProfileValidate(t *testing.T) {
	good := SimProfile{Mods: []ModDefinition{{ID: "examplemod_1", Version: "1"}}}
	if err := good.Validate(); err != nil {
		t.Errorf("合法画像误报: %v", err)
	}
	bad := SimProfile{Mods: []ModDefinition{{ID: "Bad-Mod", Version: "1"}}}
	if err := bad.Validate(); err == nil {
		t.Errorf("非法 modid 未检出")
	}
	for _, loader := range []LoaderKind{LoaderFabric, LoaderForge, LoaderNeoForge} {
		if err := (SimProfile{Loader: loader, Channels: []string{"test:sync"}}).Validate(); err != nil {
			t.Errorf("合法画像 %s 误报: %v", loader, err)
		}
	}
	if err := (SimProfile{Channels: []string{"test:sync\x00other:channel"}}).Validate(); err == nil {
		t.Error("单个通道名不得包含注册分隔符")
	}
	unknown := SimProfile{Loader: LoaderKind("quilt")}
	if err := unknown.Validate(); err == nil {
		t.Errorf("未知加载器未检出")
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

// encodeFakeS2CModList 测试用四段式 S2C 列表编码（与 C2S reply 格式不对称）。
func encodeFakeS2CModList(mods []string, channels map[string]string, regs []string) []byte {
	out := []byte{}
	putVarint := func(v int) {
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if v != 0 {
				b |= 0x80
			}
			out = append(out, b)
			if v == 0 {
				break
			}
		}
	}
	putStr := func(x string) {
		putVarint(len(x))
		out = append(out, x...)
	}
	putVarint(len(mods))
	for _, m := range mods {
		putStr(m)
	}
	putVarint(len(channels))
	for ch, ver := range channels {
		putStr(ch)
		putStr(ver)
	}
	putVarint(len(regs))
	for _, r := range regs {
		putStr(r)
	}
	putVarint(0) // dataPackRegistries 空
	return out
}
