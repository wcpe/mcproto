package session

import (
	"fmt"
	"math"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

const mcSinScale = 10430.378350470453

// 1.7 服务端下发眼睛高度，上行先写脚底 Y 再写眼睛高度。使用原版 float 转 double。
const legacyEyeHeight = float64(float32(1.62))

var mcSinTable = func() [65536]float32 {
	var table [65536]float32
	for i := range table {
		table[i] = float32(math.Sin(float64(i) / mcSinScale))
	}
	return table
}()

func mcSin(x float32) float32 {
	idx := int64(float64(x)*mcSinScale) & 0xffff
	return mcSinTable[idx]
}

func mcCos(x float32) float32 {
	idx := int64(float64(x)*mcSinScale+16384.0) & 0xffff
	return mcSinTable[idx]
}

func mcToRadians(deg float32) float32 {
	return float32((float64(deg) / 180.0) * math.Pi)
}

func clampF32(v, min, max float32) float32 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// PlayerPose 是玩家的位置、视角与每 tick 速度。角度单位为度。
type PlayerPose struct {
	X, Y, Z    float64
	Yaw, Pitch float32
	DX, DY, DZ float64
}

// PositionCorrection 保存服务器的传送序号与相对位。768 起速度也有相对位。
type PositionCorrection struct {
	PlayerPose
	ID    int32
	Flags uint32
}

// RotationCorrection 是仅含视角的 player_rotation 校正，没有传送编号。
// 768..772 下发绝对角度，773 起两个角度可以分别采用相对值。
type RotationCorrection struct {
	Yaw, Pitch                 float32
	RelativeYaw, RelativePitch bool
}

// Resolve 只更新视角，保留当前坐标与速度。与 768 起的位置校正一样，俯仰限制在正负 90 度。
func (c RotationCorrection) Resolve(previous PlayerPose) PlayerPose {
	previous.Yaw, previous.Pitch = c.angles(previous, true)
	return previous
}

func (c RotationCorrection) angles(previous PlayerPose, clampPitch bool) (float32, float32) {
	if c.RelativeYaw {
		c.Yaw += previous.Yaw
	}
	if c.RelativePitch {
		c.Pitch += previous.Pitch
	}
	if clampPitch {
		c.Pitch = clampF32(c.Pitch, -90, 90)
	}
	return c.Yaw, c.Pitch
}

// 单独的视角包不与世界切换配对，也不能走位置确认路径。
func (v *VersionedConn) handleRotation(r *wire.Reader) error {
	c := RotationCorrection{Yaw: r.Float32()}
	if profile.RelativeRotation(v.Protocol) {
		c.RelativeYaw = r.Bool()
	}
	c.Pitch = r.Float32()
	if profile.RelativeRotation(v.Protocol) {
		c.RelativePitch = r.Bool()
	}
	if r.Err() != nil || r.Remaining() != 0 || !validAngles(c.Yaw, c.Pitch) {
		return fmt.Errorf("视角校正字段无效或长度不符")
	}
	return v.OnRotation(c)
}

func correctionFromFields(m map[string]any) PositionCorrection {
	flags, _ := numericMask(m["flags"])
	// 763..765 把同一个八位掩码描述为 i8，不能把最高位扩展到高 24 位。
	if b, ok := m["flags"].(int8); ok {
		flags = uint64(uint8(b))
	}
	return PositionCorrection{
		ID: int32(teleportIDOf(m)), Flags: uint32(flags),
		PlayerPose: PlayerPose{
			X: toF64(m["x"]), Y: toF64(m["y"]), Z: toF64(m["z"]),
			Yaw: float32(toF64(m["yaw"])), Pitch: float32(toF64(m["pitch"])),
			DX: toF64(m["dx"]), DY: toF64(m["dy"]), DZ: toF64(m["dz"]),
		},
	}
}

// Resolve 将相对位应用于收到校正时的玩家状态。旧版相对坐标隐含保留同轴速度。
func (c PositionCorrection) Resolve(previous PlayerPose, protocol int32) PlayerPose {
	p := c.PlayerPose
	if c.Flags&1 != 0 {
		p.X += previous.X
	}
	if c.Flags&2 != 0 {
		p.Y += previous.Y
	}
	if c.Flags&4 != 0 {
		p.Z += previous.Z
	}
	rotation := RotationCorrection{Yaw: p.Yaw, Pitch: p.Pitch, RelativeYaw: c.Flags&8 != 0, RelativePitch: c.Flags&16 != 0}
	features := profile.For(protocol)
	p.Yaw, p.Pitch = rotation.angles(previous, features.MovementFlags)
	rel := c.Flags >> 5
	if !features.MovementFlags {
		rel = c.Flags & 7
	} else if c.Flags&256 != 0 {
		// 速度先按原视角与新视角之差做 X 轴、Y 轴旋转，再取指定的相对分量。
		pitchRad := mcToRadians(previous.Pitch - p.Pitch)
		pitchCos, pitchSin := float64(mcCos(pitchRad)), float64(mcSin(pitchRad))
		vx, vy, vz := previous.DX, previous.DY, previous.DZ
		vy, vz = vy*pitchCos+vz*pitchSin, vz*pitchCos-vy*pitchSin
		yawRad := mcToRadians(previous.Yaw - p.Yaw)
		yawCos, yawSin := float64(mcCos(yawRad)), float64(mcSin(yawRad))
		vx, vz = vx*yawCos+vz*yawSin, vz*yawCos-vx*yawSin
		previous.DX, previous.DY, previous.DZ = vx, vy, vz
	}
	if rel&1 != 0 {
		p.DX += previous.DX
	}
	if rel&2 != 0 {
		p.DY += previous.DY
	}
	if rel&4 != 0 {
		p.DZ += previous.DZ
	}
	return p
}

func finite(v float64) bool {
	return v >= -math.MaxFloat64 && v <= math.MaxFloat64
}

func validAngles(yaw, pitch float32) bool {
	return finite(float64(yaw)) && finite(float64(pitch))
}

func (p PlayerPose) validPosition() bool {
	return finite(p.X) && finite(p.Y) && finite(p.Z)
}

// ConfirmPosition 按协议确认绝对姿态。1.7/1.8 只回报移动，26.3 起首次进服会在带坐标的确认前同步移动状态。
func (v *VersionedConn) ConfirmPosition(id int32, p PlayerPose) error {
	f := profile.For(v.Protocol)
	if !f.TeleportID {
		return v.SendMovement(p, true, true, false, false)
	}
	if f.TeleportPose {
		if !p.validPosition() || !validAngles(p.Yaw, p.Pitch) {
			return fmt.Errorf("传送确认的坐标或视角必须为有限值")
		}
		return v.confirmPose(id, p)
	}
	return v.sendMovement(p, true, true, false, false, &id)
}

func (v *VersionedConn) sendTeleportConfirm(id int32, movement []byte) error {
	if !payloadRegistry(v.Reg, v.Protocol) {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	packet, ok := v.Reg.PacketID("play", "toServer", "teleport_confirm")
	if !ok {
		return fmt.Errorf("协议 %d 缺少传送确认包", v.Protocol)
	}
	w := wire.NewWriterCap(10)
	w.VarInt(packet)
	w.VarInt(id)
	return v.sendPairAt(v.Protocol, StatePlay, w.Bytes(), movement)
}

// 26.3 起确认包需要解析相对坐标后的绝对姿态，仅发序号或零值会被服务端拒绝。
func (v *VersionedConn) confirmPose(id int32, p PlayerPose) error {
	if !profile.For(v.Protocol).TeleportPose {
		return v.ConfirmTeleport(id)
	}
	return v.SendPlay("teleport_confirm", map[string]any{
		"teleportId": id, "x": p.X, "y": p.Y, "z": p.Z, "yRot": p.Yaw, "xRot": p.Pitch,
	})
}

// SendMovement 按实际变化选择移动、转头或仅落地包。768 起第二位记录水平碰撞。
func (v *VersionedConn) SendMovement(p PlayerPose, position, look, ground, collision bool) error {
	return v.sendMovement(p, position, look, ground, collision, nil)
}

// 零也是有效的传送编号，仅用 nil 区分普通移动。先完成姿态检查再排入确认。
func (v *VersionedConn) sendMovement(p PlayerPose, position, look, ground, collision bool, teleportID *int32) error {
	features := profile.For(v.Protocol)
	if !payloadRegistry(v.Reg, v.Protocol) {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	if position && !p.validPosition() || look && !validAngles(p.Yaw, p.Pitch) {
		return fmt.Errorf("上报的坐标或视角必须为有限值")
	}
	name := "flying"
	switch {
	case position && look:
		name = "position_look"
	case position:
		name = "position"
	case look:
		name = "look"
	}
	id, ok := v.Reg.PacketID("play", "toServer", name)
	if !ok {
		return fmt.Errorf("协议 %d 无移动包 %s", v.Protocol, name)
	}
	w := wire.NewWriterCap(42)
	w.VarInt(id)
	if position {
		w.Float64(p.X)
		w.Float64(p.Y)
		if features.Stance {
			w.Float64(p.Y + legacyEyeHeight)
		}
		w.Float64(p.Z)
	}
	if look {
		w.Float32(p.Yaw)
		w.Float32(p.Pitch)
	}
	var flags byte
	if ground {
		flags |= 1
	}
	if collision && features.MovementFlags {
		flags |= 2
	}
	w.Byte(flags)
	if teleportID != nil {
		return v.sendTeleportConfirm(*teleportID, w.Bytes())
	}
	return v.enqueuePlay(name, w.Bytes())
}

// 首拍前原版服务端可能还未记录出生点，却已将带坐标的传送确认计入位移。
// 仅报告状态的 flying 不含坐标，服务端会先用自己的权威位置初始化移动基准。
// 快照、检查及入队共用阶段锁，显式发送过状态的调用方不会再收到第二个前置包。
func (v *VersionedConn) enqueuePlay(name string, data []byte) error {
	if (name != "teleport_confirm" && name != "flying") || !profile.For(v.Protocol).TeleportPose || v.Conn == nil || v.PendingWorldChange() != WorldChangeLogin {
		return v.sendAt(v.Protocol, StatePlay, data)
	}
	if !payloadRegistry(v.Reg, v.Protocol) {
		return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	phase := &v.phase
	phase.mu.Lock()
	defer phase.mu.Unlock()
	if err := phase.snapshot().check(v.Protocol, StatePlay); err != nil {
		return err
	}
	if v.PendingWorldChange() != WorldChangeLogin || phase.joinStatusSent {
		return v.enqueue(data, nil)
	}
	var next []byte
	if name == "teleport_confirm" {
		status, ok := v.Reg.PacketID("play", "toServer", "flying")
		if !ok {
			return fmt.Errorf("协议 %d 缺少移动状态包", v.Protocol)
		}
		// 自动补发的状态与原确认共用一个队列位置，两帧单独编码及压缩。
		next = data
		data = append(wire.AppendVarInt(nil, status), 0)
	}
	if err := v.enqueue(data, next); err != nil {
		return err
	}
	phase.joinStatusSent = true
	return nil
}

// SendClientInformation 发送原版语言、主手、皮肤和可视距离设置。764 起改在配置阶段发送。
func (v *VersionedConn) SendClientInformation(view int) error {
	if view == 0 {
		view = 10
	}
	if view < 2 || view > 32 {
		return fmt.Errorf("可视距离 %d 不在 2..32 内", view)
	}
	phase := "play"
	features := profile.For(v.Protocol)
	if features.Configuration {
		phase = "configuration"
	}
	id, ok := v.Reg.PacketID(phase, "toServer", "settings")
	if !ok {
		return fmt.Errorf("协议 %d 缺少客户端设置", v.Protocol)
	}
	w := wire.NewWriterCap(20)
	w.VarInt(id)
	w.String("en_us")
	w.Byte(byte(view))
	w.VarInt(0)
	w.Bool(true)
	if features.Stance {
		w.Byte(0)    // 难度
		w.Bool(true) // 显示披风
	} else {
		w.Byte(127)
	}
	if features.TeleportID {
		w.VarInt(1)
	}
	if v.Protocol >= 755 {
		// 1.17 使用 disableTextFiltering，1.18 起语义相反。
		w.Bool(v.Protocol < 757)
	}
	if v.Protocol >= 757 {
		w.Bool(true)
	}
	if profile.ParticlePreference(v.Protocol) {
		w.VarInt(0)
	}
	if features.Configuration {
		return v.sendAt(v.Protocol, StateConfiguration, w.Bytes())
	}
	return v.sendAt(v.Protocol, StatePlay, w.Bytes())
}
