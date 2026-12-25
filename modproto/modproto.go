package modproto

import (
	"fmt"
	"strings"

	"github.com/wcpe/mcproto/internal/wire"
)

// ClientBrand 通道名（vanilla 品牌上报）。
const ClientBrandChannel = "minecraft:brand"

// RegisterChannel 通道注册公告（vanilla 惯例：\x00 分隔通道名列表）。
const RegisterChannel = "minecraft:register"

// ChannelRegistration 一次 minecraft:register 宣告负载构造。
// vanilla 惯例：多个通道名以 NUL 字节拼接。
func ChannelRegistration(channels []string) []byte {
	// 尾部 NUL 结束符：真机抓包实证服务器格式带尾部分隔——
	// dinnerbone 通道表编码的终止形态，缺它严格解码器读出不完整
	return []byte(strings.Join(channels, "\x00") + "\x00")
}

// ParseChannelRegistration 解析注册公告负载（容错：去尾部空段）。
func ParseChannelRegistration(data []byte) []string {
	parts := strings.Split(string(data), "\x00")
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// EncodeBrand 构造 brand 负载：pstring(varint 长度前缀 utf8)。
func EncodeBrand(brand string) []byte {
	w := wire.NewWriterCap(len(brand) + 5)
	w.String(brand)
	return w.Bytes()
}

// DecodeBrand 解析 brand 负载。
func DecodeBrand(data []byte) string {
	r := wire.NewReader(data)
	return r.String(32767)
}

// ModDefinition 一个模拟安装的 mod。
type ModDefinition struct {
	ID      string // modid 如 "examplemod"
	Version string // 版本串如 "1.0.0"
}

// LoaderKind mod 加载器族。
type LoaderKind string

const (
	LoaderForge    LoaderKind = "forge"
	LoaderNeoForge LoaderKind = "neoforge"
	LoaderFabric   LoaderKind = "fabric"
)

// SimProfile 一份 mod 客户端模拟画像：要装什么加载器、哪些 mod。
type SimProfile struct {
	Loader    LoaderKind
	Mods      []ModDefinition
	Channels  []string // 额外宣告的自定义通道（mod 自定义协议包）
	BrandName string   // brand 上报内容，空则按加载器默认
}

// DefaultBrand 加载器默认 brand 串（与真实 mod 客户端一致）。
func DefaultBrand(loader LoaderKind) string {
	switch loader {
	case LoaderForge:
		return "forge"
	case LoaderNeoForge:
		return "neoforge"
	case LoaderFabric:
		return "fabric"
	}
	return "vanilla"
}

// Brand 画像最终 brand。
func (p SimProfile) Brand() string {
	if p.BrandName != "" {
		return p.BrandName
	}
	return DefaultBrand(p.Loader)
}

// LoginPluginRequest 登录态插件请求（server→client）解包。
type LoginPluginRequest struct {
	MessageID int32
	Channel   string
	Data      []byte
}

// ParseLoginPluginRequest 从 login_plugin_request 包字段构造。
func ParseLoginPluginRequest(messageID int32, channel string, data []byte) LoginPluginRequest {
	return LoginPluginRequest{MessageID: messageID, Channel: channel, Data: data}
}

// LoginPluginResponse 登录态应答（client→server）负载。
// vanilla 语义：先写 messageId 回显，再写 understood 布尔与可选数据——
// 但 minecraft-data schema 中该包为 messageId+successful(option restBuffer)，
// 序列化由 schema 层完成，这里只提供语义装配。
type LoginPluginResponse struct {
	MessageID  int32
	Successful bool
	Data       []byte // understood=false 时忽略
}

// ResponseValues 转 schema 值形态（packet_login_plugin_response 字段名）。
func (r LoginPluginResponse) ResponseValues() map[string]any {
	vals := map[string]any{"messageId": int64(r.MessageID)}
	if r.Successful {
		vals["data"] = r.Data
	} else {
		vals["data"] = nil
	}
	return vals
}

// Validate 检查加载器、通道分隔符与模组标识。
func (p SimProfile) Validate() error {
	switch p.Loader {
	case "", LoaderForge, LoaderNeoForge, LoaderFabric:
	default:
		return fmt.Errorf("不支持的 mod 加载器 %q（可选 forge/fabric/neoforge）", p.Loader)
	}
	for _, ch := range p.Channels {
		if strings.ContainsRune(ch, '\x00') {
			return fmt.Errorf("通道名不能包含注册列表分隔符")
		}
	}
	for _, m := range p.Mods {
		if m.ID == "" {
			return fmt.Errorf("mod id 为空")
		}
		for _, c := range m.ID {
			ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
			if !ok {
				return fmt.Errorf("mod id %q 含非法字符 %q（forge 限制 [a-z0-9_]）", m.ID, string(c))
			}
		}
	}
	return nil
}
