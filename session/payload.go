package session

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

const (
	// MaxLoginPayloadBytes 是登录插件询问和成功应答各自的数据上限，不计关联编号等字段。
	MaxLoginPayloadBytes = 1 << 20
	// MaxClientboundPayloadBytes 是配置和游戏阶段服务端下行插件数据的上限。
	MaxClientboundPayloadBytes = 1 << 20
	// MaxServerboundPayloadBytes 是配置和游戏阶段客户端上行插件数据的上限。
	MaxServerboundPayloadBytes = 32767
)

var (
	// ErrPayloadPhase 表示连接阶段不允许当前操作，或发送函数所属的阶段已结束。
	ErrPayloadPhase = errors.New("插件消息阶段无效")
	// ErrPayloadProtocol 表示注册表、协议号或当前连接不匹配。
	ErrPayloadProtocol = errors.New("插件消息协议或注册表不匹配")
	// ErrPayloadChannel 表示通道名不符合命名空间和路径约束。
	ErrPayloadChannel = errors.New("插件消息通道无效")
	// ErrPayloadTooLarge 表示插件消息数据超过当前阶段和方向的上限。
	ErrPayloadTooLarge = errors.New("插件消息数据超限")
	// ErrPayloadMalformed 表示消息字段残缺或阶段切换包带有多余内容。
	ErrPayloadMalformed = errors.New("插件消息或阶段切换包格式无效")
)

// PayloadError 给出协议号与发生错误的操作阶段。可用 errors.Is 判断具体原因。
type PayloadError struct {
	Protocol int32
	Phase    State
	cause    error
}

func (e *PayloadError) Error() string {
	// 配置回调可能返回包含凭据或业务数据的错误，诊断只显示已知分类。
	reason := "插件协商回调失败"
	for _, err := range []error{ErrPayloadPhase, ErrPayloadProtocol, ErrPayloadChannel, ErrPayloadTooLarge, ErrPayloadMalformed, ErrChannelLimit, ErrConnClosed, ErrQueueFull} {
		if errors.Is(e.cause, err) {
			reason = err.Error()
			break
		}
	}
	return fmt.Sprintf("协议 %d %s: %s", e.Protocol, e.Phase, reason)
}

// Unwrap 保留连接、队列及调用方回调错误的匹配能力。
func (e *PayloadError) Unwrap() error { return e.cause }

// 同一条连接只有一个状态机。语义发送的准入、入队和阶段确认共用锁，
// 因而旧阶段消息不会排在新阶段确认包之后。钩子和网络读写不在锁内执行。
type connectionPhase struct {
	mu             sync.Mutex
	binding        atomic.Pointer[phaseBinding]
	epoch          uint64
	traversing     bool
	pending        atomic.Pointer[WorldChange]
	joinStatusSent bool // 阶段锁保护，仅对当前进入世界信号有效。
	declared, peer wire.ChannelSet
}

// 只有阶段切换才发布新快照。协议号和状态一起读取，正常收包不竞争写锁。
type phaseBinding struct {
	protocol int32
	state    StateMachine
}

func (p *connectionPhase) snapshot() phaseBinding {
	if current := p.binding.Load(); current != nil {
		return *current
	}
	return phaseBinding{}
}

// State 返回当前阶段的瞬时快照。实际发送仍会在入队时核对阶段。
func (c *Conn) State() State {
	current := c.phase.snapshot()
	return current.state.Current()
}

func (p phaseBinding) check(protocol int32, stage State) error {
	switch {
	case p.state.Current() == StateClosed:
		return &PayloadError{protocol, stage, ErrConnClosed}
	case stage != StateHandshake && p.protocol != 0 && protocol != p.protocol:
		return &PayloadError{protocol, stage, ErrPayloadProtocol}
	case p.state.Current() != stage:
		return &PayloadError{protocol, stage, ErrPayloadPhase}
	}
	return nil
}

func (c *Conn) changePhase(protocol int32, from, to State, ack []byte) error {
	if c == nil {
		return &PayloadError{protocol, from, ErrConnClosed}
	}
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.snapshot()
	if err := next.check(protocol, from); err != nil {
		return err
	}
	if err := next.state.Transition(to); err != nil {
		return &PayloadError{protocol, from, ErrPayloadPhase}
	}
	if ack != nil {
		if err := c.Send(ack); err != nil {
			return &PayloadError{protocol, from, err}
		}
	}
	if from == StateHandshake {
		next.protocol = protocol
	}
	p.clearPhaseData()
	p.epoch++
	p.traversing = false
	p.binding.Store(&next)
	return nil
}

func (v *VersionedConn) acknowledgeConfiguration(encoded []byte) error {
	if !profile.For(v.Protocol).Configuration || !payloadRegistry(v.Reg, v.Protocol) {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	id, ok := v.Reg.PacketID("play", "toServer", "configuration_acknowledged")
	if !ok {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	if encoded == nil {
		encoded = wire.AppendVarInt(nil, id)
	} else if got, n, err := wire.ReadVarInt(encoded); err != nil || got != id || n != len(encoded) {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	return v.Conn.changePhase(v.Protocol, StateReconfiguring, StateConfiguration, encoded)
}

// 配置读循环失败时连接可能由上层稍后关闭。退出时仍要立即撤销本轮发送权限。
func (c *Conn) beginConfiguration(protocol int32) (uint64, error) {
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.snapshot().check(protocol, StateConfiguration); err != nil {
		return 0, err
	}
	if p.traversing {
		return 0, &PayloadError{protocol, StateConfiguration, ErrPayloadPhase}
	}
	p.traversing = true
	p.epoch++
	return p.epoch, nil
}

func (c *Conn) endConfiguration(epoch uint64) {
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	if epoch == p.epoch {
		p.traversing = false
		p.epoch++
		p.clearPhaseData()
	}
}

func payloadRegistry(reg *schema.Registry, protocol int32) bool {
	return reg != nil && (reg.Protocol() == 0 || reg.Protocol() == protocol)
}

func readPluginPayload(r *wire.Reader, protocol int32, stage State) (string, []byte, error) {
	ch := r.String(wire.MaxChannelBytes)
	if r.Err() != nil {
		return "", nil, &PayloadError{protocol, stage, ErrPayloadMalformed}
	}
	if !validPayloadChannel(protocol, ch) {
		return "", nil, &PayloadError{protocol, stage, ErrPayloadChannel}
	}
	if stage == StatePlay && profile.For(protocol).ShortPayload {
		if size := int(r.Int16()); r.Err() != nil || size != r.Remaining() {
			return "", nil, &PayloadError{protocol, stage, ErrPayloadMalformed}
		}
	}
	limit := MaxClientboundPayloadBytes
	if stage == StateLogin {
		limit = MaxLoginPayloadBytes
	}
	if r.Remaining() > limit {
		return "", nil, &PayloadError{protocol, stage, ErrPayloadTooLarge}
	}
	return ch, r.Rest(), nil
}

func (c *Conn) sendPayload(reg *schema.Registry, protocol int32, stage State, epoch uint64, ch string, data []byte) error {
	if c == nil {
		return &PayloadError{protocol, stage, ErrConnClosed}
	}
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.snapshot().check(protocol, stage); err != nil {
		return err
	}
	if epoch != 0 && epoch != p.epoch {
		return &PayloadError{protocol, stage, ErrPayloadPhase}
	}
	if !payloadRegistry(reg, protocol) {
		return &PayloadError{protocol, stage, ErrPayloadProtocol}
	}
	id, ok := reg.PacketID(stage.String(), "toServer", "custom_payload")
	if !ok {
		return &PayloadError{protocol, stage, ErrPayloadProtocol}
	}
	if !validPayloadChannel(protocol, ch) {
		return &PayloadError{protocol, stage, ErrPayloadChannel}
	}
	if len(data) > MaxServerboundPayloadBytes {
		return &PayloadError{protocol, stage, ErrPayloadTooLarge}
	}
	var delta []string
	register, announcement := registration(protocol, ch)
	if announcement {
		var invalid bool
		var err error
		delta, invalid, err = channelDelta(&p.declared, protocol, data, register)
		if invalid {
			return &PayloadError{protocol, stage, ErrPayloadChannel}
		}
		if err != nil {
			return &PayloadError{protocol, stage, err}
		}
	}
	w := wire.NewWriterCap(len(ch) + len(data) + 10)
	w.VarInt(id)
	w.String(ch)
	if stage == StatePlay && profile.For(protocol).ShortPayload {
		w.Int16(int16(len(data)))
	}
	w.Write(data)
	if err := c.Send(w.Bytes()); err != nil {
		return &PayloadError{protocol, stage, err}
	}
	if len(delta) != 0 {
		p.declared.Apply(delta, register)
	}
	return nil
}

// SendCustomPayload 向当前游戏阶段主动发送插件消息。需延迟应答时使用 PlayPayloadSender。
func (v *VersionedConn) SendCustomPayload(channel string, data []byte) error {
	return v.Conn.sendPayload(v.Reg, v.Protocol, StatePlay, 0, channel, data)
}

// PlayPayloadSender 返回仅在本轮 play 内有效的发送函数。
// 收到重配置请求后即使同一连接已再次进入 play，原函数也不能写入。
func (v *VersionedConn) PlayPayloadSender() (func(string, []byte) error, error) {
	c, reg, protocol := v.Conn, v.Reg, v.Protocol
	if c == nil {
		return nil, &PayloadError{protocol, StatePlay, ErrConnClosed}
	}
	c.phase.mu.Lock()
	defer c.phase.mu.Unlock()
	if err := c.phase.snapshot().check(protocol, StatePlay); err != nil {
		return nil, err
	}
	if !payloadRegistry(reg, protocol) {
		return nil, &PayloadError{protocol, StatePlay, ErrPayloadProtocol}
	}
	epoch := c.phase.epoch
	return func(ch string, data []byte) error { return c.sendPayload(reg, protocol, StatePlay, epoch, ch, data) }, nil
}

func (v *VersionedConn) receivePayload(r *wire.Reader) (bool, error) {
	if v.Conn == nil {
		return false, &PayloadError{v.Protocol, StatePlay, ErrConnClosed}
	}
	ch, data, err := v.incomingPayload(v.Protocol, StatePlay, r)
	if err != nil {
		return false, err
	}
	if ch == "" {
		return true, nil
	}
	if v.OnCustomPayload == nil {
		return false, nil
	}
	return v.OnCustomPayload(ch, data), nil
}
