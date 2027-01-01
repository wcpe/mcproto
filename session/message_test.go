package session

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

// 独立对端样本按 Java 1.20.1 和 1.21.1 的四种 Clientbound 消息包手写。
// 这里固定真实 play 下行包号和字段顺序，不调用 schema 写入器、NBT 写入器或本库发包函数。
func messageString(s string) []byte {
	return append(binary.AppendUvarint(nil, uint64(len(s))), s...)
}

func messageNBT(s string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{8}, uint16(len(s))), s...)
}

const messageNested = "\x0a\x08\x00\x04text\x00\x03中" +
	"\x09\x00\x05extra\x0a\x00\x00\x00\x02" +
	"\x08\x00\x04text\x00\x03文\x00" +
	"\x08\x00\x09translate\x00\x03key\x09\x00\x04with\x08\x00\x00\x00\x02\x00\x03甲\x00\x03乙\x00\x00"

func playerMessageBody(protocol int32, text string, unsigned []byte, filter byte) []byte {
	var b []byte
	if protocol >= 770 {
		b = append(b, 1)
	}
	b = append(b, make([]byte, 16)...)
	b = append(b, 1, 0)
	b = append(b, messageString(text)...)
	b = append(b, make([]byte, 16)...)
	b = append(b, 0)
	if unsigned != nil {
		b = append(b, 1)
		b = append(b, unsigned...)
	} else {
		b = append(b, 0)
	}
	b = append(b, filter)
	if filter == 2 {
		b = append(b, 1)
		b = append(b, make([]byte, 8)...)
	}
	return append(b, messageDecoration(protocol)...)
}

func messageDecoration(protocol int32) []byte {
	// 767 起注册表引用从 1 开始，0 表示内联装饰。
	if protocol >= 767 {
		return append(append([]byte{1}, messageNBT("source")...), 0)
	}
	if protocol >= 765 {
		return append(append([]byte{0}, messageNBT("source")...), 0)
	}
	return append(append([]byte{0}, messageString(`{"text":"source"}`)...), 0)
}

func messageConn(t testing.TB, protocol int32) *VersionedConn {
	t.Helper()
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		t.Fatal(err)
	}
	return NewVersionedConn(nil, reg, protocol)
}

func TestDecodeMessageSamples(t *testing.T) {
	const old = `{"text":"中","extra":[{"text":"文","color":"red"},{"translate":"key","with":[{"text":"甲"},"乙"]}],"hoverEvent":{"action":"show_text","contents":"不可见"}}`
	conns := map[int32]*VersionedConn{763: messageConn(t, 763), 767: messageConn(t, 767)}
	for _, tc := range []struct {
		proto   int32
		id      byte
		packet  string
		body    []byte
		kind    MessageKind
		text    string
		literal bool
	}{
		{763, 0x64, "system_chat", append(messageString(old), 0), MessageSystem, "中文key(甲, 乙)", false},
		{763, 0x64, "system_chat", append(messageString(`{"translate":"n","with":[9007199254740993,true,0.75]}`), 0), MessageSystem, "n(9007199254740993, true, 0.75)", false},
		{763, 0x64, "system_chat", append(messageString(`[{"":"不可见"},"后缀"]`), 0), MessageSystem, "后缀", false},
		{767, 0x6c, "system_chat", append([]byte(messageNested), 0), MessageSystem, "中文key(甲, 乙)", false},
		{763, 0x64, "system_chat", append(messageString(`"动作"`), 1), MessageActionBar, "动作", true},
		{767, 0x6c, "system_chat", append(messageNBT("栏"), 1), MessageActionBar, "栏", true},
		{763, 0x46, "action_bar", messageString(`["甲",{"text":"乙","extra":["丙"]}]`), MessageActionBar, "甲乙丙", true},
		{767, 0x4c, "action_bar", messageNBT("提示"), MessageActionBar, "提示", true},
		{763, 0x35, "player_chat", playerMessageBody(763, `{"text":"按字面显示"}`, nil, 0), MessageChat, `{"text":"按字面显示"}`, true},
		{767, 0x39, "player_chat", playerMessageBody(767, "玩家", nil, 0), MessageChat, "玩家", true},
		{763, 0x35, "player_chat", playerMessageBody(763, "原文", messageString(old), 0), MessageChat, "中文key(甲, 乙)", false},
		{767, 0x39, "player_chat", playerMessageBody(767, "原文", []byte(messageNested), 0), MessageChat, "中文key(甲, 乙)", false},
		{763, 0x1b, "profileless_chat", append(messageString(`{"text":"代发"}`), messageDecoration(763)...), MessageChat, "代发", true},
		{767, 0x1e, "profileless_chat", append(messageNBT("代发"), messageDecoration(767)...), MessageChat, "代发", true},
		{763, 0x64, "system_chat", append(messageString(`{"selector":"@a","extra":["后缀"]}`), 0), MessageSystem, "后缀", false},
		{767, 0x6c, "system_chat", []byte("\x0a\x08\x00\x07unknown\x00\x01X\x00\x00"), MessageSystem, "", false},
		{767, 0x6c, "system_chat", []byte{10, 0, 0}, MessageSystem, "", false},
		{763, 0x64, "system_chat", append(messageString(`{"translate":"key"}`), 0), MessageSystem, "key", false},
		{763, 0x64, "system_chat", append(messageString(`""`), 0), MessageSystem, "", true},
		{767, 0x6c, "system_chat", append(messageNBT(""), 0), MessageSystem, "", true},
		// Java DataOutput.writeUTF 将 NUL 和补充平面字符分别编码为 2 字节和两个代理项。
		{767, 0x6c, "system_chat", []byte("\x08\x00\x08\xc0\x80\xed\xa0\xbd\xed\xb8\x80\x00"), MessageSystem, "\x00😀", true},
	} {
		v := conns[tc.proto]
		raw := append([]byte{tc.id}, tc.body...)
		name, consumed, err := v.HandleFrame(raw)
		if err != nil || consumed || name != tc.packet {
			t.Fatalf("协议 %d 包号 %#x 路由错误 %s %v", tc.proto, tc.id, name, err)
		}
		msg, ok, err := v.DecodeMessage(name, raw[1:], true)
		if err != nil || !ok || msg.Packet != name || msg.Kind != tc.kind || msg.Text != tc.text || msg.Literal != tc.literal || !json.Valid(msg.Component) || msg.Filtered {
			t.Fatalf("协议 %d %s 正文错误 %q %v %v", tc.proto, name, msg.Text, msg.Kind, err)
		}
		if bytes.Contains(msg.Component, []byte("source")) || strings.Contains(tc.text, "key(") && !bytes.Contains(msg.Component, []byte("with")) {
			t.Fatal("组件混入发送者或翻译参数丢失")
		}
		if tc.proto == 763 && tc.packet == "system_chat" && tc.text == "中文key(甲, 乙)" && string(msg.Component) != old {
			t.Fatal("原始 JSON 组件发生变化")
		}
		lite, ok, err := v.DecodeMessage(name, raw[1:], false)
		if err != nil || !ok || lite.Text != msg.Text || lite.Component != nil {
			t.Fatal("未请求原始组件时的解码错误")
		}
		for i := 0; i < len(tc.body); i++ {
			m, known, err := v.DecodeMessage(name, tc.body[:i], true)
			if err == nil || !known || m.Text != "" || m.Component != nil {
				t.Fatalf("协议 %d %s 在 %d 字节处未拒绝截断", tc.proto, name, i)
			}
		}
	}
}

// Paper 1.21.1 的 ComponentSerialization.CODEC 经 NbtOps 和 NbtIo.writeAnyTag
// 生成的独立样本。混合列表以空键包装非复合元素，同类整数会压成对应的数组标签。
func TestDecodeMessageServerComponents(t *testing.T) {
	v := messageConn(t, 767)
	for _, tc := range []struct{ raw, want string }{
		{"0a09000565787472610a000000020800000003e69687000900047769746808000000020003e794b20003e4b9990800097472616e736c61746500036b657900080004746578740003e4b8ad00", "中文key(甲, 乙)"},
		{"0a090004776974680a000000030800000003e794b2000300000000000400080005636f6c6f720003726564080004746578740003e4b999000800097472616e736c61746500036b657900", "key(甲, 4, 乙)"},
		{"0a0700047769746800000004000102e90800097472616e736c61746500036e756d00", "num(0, 1, 2, -23)"},
		{"0a0b0004776974680000000200000003000000040800097472616e736c61746500036e756d00", "num(3, 4)"},
		{"0a0c00047769746800000002000000000000000300200000000000010800097472616e736c61746500036e756d00", "num(3, 9007199254740993)"},
		{"0a0900047769746802000000020006fff80800097472616e736c61746500036e756d00", "num(6, -8)"},
		{"0a0900047769746805000000024060000040e800000800097472616e736c61746500036e756d00", "num(3.5, 7.25)"},
	} {
		raw, err := hex.DecodeString(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, include := range []bool{false, true} {
			m, known, err := v.DecodeMessage("system_chat", append(raw, 0), include)
			if err != nil || !known || m.Kind != MessageSystem || m.Literal || m.Text != tc.want || include != (m.Component != nil) || include && !json.Valid(m.Component) {
				t.Errorf("服务端组件得到 %q，期望 %q，错误 %v", m.Text, tc.want, err)
			}
			if include && tc.want == "中文key(甲, 乙)" && !bytes.Contains(m.Component, []byte(`{"":"文"}`)) {
				t.Error("渲染正文时改写了原始 NBT 组件结构")
			}
		}
	}
}

func TestDecodeMessageSignedAndInline(t *testing.T) {
	v := messageConn(t, 767)
	// 发送者、历史签名、注册表内联装饰和可选目标均应完整消费，但不能混入正文。
	body := append(make([]byte, 16), 1, 1)
	body = append(body, bytes.Repeat([]byte{0x31}, 256)...)
	body = append(body, messageString("聊天")...)
	body = append(body, make([]byte, 16)...)
	body = append(body, 2, 0)
	body = append(body, bytes.Repeat([]byte{0x32}, 256)...)
	body = append(body, 1, 0, 0, 0)
	for range 2 {
		body = append(body, messageString("decoration")...)
		body = append(body, 2, 1, 0, 10, 0)
	}
	body = append(body, messageNBT("sender")...)
	body = append(body, 1)
	body = append(body, messageNBT("target")...)
	msg, ok, err := v.DecodeMessage("player_chat", body, true)
	if err != nil || !ok || msg.Text != "聊天" || string(msg.Component) != `"聊天"` {
		t.Fatal("带签名的内联聊天字段错位")
	}
}

func TestDecodeMessageArrayCounts(t *testing.T) {
	v := messageConn(t, 767)
	raw := playerMessageBody(767, "x", nil, 0)
	// 与有效包只有一个差别，原本为空的历史列表被声明为负长度。
	bad := append(bytes.Clone(raw[:36]), 0xff, 0xff, 0xff, 0xff, 0x0f)
	bad = append(bad, raw[37:]...)
	if _, _, err := v.DecodeMessage("player_chat", bad, false); err == nil {
		t.Fatal("负的历史消息数被当作空列表")
	}
}

func TestDecodeMessageInvalidChatFields(t *testing.T) {
	v := messageConn(t, 767)
	// 显式声明显示组件存在却只给出 TAG_End，不得按组件缺省回退到原始聊天。
	for _, raw := range [][]byte{
		playerMessageBody(767, "hidden", []byte{0}, 0),
		playerMessageBody(767, "hidden", nil, 3),
	} {
		m, known, err := v.DecodeMessage("player_chat", raw, true)
		if !known || err == nil || m.Text != "" || m.Component != nil {
			t.Error("无效显示组件或过滤标识导致返回原始聊天")
		}
	}
	// 负引用后仍提供完整的装饰字段，避免把尾部截断误当作引用校验。
	body := append(messageNBT("代发"), 0xff, 0xff, 0xff, 0xff, 0x0f)
	body = append(body, messageDecoration(767)[1:]...)
	if _, _, err := v.DecodeMessage("profileless_chat", body, false); err == nil {
		t.Error("接受了负的聊天类型引用")
	}
}

func TestDecodeMessageInvalidAndFiltered(t *testing.T) {
	v := messageConn(t, 767)
	if _, ok, err := v.DecodeMessage("keep_alive", nil, false); ok || err != nil {
		t.Fatal("误识别为消息")
	}
	for _, f := range []byte{1, 2} {
		m, ok, err := v.DecodeMessage("player_chat", playerMessageBody(767, "hidden", messageNBT("also hidden"), f), true)
		if err != nil || !ok || !m.Filtered || m.Text != "" || m.Component != nil {
			t.Fatal("返回了待过滤的正文")
		}
	}
	for _, body := range [][]byte{{0, 0}, {8, 0, 1, 255, 0}, {10, 0, 0, 0}, {8, 0, 1, 'x', 2}, {42, 0}} {
		if _, ok, err := v.DecodeMessage("system_chat", body, true); !ok || err == nil {
			t.Fatal("错误 NBT 或尾部未被拒绝")
		}
	}
	prefix := playerMessageBody(767, "x", nil, 0)[:36]
	for _, count := range [][]byte{{0xff, 0xff, 0xff, 0xff, 0x0f}, {0xff, 0xff, 0xff, 0xff, 0x07}} {
		if _, _, err := v.DecodeMessage("player_chat", append(bytes.Clone(prefix), count...), false); err == nil {
			t.Fatal("签名历史计数无效")
		}
	}
	v = messageConn(t, 763)
	for _, s := range []string{`{"text":"private-fixture"`, `{"text":"x","extra":4}`, `{"text":"x"}{}`, `null`, `{"translate":"key","with":4}`, strings.Repeat("[", 70) + `"x"` + strings.Repeat("]", 70)} {
		if _, ok, err := v.DecodeMessage("system_chat", append(messageString(s), 0), true); !ok || err == nil || strings.Contains(err.Error(), "private-fixture") {
			t.Fatal("无效 JSON 被接受或回显")
		}
	}
	m, _, err := v.DecodeMessage("system_chat", append(messageString(`{"text":"随后"}`), 0), false)
	if err != nil || m.Text != "随后" {
		t.Fatal("前一帧错误污染后续帧")
	}
}

func TestDecodeMessageSizeLimit(t *testing.T) {
	v := messageConn(t, 767)
	// 用合法的附加字节数组补足长度，确认拒绝的是超限包而非格式错误。
	const prefix = "\x0a\x08\x00\x04text\x00\x02ok\x07\x00\x04data"
	for _, size := range []int{1 << 20, 1<<20 + 1} {
		body := make([]byte, size)
		copy(body, prefix)
		// 尾部保留复合标签结束符和动作栏标记。
		binary.BigEndian.PutUint32(body[len(prefix):], uint32(size-len(prefix)-4-2))
		m, known, err := v.DecodeMessage("system_chat", body, false)
		if !known || (size == 1<<20 && (err != nil || m.Text != "ok")) || (size > 1<<20 && (err == nil || m.Text != "")) {
			t.Errorf("包体大小 %d，正文 %q，错误 %v", size, m.Text, err)
		}
	}
}

// 其余协议只保证下列合成包体的版本边界，不冒充对应版本真服覆盖。
func TestDecodeMessageVersionBoundaries(t *testing.T) {
	for _, proto := range data.Versions {
		v := messageConn(t, proto)
		component := messageNBT("消息")
		if proto < 765 {
			component = messageString(`{"text":"消息"}`)
		}
		cases := map[string][]byte{}
		if proto < 759 {
			body := bytes.Clone(component)
			if proto >= 47 {
				body = append(body, 1)
			}
			if proto >= 735 {
				body = append(body, make([]byte, 16)...)
			}
			cases["chat"] = body
		} else {
			cases["system_chat"] = append(bytes.Clone(component), 0)
			if proto >= 761 {
				cases["player_chat"] = playerMessageBody(proto, "plain", component, 0)
				cases["profileless_chat"] = append(bytes.Clone(component), messageDecoration(proto)...)
			} else if proto == 759 {
				body := append(bytes.Clone(component), 0, 0)
				body = append(body, make([]byte, 16)...)
				body = append(body, messageString(`{"text":"source"}`)...)
				cases["player_chat"] = append(body, make([]byte, 18)...)
			} else {
				body := append(make([]byte, 18), messageString("消息")...)
				body = append(body, make([]byte, 20)...)
				cases["player_chat"] = append(body, messageDecoration(proto)...)
			}
		}
		if proto >= 755 {
			cases["action_bar"] = component
		}
		for name, body := range cases {
			if msg, ok, err := v.DecodeMessage(name, body, false); err != nil || !ok || msg.Text != "消息" {
				t.Fatalf("协议 %d %s 未按版本解码 %v", proto, name, err)
			}
		}
	}
}

func BenchmarkDecodeMessage(b *testing.B) {
	v := messageConn(b, 767)
	body := append([]byte(messageNested), 0)
	for _, include := range []bool{false, true} {
		name := "plain"
		if include {
			name = "component"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, _, err := v.DecodeMessage("system_chat", body, include); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
