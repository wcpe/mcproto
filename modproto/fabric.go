package modproto

import (
	"bytes"
	"sort"
	"sync"

	"github.com/wcpe/mcproto/internal/wire"
)

// FabricNegotiationState 维护 Fabric configuration 阶段的通道注册状态。
// Fabric 没有 Forge/NeoForge 式握手，客户端通过 minecraft:register 宣告，
// 服务器的 register/unregister 只更新双方通道视图，不产生握手应答。
type FabricNegotiationState struct {
	announcement []byte
	mu           sync.Mutex
	peer         wire.ChannelSet
	observation  HandshakeObservation
}

// NewFabricNegotiation 创建 Fabric 通道协商状态。
func NewFabricNegotiation(profile SimProfile) *FabricNegotiationState {
	// 画像可能被调用方复用或修改，不能共享其切片或其他连接的协商记录。
	return &FabricNegotiationState{announcement: FabricConfigurationSync(profile.Channels), observation: HandshakeObservation{Loader: LoaderFabric, Phase: "configuration", Status: HandshakeSkipped, Reason: "Fabric 画像没有强制模组握手"}}
}

// Observation 返回 Fabric 的真实可观察结论。频道声明不等于模组握手成功。
func (f *FabricNegotiationState) Observation() HandshakeObservation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observation
}

// InitialRegistration 仅编码本地声明，不改变对端状态。
func (f *FabricNegotiationState) InitialRegistration() (string, []byte) {
	return RegisterChannel, bytes.Clone(f.announcement)
}

// BeginConfiguration 在每轮配置开始时清除旧对端状态，保留本地声明并返回首发公告。
func (f *FabricNegotiationState) BeginConfiguration() (string, []byte) {
	f.mu.Lock()
	f.peer = wire.ChannelSet{}
	f.mu.Unlock()
	return f.InitialRegistration()
}

// LocalChannels 返回本地画像声明的排序快照，不包含服务端公告。
func (f *FabricNegotiationState) LocalChannels() []string {
	names := ParseChannelRegistration(f.announcement)
	sort.Strings(names)
	return names
}

// HandleConfigPayload 消费 Fabric configuration 通道公告。
// Fabric register/unregister 只改变本地状态，返回 false 表示无需回包。
func (f *FabricNegotiationState) HandleConfigPayload(channel string, data []byte) (response []byte, respond bool) {
	if channel != RegisterChannel && channel != UnregisterChannel {
		return nil, false
	}
	register := channel == RegisterChannel
	f.mu.Lock()
	defer f.mu.Unlock()
	if delta, _, err := f.peer.Changes(data, register); err == nil {
		f.peer.Apply(delta, register)
	}
	return nil, false
}

// RegisteredChannels 返回所有尚未注销的通道，按名称排序。
func (f *FabricNegotiationState) RegisteredChannels() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peer.Snapshot()
}
