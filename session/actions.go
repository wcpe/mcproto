package session

import (
	"fmt"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
)

// 原版内容操作语义层：挖掘、实体交互、聊天命令等高频动作原语。
// 全部走 schema 驱动版本无关编码，版本字段差异由数据层吸收。
// 离线模式服务器接受空签名聊天；在线模式签名流程属正版验证挂点范围。

// Chat 发送聊天消息（离线服空签名形态）。
func (v *VersionedConn) Chat(message string) error {
	return v.SendPlay("chat_message", map[string]any{
		"message":      message,
		"timestamp":    time.Now().UnixMilli(),
		"salt":         int64(0),
		"signature":    nil,
		"offset":       int64(0),
		"checksum":     int64(1), // 770 起空的 last-seen 列表校验初值。
		"acknowledged": []byte{0, 0, 0},
	})
}

// Command 发送斜杠命令（不带前导斜杠）。
func (v *VersionedConn) Command(cmd string) error {
	return v.SendPlay("chat_command", map[string]any{
		"command":            cmd,
		"timestamp":          time.Now().UnixMilli(),
		"salt":               int64(0),
		"argumentSignatures": []any{},
		"messageCount":       int64(0),
		"acknowledged":       []byte{0, 0, 0},
	})
}

// Attack 攻击实体。
func (v *VersionedConn) Attack(entityID int32, sneaking bool) error {
	return v.SendPlay("use_entity", map[string]any{
		"target":   int64(entityID),
		"mouse":    int64(1),
		"sneaking": sneaking,
	})
}

// Interact 交互实体（hand 0=主手 1=副手）。
func (v *VersionedConn) Interact(entityID int32, hand int32, sneaking bool) error {
	return v.SendPlay("use_entity", map[string]any{
		"target":   int64(entityID),
		"mouse":    int64(0),
		"hand":     int64(hand),
		"sneaking": sneaking,
	})
}

// InteractAt 带命中点交互实体。
func (v *VersionedConn) InteractAt(entityID int32, x, y, z float32, hand int32, sneaking bool) error {
	return v.SendPlay("use_entity", map[string]any{
		"target":   int64(entityID),
		"mouse":    int64(2),
		"x":        x,
		"y":        y,
		"z":        z,
		"hand":     int64(hand),
		"sneaking": sneaking,
	})
}

// DigStatus 挖掘状态机原语。
type DigStatus int32

const (
	DigStart          DigStatus = 0
	DigCancel         DigStatus = 1
	DigFinish         DigStatus = 2
	DigDropStack      DigStatus = 3
	DigDropItem       DigStatus = 4
	DigUseItem        DigStatus = 5
	DigSwapItemInHand DigStatus = 6
)

// Dig 挖掘与物品使用动作（sequence 为放置/挖掘序号）。
func (v *VersionedConn) Dig(status DigStatus, x, y, z int32, face int8, sequence int32) error {
	return v.SendPlay("block_dig", map[string]any{
		"status":   int64(status),
		"location": PosValue(x, y, z),
		"face":     int64(face),
		"sequence": int64(sequence),
	})
}

// SwingArm 挥臂动画（0=主手 1=副手）。
func (v *VersionedConn) SwingArm(hand int32) error {
	return v.SendPlay("arm_animation", map[string]any{"hand": int64(hand)})
}

// EntityAction 实体动作（start_sneaking 等语义名，mapper 自动反映射）。
func (v *VersionedConn) EntityAction(entityID int32, action string) error {
	return v.SendPlay("entity_action", map[string]any{
		"entityId":  int64(entityID),
		"actionId":  action,
		"jumpBoost": int64(0),
	})
}

// UseItem 使用物品（右键空挥/放置物品的 use_item 包）。
func (v *VersionedConn) UseItem(hand int32, sequence int32) error {
	return v.UseItemFacing(hand, sequence, 0, 0)
}

// UseItemFacing 自 767 起将使用物品时的实际视角一并发送。
func (v *VersionedConn) UseItemFacing(hand, sequence int32, yaw, pitch float32) error {
	return v.SendPlay("use_item", map[string]any{
		"rotation": map[string]any{"x": yaw, "y": pitch},
		"hand":     int64(hand),
		"sequence": int64(sequence),
	})
}

// PosValue 构造 position bitfield 值（schema 解释器期望的形态）。
func PosValue(x, y, z int32) map[string]any {
	return map[string]any{"x": int64(x), "y": int64(y), "z": int64(z)}
}

// VehicleMove 载具移动上报（未落地形态，兼容旧的五点位置视角 API）。
func (v *VersionedConn) VehicleMove(x, y, z float64, yaw, pitch float32) error {
	return v.VehicleMoveWithGround(x, y, z, yaw, pitch, false)
}

// VehicleMoveWithGround 载具移动上报。769 起原版包体增加 onGround；
// 旧协议由 schema 忽略该字段，保持同一调用语义。
func (v *VersionedConn) VehicleMoveWithGround(
	x, y, z float64,
	yaw, pitch float32,
	onGround bool,
) error {
	return v.SendPlay("vehicle_move", map[string]any{
		"x": x, "y": y, "z": z, "yaw": yaw, "pitch": pitch, "onGround": onGround,
	})
}

// SteerVehicle 载具转向输入（ sideways/forward f32 + jump/sneak 位掩码 u8）。
// flags 位：0x1=jump 0x2=sneak（wiki.vg 语义）。
func (v *VersionedConn) SteerVehicle(sideways, forward float32, flags uint8) error {
	return v.SendPlay("steer_vehicle", map[string]any{
		"sideways": sideways, "forward": forward, "jump": flags,
	})
}

// SteerBoat 船桨输入（左右桨独立 bool）。
func (v *VersionedConn) SteerBoat(leftPaddle, rightPaddle bool) error {
	return v.SendPlay("steer_boat", map[string]any{
		"leftPaddle": leftPaddle, "rightPaddle": rightPaddle,
	})
}

// SetFlying 纯落地状态上报（无位置无视角——最小移动保活包）。
func (v *VersionedConn) SetFlying(onGround bool) error {
	return v.SendMovement(PlayerPose{}, false, false, onGround, false)
}

// PlayerInput 移动输入位掩码上报（1.21.x 起替代 steer_vehicle 的现代形态）。
// inputs 位掩码按位序：forward/backward/left/right/jump/shift/sprint。
func (v *VersionedConn) PlayerInput(inputs uint8) error {
	return v.SendPlay("player_input", map[string]any{"inputs": inputs})
}

// SendCustomPayload play 态自定义负载发送（mod 通道客户端主动上行）。
// mod 协议包收发 API 的协议侧底座：fabric 通道注册同步、neoforge 协商、
// 插件消息通道业务流量都经此上行。
func (v *VersionedConn) SendCustomPayload(channel string, data []byte) error {
	id, ok := v.Reg.PacketID("play", "toServer", "custom_payload")
	if !ok {
		return fmt.Errorf("协议 %d 无 serverbound custom_payload", v.Protocol)
	}
	w := wire.NewWriterCap(len(data) + 32)
	w.VarInt(id)
	w.String(channel)
	w.Write(data)
	return v.Send(w.Bytes())
}

// ClientCommand 客户端命令（action 语义名 perform_respawn/request_stats——
// 死亡后服务端等待该包才重生玩家，vanilla 死亡界面「重生」按钮即此）。
func (v *VersionedConn) ClientCommand(action string) error {
	return v.SendPlay("client_command", map[string]any{"actionId": action})
}

// Respawn 重生请求（client_command perform_respawn 语义别名）。
func (v *VersionedConn) Respawn() error {
	return v.ClientCommand("perform_respawn")
}
