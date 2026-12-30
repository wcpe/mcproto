package session

import (
	"fmt"
	"math"

	"github.com/wcpe/mcproto/internal/wire"
)

const mcSinScale = 10430.378350470453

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

func correctionFromFields(m map[string]any) PositionCorrection {
	return PositionCorrection{
		ID: int32(teleportIDOf(m)), Flags: uint32(int64(toF64(m["flags"]))),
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
	if c.Flags&8 != 0 {
		p.Yaw += previous.Yaw
	}
	if c.Flags&16 != 0 {
		p.Pitch += previous.Pitch
	}
	if protocol >= 768 {
		p.Pitch = clampF32(p.Pitch, -90, 90)
	}
	rel := c.Flags >> 5
	if protocol < 768 {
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

// ConfirmPosition 按原版顺序确认传送，再回报绝对坐标和视角。回报时落地位为假。
func (v *VersionedConn) ConfirmPosition(id int32, p PlayerPose) error {
	if err := v.SendPlay("teleport_confirm", map[string]any{"teleportId": int64(id)}); err != nil {
		return err
	}
	return v.SendMovement(p, true, true, false, false)
}

// SendMovement 按实际变化选择移动、转头或仅落地包。768 起第二位记录水平碰撞。
func (v *VersionedConn) SendMovement(p PlayerPose, position, look, ground, collision bool) error {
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
	w := wire.NewWriterCap(38)
	w.VarInt(id)
	if position {
		w.Float64(p.X)
		w.Float64(p.Y)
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
	if collision && v.Protocol >= 768 {
		flags |= 2
	}
	w.Byte(flags)
	return v.sendAt(v.Protocol, StatePlay, w.Bytes())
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
	if v.Protocol >= 764 {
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
	w.Byte(127)
	w.VarInt(1)
	w.Bool(false)
	w.Bool(true)
	if v.Protocol >= 768 {
		w.VarInt(0)
	}
	if v.Protocol >= 764 {
		return v.sendAt(v.Protocol, StateConfiguration, w.Bytes())
	}
	return v.sendAt(v.Protocol, StatePlay, w.Bytes())
}
