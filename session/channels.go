package session

import (
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

// ErrChannelLimit 表示当前阶段的频道快照已达容量，本批变更未生效。
var ErrChannelLimit = wire.ErrChannelLimit

// PluginChannels 分别记录当前阶段已入队的本地声明和对端公告。快照不包含业务数据。
// Local 不代表服务端已确认，Peer 也不代表加载器握手已经完成。
type PluginChannels struct {
	Phase State
	Local []string
	Peer  []string
}

// PluginChannels 返回同一时刻的排序快照。切换配置或游戏阶段、关闭连接后不再沿用原集合。
func (c *Conn) PluginChannels() PluginChannels {
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	return PluginChannels{Phase: c.State(), Local: p.declared.Snapshot(), Peer: p.peer.Snapshot()}
}

// 旧版频道名和公告均使用同一套非命名空间格式。
func validPayloadChannel(protocol int32, channel string) bool {
	if !profile.NamespacedChannels(protocol) {
		return wire.ValidLegacyChannel(channel)
	}
	return wire.ValidChannel(channel)
}

func registration(protocol int32, channel string) (register, announcement bool) {
	if !profile.NamespacedChannels(protocol) {
		return channel == "REGISTER", channel == "REGISTER" || channel == "UNREGISTER"
	}
	return channel == wire.RegisterChannel, channel == wire.RegisterChannel || channel == wire.UnregisterChannel
}

func channelDelta(set *wire.ChannelSet, protocol int32, data []byte, register bool) ([]string, bool, error) {
	if !profile.NamespacedChannels(protocol) {
		return set.LegacyChanges(data, register)
	}
	return set.Changes(data, register)
}

// 只解析标准的两种公告。未知频道与加载器私有协议必须保留完整的原始数据。
// 空串作为频道名在协议中非法，这里专门表示重复公告，无需再次分派。
func (c *Conn) incomingPayload(protocol int32, stage State, r *wire.Reader) (string, []byte, error) {
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.snapshot().check(protocol, stage); err != nil {
		return "", nil, err
	}
	ch, data, err := readPluginPayload(r, protocol, stage)
	register, announcement := registration(protocol, ch)
	if err != nil || !announcement {
		return ch, data, err
	}
	delta, _, err := channelDelta(&p.peer, protocol, data, register)
	if err != nil {
		return "", nil, &PayloadError{protocol, stage, err}
	}
	if len(delta) == 0 {
		return "", nil, nil
	}
	p.peer.Apply(delta, register)
	if !profile.NamespacedChannels(protocol) {
		return ch, wire.EncodeLegacyChannels(delta), nil
	}
	return ch, wire.EncodeChannels(delta), nil
}
