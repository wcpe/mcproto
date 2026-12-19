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
