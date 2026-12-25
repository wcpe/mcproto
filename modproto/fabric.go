package modproto

import "sort"

// FabricNegotiationState 维护 Fabric configuration 阶段的通道注册状态。
// Fabric 没有 Forge/NeoForge 式握手，客户端通过 minecraft:register 宣告，
// 服务器的 register/unregister 只更新双方通道视图，不产生握手应答。
type FabricNegotiationState struct {
	profile    SimProfile
	registered map[string]struct{}
}

// NewFabricNegotiation 创建 Fabric 通道协商状态。
func NewFabricNegotiation(profile SimProfile) *FabricNegotiationState {
	return &FabricNegotiationState{profile: profile, registered: map[string]struct{}{}}
}

// InitialRegistration 返回 Fabric 客户端首发的通道注册公告。
func (f *FabricNegotiationState) InitialRegistration() (string, []byte) {
	seen := make(map[string]struct{}, len(f.profile.Channels))
	channels := make([]string, 0, len(f.profile.Channels))
	for _, channel := range f.profile.Channels {
		if _, ok := seen[channel]; ok || channel == "" {
			continue
		}
		seen[channel] = struct{}{}
		channels = append(channels, channel)
	}
	return RegisterChannel, FabricConfigurationSync(channels)
}

// HandleConfigPayload 消费 Fabric configuration 通道公告。
// Fabric register/unregister 只改变本地状态，返回 false 表示无需回包。
func (f *FabricNegotiationState) HandleConfigPayload(channel string, data []byte) (response []byte, respond bool) {
	switch channel {
	case RegisterChannel:
		// register 可以分批发送；只有 unregister 才撤销已注册的通道。
		if f.registered == nil {
			f.registered = make(map[string]struct{})
		}
		for _, item := range ParseChannelRegistration(data) {
			f.registered[item] = struct{}{}
		}
	case "minecraft:unregister":
		for _, item := range ParseChannelRegistration(data) {
			delete(f.registered, item)
		}
	}
	return nil, false
}

// RegisteredChannels 返回所有尚未注销的通道，按名称排序。
func (f *FabricNegotiationState) RegisteredChannels() []string {
	channels := make([]string, 0, len(f.registered))
	for channel := range f.registered {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	return channels
}
