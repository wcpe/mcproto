package session

import (
	"fmt"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// WorldChange 标记本轮游戏阶段最近一次尚未配对位置校正的世界切换包。
// 只记录对端实际发送的信号，不推断死亡、跨服或应用层出生次数。
type WorldChange uint8

const (
	// WorldChangeNone 表示没有待配对的世界切换包，位置校正本身不证明切服。
	WorldChangeNone WorldChange = iota
	// WorldChangeLogin 表示收到游戏阶段的 login（Join Game），与登录成功包不同。
	WorldChangeLogin
	// WorldChangeRespawn 表示收到 respawn，可能来自重生、换维度或代理切服。
	WorldChangeRespawn
)

// PendingWorldChange 返回当前连接尚未配对的世界切换信号。可在同步的 OnCorrection
// 或 OnTeleport 中读取。校正处理成功、切换协议阶段或关闭连接时清除。
func (c *Conn) PendingWorldChange() WorldChange {
	if change := c.phase.pending.Load(); change != nil {
		return *change
	}
	return WorldChangeNone
}

// 调用方持有阶段锁。切换阶段和关闭连接时一起清除频道及位置上下文。
func (p *connectionPhase) clearPhaseData() {
	p.pending.Store(nil)
	p.joinStatusSent = false
	p.declared = wire.ChannelSet{}
	p.peer = wire.ChannelSet{}
}

// 仅由会话登录入口绑定的连接执行阶段约束。保留裸连接上的离线编解码和旧版帧处理能力。
// 写入检查与入队由同一把锁保护，旧阶段的包不能越过阶段切换确认。
func (c *Conn) sendAt(protocol int32, stage State, data []byte) error {
	return c.sendPairAt(protocol, stage, data, nil)
}

func (c *Conn) sendPairAt(protocol int32, stage State, data, followUp []byte) error {
	if c == nil {
		return ErrConnClosed
	}
	p := &c.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.snapshot()
	if current.state.Current() != StateHandshake {
		if err := current.check(protocol, stage); err != nil {
			return err
		}
	}
	return c.enqueue(data, followUp)
}

// 错误阶段的包号可能和游戏包重叠，必须在查表、回调及自动应答之前拒绝。
func (c *Conn) checkPlay(protocol int32) error {
	current := c.phase.binding.Load()
	if current == nil || current.protocol == protocol && current.state.Current() == StatePlay {
		return nil
	}
	return current.check(protocol, StatePlay)
}

func (v *VersionedConn) observeWorldChange(name string, r *wire.Reader) error {
	if v.Conn == nil || v.phase.snapshot().protocol == 0 {
		return nil
	}
	// 仅收到包号或半个包体不能改变下一次传送的归属。这里不能使用宽容解码。
	ty, ok := v.Reg.LookupDir("play", "toClient", "packet_"+name)
	if !ok {
		return fmt.Errorf("协议 %d 缺少世界切换包 %s", v.Protocol, name)
	}
	if _, err := schema.Read(v.Reg, ty, r, nil); err != nil || r.Err() != nil || r.Remaining() != 0 {
		return fmt.Errorf("协议 %d 世界切换包 %s 字段不完整或长度不符", v.Protocol, name)
	}
	p := &v.phase
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.snapshot().check(v.Protocol, StatePlay); err != nil {
		return err
	}
	// 代理可能连续发出多个 respawn，中间没有可确认的位置。保留最近一个即可。
	change := WorldChangeLogin
	if name == "respawn" {
		change = WorldChangeRespawn
	}
	p.joinStatusSent = false
	p.pending.Store(&change)
	return nil
}

func (v *VersionedConn) handlePosition(correction PositionCorrection) error {
	var pending *WorldChange
	if v.Conn != nil {
		pending = v.phase.pending.Load()
	}
	var err error
	if v.OnCorrection != nil {
		err = v.OnCorrection(correction)
	} else {
		if v.OnTeleport != nil {
			v.OnTeleport(correction.X, correction.Y, correction.Z)
		}
		if profile.For(v.Protocol).TeleportPose && correction.Flags&31 != 0 {
			return fmt.Errorf("相对传送需要在 OnCorrection 中基于当前姿态确认")
		}
		if v.Protocol >= 107 {
			err = v.confirmPose(correction.ID, correction.PlayerPose)
		}
	}
	// 回调可以重入读循环。只有成功处理且仍是原来的信号时才能清除，
	// 即使下一轮收到了同类型的 login，也不能被上轮回调覆盖。
	if err == nil && pending != nil {
		v.phase.pending.CompareAndSwap(pending, nil)
	}
	return err
}
