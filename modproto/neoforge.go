package modproto

import "sync"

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

// NeoForgeNegotiationState NeoForge configuration 协商状态（1.20.2+）。
type NeoForgeNegotiationState struct {
	negotiator  *NeoForgeNegotiator
	mu          sync.Mutex
	observation HandshakeObservation
}

// NewNeoForgeNegotiation 建协商状态。
func NewNeoForgeNegotiation(profile SimProfile) *NeoForgeNegotiationState {
	return &NeoForgeNegotiationState{negotiator: NewNeoForgeNegotiator(profile), observation: notAttempted(LoaderNeoForge, "configuration")}
}

// Observation 返回 NeoForge configuration 协商的当前结果。
func (n *NeoForgeNegotiationState) Observation() HandshakeObservation {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.observation
}

// MarkFailed 记录真实协商失败。
func (n *NeoForgeNegotiationState) MarkFailed(reason string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.observation.Status = HandshakeFailed
	n.observation.Reason = reason
}

// HandleConfigPayload configuration 阶段 custom_payload 处理。
// 兼容调用方仅取第一条应答数据。此接口不返回通道名；发送时须使用 HandleConfigPayloads
// 提供的目标通道，不能把异名应答直接返回给 session.ConfigHooks.OnPayload。
func (n *NeoForgeNegotiationState) HandleConfigPayload(channel string, data []byte) (response []byte, respond bool) {
	responses := n.HandleConfigPayloads(channel, data)
	if len(responses) == 0 {
		return nil, false
	}
	return responses[0].Data, true
}

// HandleConfigPayloads 返回 NeoForge 协商器生成的全部异名通道应答。
func (n *NeoForgeNegotiationState) HandleConfigPayloads(channel string, data []byte) []NeoForgeResponse {
	if n == nil || n.negotiator == nil {
		return nil
	}
	n.mu.Lock()
	if !n.observation.isTerminal() {
		n.observation.Status = HandshakeInProgress
	}
	n.mu.Unlock()
	responses := n.negotiator.HandlePayload(channel, data)
	if channel == NeoForgeNetwork || channel == "neoforge:frozen_registry_sync_completed" {
		n.mu.Lock()
		if n.observation.Status != HandshakeFailed {
			n.observation.Status = HandshakeCompleted
			n.observation.Reason = ""
		}
		n.mu.Unlock()
	}
	return responses
}
