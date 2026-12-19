package modproto

// NeoForge（1.20.2+）与 Fabric 的画像通道集。
// NeoForge 登录协商迁移到 configuration/login payload 机制，
// 通道前缀 neoforge:；Fabric 无强制握手——服务器只按宣告通道判断装载。

const (
	// NeoForgeHandshake NeoForge 握手通道族前缀。
	NeoForgeHandshake = "neoforge:handshake"
	// NeoForgeNetwork NeoForge 网络版本通道。
	NeoForgeNetwork = "neoforge:network"
)

// NeoForgeChannels 画像应宣告通道集。
func NeoForgeChannels(profile SimProfile) []string {
	out := []string{NeoForgeNetwork, NeoForgeHandshake}
	out = append(out, profile.Channels...)
	return out
}

// FabricChannels 画像应宣告通道集。
// Fabric 加载器本身无握手：原版客户端进服即完成，
// 宣告通道只是让服务器侧 Fabric mod 认为对端有能力。
func FabricChannels(profile SimProfile) []string {
	out := append([]string{}, profile.Channels...)
	return out
}

// ChannelsForLoader 按加载器族取应宣告通道集。
func ChannelsForLoader(profile SimProfile) []string {
	switch profile.Loader {
	case LoaderForge:
		return ForgeChannels(profile)
	case LoaderNeoForge:
		return NeoForgeChannels(profile)
	case LoaderFabric:
		return FabricChannels(profile)
	}
	return profile.Channels
}

// FabricConfigurationSync Fabric configuration 阶段通道注册同步应答。
// Fabric 的协商哲学极简：无版本协商无握手状态机——通道在 configuration
// 阶段经 minecraft:register 直发即完成宣告。本函数编码该宣告负载。
// 格式：NUL 分隔通道名列表（与 play 态 register 同构）。
func FabricConfigurationSync(channels []string) []byte {
	return ChannelRegistration(channels)
}

// NeoForgeNegotiationState NeoForge configuration 协商状态（1.20.2+ 现代形态）。
// 现状诚实声明：NeoForge 在 configuration 阶段用 neoforge: 前缀通道做
// 网络协商（payload 类型化：ModVersions/ChannelVersions/RegistryList 等），
// 格式以官方 NeoForge 源码 NetworkRegistration 为权威。
// 当前实现为结构占位：能正确消费与沉默（vanilla 兼容姿态），
// 完整应答需对照官方 payload 编解码逐类型实现——登记为后续工作。
type NeoForgeNegotiationState struct {
	profile SimProfile
}

// NewNeoForgeNegotiation 建协商状态。
func NewNeoForgeNegotiation(profile SimProfile) *NeoForgeNegotiationState {
	return &NeoForgeNegotiationState{profile: profile}
}

// HandleConfigPayload configuration 阶段 custom_payload 处理。
// 返回应答负载与是否应答。当前语义：消费观察、沉默不应答——
// 沉默在 NeoForge 语义下等于 vanilla 客户端，服务器按兼容路径继续，
// 是未实现完整协商前最诚实的兼容姿态。
func (n *NeoForgeNegotiationState) HandleConfigPayload(channel string, data []byte) (response []byte, respond bool) {
	return nil, false
}
