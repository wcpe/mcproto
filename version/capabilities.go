package version

import (
	"slices"

	"github.com/wcpe/mcproto/profile"
)

// Support 区分协议缺失、可降级、服务端未提供和未实际验证。
type Support string

const (
	SupportedFeature  Support = "supported"
	Degraded          Support = "degraded"
	Unsupported       Support = "unsupported"
	ServerUnavailable Support = "server_unavailable"
	Unverified        Support = "unverified"
)

// Capabilities 是稳定协议的离线能力快照。调用方可在收到服务端信息后收窄 Features。
// 受权限、实体可见性、加载器协商或登录凭据影响的操作仍取决于当前连接。
type Capabilities struct {
	Protocol        int32
	GameVersion     string
	GameAliases     []string
	ServerJavaMajor int
	Layout          profile.Features
	Features        map[string]Support
}

// Describe 只接纳发布清单中的协议，不把未知的数字当作最近版本。
func Describe(protocol int32) (Capabilities, bool) {
	if !Supported(protocol) {
		return Capabilities{}, false
	}
	f := profile.For(protocol)
	flags := map[string]Support{
		"login": SupportedFeature, "movement": SupportedFeature, "entity": SupportedFeature,
		"chunk": SupportedFeature, "world": SupportedFeature, "container": SupportedFeature,
		"chat": SupportedFeature, "plugin_message": SupportedFeature, "mod_negotiation": Unverified,
		"online_login": Unverified, "secure_chat": Unsupported,
		"offhand": SupportedFeature, "interact_at": SupportedFeature, "swing_offhand": SupportedFeature,
		"configuration": SupportedFeature, "known_packs": SupportedFeature, "recipe_book": SupportedFeature,
		"item_components": SupportedFeature,
	}
	if !f.Configuration {
		flags["configuration"] = Unsupported
	}
	if !f.KnownPacks {
		flags["known_packs"] = Unsupported
	}
	if !f.Offhand {
		flags["offhand"] = Unsupported
	}
	if !f.Offhand || f.Punch {
		flags["swing_offhand"] = Unsupported
	}
	if f.Stance {
		flags["interact_at"] = Unsupported
	}
	if f.Slots != profile.Components {
		flags["item_components"] = Unsupported
	}
	if f.LoginOptions {
		flags["online_login"] = Unsupported
	}
	if !profile.CraftRequest(protocol) {
		flags["recipe_book"] = Unsupported
	} else if protocol < 751 {
		flags["recipe_book"] = Degraded
	}
	if f.SecureProfile {
		flags["chat"] = Degraded
	} // 仅离线、允许无签名的聊天。
	if !profile.NamespacedChannels(protocol) {
		flags["plugin_message"] = Degraded
	} // 旧通道名和大小约束。
	info := releaseIndex[protocol]
	return Capabilities{Protocol: protocol, GameVersion: info.GameVersion, GameAliases: slices.Clone(info.Aliases), ServerJavaMajor: info.JavaMajor, Layout: f, Features: flags}, true
}

// WithServer 结合实际协商结果，不把服务端声明当成补齐协议能力的证据。
func (c Capabilities) WithServer(feature string, provided bool) Support {
	state, ok := c.Features[feature]
	if !ok || state == Unsupported {
		return Unsupported
	}
	if !provided {
		return ServerUnavailable
	}
	return state
}
