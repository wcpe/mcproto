package modproto

// session 集成胶水：把画像转成登录插件应答闭包与进 play 首批包序列。

// LoginHandler 构造 session.LoginRequest.LoginPluginHandler 闭包。
// Forge 画像：fml:loginwrapper 请求走握手状态机应答；其余通道一律不理解。
// Fabric/NeoForge configuration 协商由各自 NegotiationState 处理。
func LoginHandler(profile SimProfile) func(messageID int32, channel string, data []byte) ([]byte, bool) {
	var forge *ForgeHandshakeState
	if profile.Loader == LoaderForge {
		forge = NewForgeHandshake(profile)
	}
	return func(messageID int32, channel string, data []byte) ([]byte, bool) {
		if forge != nil && channel == ForgeLoginWrapper {
			w, err := ParseForgeWrapper(data)
			if err != nil {
				return nil, false
			}
			body, ok := forge.HandleLoginWrapper(w)
			if !ok {
				return nil, false
			}
			return EncodeForgeWrapper(w.Channel, body), true
		}
		return nil, false
	}
}

// PlayAnnounce 进 play 后应立即发出的宣告序列（custom_payload 包对）。
// 顺序：minecraft:register 通道注册 → minecraft:brand 品牌上报。
// 返回 (channel, data) 对列表，调用方逐条走 custom_payload 发出。
func PlayAnnounce(profile SimProfile) [][2]string {
	channels := ChannelsForLoader(profile)
	out := [][2]string{}
	if len(channels) > 0 {
		out = append(out, [2]string{RegisterChannel, string(ChannelRegistration(channels))})
	}
	out = append(out, [2]string{ClientBrandChannel, string(EncodeBrand(profile.Brand()))})
	return out
}
