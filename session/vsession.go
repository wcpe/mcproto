package session

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wcpe/mcproto/genproto"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// VersionedConn 版本无关会话连接：包 id 按 schema 包表查，
// 包体按解释引擎编码——任何受支持协议号同一 API。
// 热路径说明：每包一次 map 查表 + 解释器递归编码，
// 静态生成码替换解释器为逐包渐进优化路径，语义不变。
type VersionedConn struct {
	*Conn
	Reg       *schema.Registry
	Protocol  int32
	ownEntity atomic.Int32
	// 重生沿用原来的短等待，初次进服不能用墙钟时间推断服务端已经执行玩家 tick。
	respawnNotBefore time.Time
	// OnCorrection 接管原版传送校正，调用方在同一移动锁内解析相对位置并调用 ConfirmPosition。
	// 未设置时保留 OnTeleport 的原始坐标通知与自动确认。
	OnCorrection func(PositionCorrection) error
	OnTeleport   func(x, y, z float64)
	// OnRotation 接管仅视角校正。未设置时保留未消费语义，不自动发送移动或传送确认。
	OnRotation func(RotationCorrection) error
	// moveLayout 移动包布局校验缓存：name → 是否匹配静态假设。
	// 校验结果为 schema 静态属性，生命周期内不变——每包重校验曾使
	// fast path 比解释器还慢（基准实证 212ns vs 148ns），缓存后即返真。
	moveLayout sync.Map
	// OnCustomPayload 接收游戏插件消息。标准注册和注销只派发本轮实际变化的名称。
	// 返回 true 表示已消费（不再视为未处理包）。
	OnCustomPayload func(channel string, data []byte) bool
}

// NewVersionedConn 包装已有连接为版本无关会话。
func NewVersionedConn(c *Conn, reg *schema.Registry, protocol int32) *VersionedConn {
	return &VersionedConn{Conn: c, Reg: reg, Protocol: protocol}
}

// SendPlay 按语义名发 play 包：查包表取 id，解释器编码包体。
func (v *VersionedConn) SendPlay(name string, values map[string]any) error {
	switch name {
	case "custom_payload":
		channel, ok := values["channel"].(string)
		data, bytesOK := values["data"].([]byte)
		if !ok || !bytesOK && values["data"] != nil {
			return &PayloadError{v.Protocol, StatePlay, ErrPayloadMalformed}
		}
		return v.SendCustomPayload(channel, data)
	case "configuration_acknowledged":
		return v.acknowledgeConfiguration(nil)
	case "teleport_confirm", "position", "position_look", "look", "flying":
		if !payloadRegistry(v.Reg, v.Protocol) {
			return &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
		}
	}
	id, ok := v.Reg.PacketID("play", "toServer", name)
	if !ok {
		return fmt.Errorf("%w: play.toServer 包 %s 在协议 %d 不存在", profile.ErrUnsupported, name, v.Protocol)
	}
	if profile.For(v.Protocol).MovementFlags && (name == "position" || name == "position_look" || name == "look" || name == "flying") {
		if _, exists := values["flags"]; !exists {
			if mask, ok := movementFlags(values); ok {
				normalized := make(map[string]any, len(values)+1)
				for key, value := range values {
					normalized[key] = value
				}
				normalized["flags"] = mask
				values = normalized
			}
		}
	}
	// 移动系静态快速路径：20hz×N bot 的最大热路径。
	// 布局经 schema 校验匹配才启用，不符即回退解释器——正确性永远优先。
	if encoded, ok := v.tryFastMovement(id, name, values); ok {
		return v.sendAt(v.Protocol, StatePlay, encoded)
	}
	return v.sendByID("play", "toServer", id, name, values)
}

// tryFastMovement 移动三包（position/position_look/look）静态编码。
func (v *VersionedConn) tryFastMovement(id int32, name string, values map[string]any) ([]byte, bool) {
	if name != "position" && name != "position_look" && name != "look" {
		return nil, false
	}
	if !v.movementLayoutVerified(name) {
		return nil, false
	}
	w := wire.NewWriterCap(48)
	w.VarInt(id)
	f64 := func(key string) (float64, bool) {
		val, ok := values[key].(float64)
		return val, ok
	}
	x, ok1 := f64("x")
	y, ok2 := f64("y")
	z, ok3 := f64("z")
	if name != "look" {
		if !ok1 || !ok2 || !ok3 {
			return nil, false
		}
		w.Float64(x)
		w.Float64(y)
		w.Float64(z)
	}
	if name != "position" {
		yaw, ok4 := values["yaw"].(float32)
		pitch, ok5 := values["pitch"].(float32)
		if !ok4 || !ok5 {
			return nil, false
		}
		w.Float32(yaw)
		w.Float32(pitch)
	}
	if profile.For(v.Protocol).MovementFlags {
		flags, ok := movementFlags(values)
		if !ok {
			return nil, false
		}
		w.Byte(flags)
	} else {
		ground, ok6 := values["onGround"].(bool)
		if !ok6 {
			return nil, false
		}
		w.Bool(ground)
	}
	return w.Bytes(), true
}

// movementFlags 解析 768+ 的 MovementFlags，接受整数掩码或语义 map。
func movementFlags(values map[string]any) (byte, bool) {
	if raw, ok := values["flags"]; ok {
		if m, ok := raw.(map[string]any); ok {
			var mask byte
			if on, ok := bitValue(m["onGround"]); ok && on {
				mask |= 1
			}
			if on, ok := bitValue(m["hasHorizontalCollision"]); ok && on {
				mask |= 2
			}
			return mask, true
		}
		if m, ok := raw.(map[string]bool); ok {
			var mask byte
			if m["onGround"] {
				mask |= 1
			}
			if m["hasHorizontalCollision"] {
				mask |= 2
			}
			return mask, true
		}
		if mask, ok := numericMask(raw); ok {
			return byte(mask), true
		}
		return 0, false
	}
	ground, ok := values["onGround"].(bool)
	if !ok {
		return 0, false
	}
	var mask byte
	if ground {
		mask |= 1
	}
	if collision, ok := values["hasHorizontalCollision"].(bool); ok && collision {
		mask |= 2
	}
	return mask, true
}

func bitValue(v any) (bool, bool) {
	if b, ok := v.(bool); ok {
		return b, true
	}
	if n, ok := numericMask(v); ok {
		return n != 0, true
	}
	return false, false
}

func numericMask(v any) (uint64, bool) {
	switch n := v.(type) {
	case int:
		return uint64(n), true
	case int8:
		return uint64(n), true
	case int16:
		return uint64(n), true
	case int32:
		return uint64(n), true
	case int64:
		return uint64(n), true
	case uint:
		return uint64(n), true
	case uint8:
		return uint64(n), true
	case uint16:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case uint64:
		return n, true
	}
	return 0, false
}

// movementLayoutVerified 校验该版本移动包字段布局与静态假设一致。
func (v *VersionedConn) movementLayoutVerified(name string) bool {
	if cached, ok := v.moveLayout.Load(name); ok {
		return cached.(bool)
	}
	verified := v.verifyMovementLayout(name)
	v.moveLayout.Store(name, verified)
	return verified
}

func (v *VersionedConn) verifyMovementLayout(name string) bool {
	ty, ok := v.Reg.LookupDir("play", "toServer", "packet_"+name)
	if !ok {
		return false
	}
	cont, ok := ty.(*schema.Container)
	if !ok {
		return false
	}
	want := []string{"x", "y", "z", "yaw", "pitch"}
	switch name {
	case "position":
		want = []string{"x", "y", "z"}
	case "look":
		want = []string{"yaw", "pitch"}
	}
	if profile.For(v.Protocol).MovementFlags {
		want = append(want, "flags")
	} else {
		want = append(want, "onGround")
	}
	if len(cont.Fields) != len(want) {
		return false
	}
	for i, f := range cont.Fields {
		if f.Name != want[i] {
			return false
		}
		switch f.Name {
		case "x", "y", "z":
			if !isNative(f.Type, "f64") {
				return false
			}
		case "yaw", "pitch":
			if !isNative(f.Type, "f32") {
				return false
			}
		case "onGround":
			if !isNative(f.Type, "bool") {
				return false
			}
		case "flags":
			if !v.isMovementFlagsType(f.Type) {
				return false
			}
		}
	}
	return true
}

func isNative(ty schema.Type, name string) bool {
	n, ok := ty.(schema.Native)
	return ok && string(n) == name
}

func (v *VersionedConn) isMovementFlagsType(ty schema.Type) bool {
	for depth := 0; depth < 4; depth++ {
		switch t := ty.(type) {
		case *schema.Bitflags:
			return isNative(t.Type, "u8") &&
				t.Mappings["onGround"] == 0 &&
				t.Mappings["hasHorizontalCollision"] == 1
		case schema.Native:
			next, ok := v.Reg.Lookup(string(t))
			if !ok {
				return false
			}
			ty = next
		default:
			return false
		}
	}
	return false
}

func (v *VersionedConn) sendByID(state, dir string, id int32, name string, values map[string]any) error {
	body := wire.NewWriterCap(64)
	body.VarInt(id)
	ty, ok := v.Reg.PacketType(state, dir, name)
	if !ok {
		// 无类型定义的包：仅发 id（keepalive 等简单包的值手工编码由调用方负责的场景）
		if values == nil {
			return v.sendAt(v.Protocol, StatePlay, body.Bytes())
		}
		return fmt.Errorf("包类型 %s 未注册", name)
	}
	if err := schema.Write(v.Reg, ty, values, body, nil); err != nil {
		return fmt.Errorf("协议 %d 的 %s.%s 包 %s 编码失败: %w", v.Protocol, state, dir, name, err)
	}
	return v.enqueuePlay(name, body.Bytes())
}

// HandleFrame 版本无关包分派：keepalive 应答与传送确认按语义名识别。
// 返回 (包名, 是否已消费, error)。
func (v *VersionedConn) HandleFrame(payload []byte) (string, bool, error) {
	// 同一编号在不同版本可能分别表示业务包和断开通知。必须在查表及副作用之前核对。
	if !payloadRegistry(v.Reg, v.Protocol) {
		return "", false, &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
	}
	if v.Conn != nil {
		if err := v.checkPlay(v.Protocol); err != nil {
			return "", false, err
		}
	}
	r := wire.NewReader(payload)
	id := int32(r.VarInt())
	if r.Err() != nil {
		return "", false, r.Err()
	}
	name, ok := v.Reg.PacketName("play", "toClient", id)
	if !ok {
		return fmt.Sprintf("unknown_%#x", id), false, nil
	}
	switch name {
	case "login", "respawn":
		// 1.7 挥臂包需要发送自己的实体编号，保留原包给上层处理。
		if name == "login" && v.Protocol <= 5 && r.Remaining() >= 4 {
			peek := *r
			v.ownEntity.Store(peek.Int32())
		}
		if err := v.observeWorldChange(name, r); err != nil {
			return name, false, err
		}
		v.respawnNotBefore = time.Time{}
		if name == "respawn" && profile.For(v.Protocol).TeleportPose {
			v.respawnNotBefore = time.Now().Add(time.Second / 20)
		}
		return name, false, nil
	case "transaction":
		// 旧版容器点击被拒绝后必须回执，否则服务端冻结同一窗口的后续交易。
		window, action, accepted := r.Byte(), r.Int16(), r.Bool()
		if r.Err() != nil || r.Remaining() != 0 {
			return name, true, fmt.Errorf("协议 %d transaction 载荷无效", v.Protocol)
		}
		if accepted {
			return name, false, nil
		}
		return name, true, v.SendPlay("transaction", map[string]any{"windowId": window, "action": action, "accepted": true})
	case "custom_payload":
		consumed, err := v.receivePayload(r)
		return name, consumed, err
	case "start_configuration":
		// 保持未消费语义，由调用方暂停游戏操作并发送 configuration_acknowledged。
		if r.Remaining() != 0 {
			return name, false, &PayloadError{v.Protocol, StatePlay, ErrPayloadMalformed}
		}
		if !profile.For(v.Protocol).Configuration {
			return name, false, &PayloadError{v.Protocol, StatePlay, ErrPayloadProtocol}
		}
		return name, false, v.Conn.changePhase(v.Protocol, StatePlay, StateReconfiguring, nil)
	case "kick_disconnect", "disconnect":
		if v.Conn != nil {
			v.shutdown()
		}
		return name, true, fmt.Errorf("服务端断开连接: %s", readReasonText(v.Protocol, r))
	case "ping", "keep_alive":
		reply, size := "pong", 4
		body := r.Rest()
		if name == "keep_alive" {
			reply, size = "keep_alive", 8
			switch {
			case v.Protocol <= 5:
				size = 4
			case profile.VarIntKeepAlive(v.Protocol):
				// 1.8 至 1.12.1 使用 VarInt，严格消费一个值并按原始字节回传。
				_, n, err := wire.ReadVarInt(body)
				if err != nil {
					return name, true, fmt.Errorf("keep_alive 编码无效: %w", err)
				}
				size = n
			}
		}
		if len(body) != size {
			return name, true, fmt.Errorf("%s 载荷应为 %d 字节", name, size)
		}
		outID, ok := v.Reg.PacketID("play", "toServer", reply)
		if !ok {
			return name, true, fmt.Errorf("协议 %d 缺少 %s", v.Protocol, reply)
		}
		out := wire.NewWriterCap(size + 5)
		out.VarInt(outID)
		out.Write(body)
		return name, true, v.sendAt(v.Protocol, StatePlay, out.Bytes())
	case "chunk_batch_finished":
		if count := r.VarInt(); r.Err() != nil || count < 0 || r.Remaining() != 0 {
			return name, true, fmt.Errorf("区块批次计数无效")
		}
		// 接收端没有渲染开销，采用原版初始每 tick 接收速率，释放下一批的流控窗口。
		return name, true, v.SendPlay("chunk_batch_received", map[string]any{"chunksPerTick": float32(7)})
	case "player_rotation":
		if v.OnRotation == nil {
			return name, false, nil
		}
		return name, true, v.handleRotation(r)
	case "position", "position_look":
		ty, ok := v.Reg.PacketType("play", "toClient", name)
		if !ok {
			return name, true, fmt.Errorf("缺少下行传送包 %s", name)
		}
		vals, err := schema.Read(v.Reg, ty, r, nil)
		if err != nil {
			return name, true, fmt.Errorf("传送包解析失败: %w", err)
		}
		m, ok := vals.(map[string]any)
		if !ok || r.Err() != nil || r.Remaining() != 0 || (v.Protocol >= 107 && m["teleportId"] == nil) {
			return name, true, fmt.Errorf("传送包字段不完整或长度不符")
		}
		correction := correctionFromFields(m)
		if !correction.validPosition() || !validAngles(correction.Yaw, correction.Pitch) || !finite(correction.DX) || !finite(correction.DY) || !finite(correction.DZ) {
			return name, true, fmt.Errorf("位置校正包含非有限值")
		}
		if !v.respawnNotBefore.IsZero() {
			delay := time.Until(v.respawnNotBefore)
			v.respawnNotBefore = time.Time{}
			if delay > 0 && v.Conn != nil {
				timer := time.NewTimer(delay)
				select {
				case <-timer.C:
				case <-v.done:
					timer.Stop()
					return name, true, v.writeFailure()
				}
			}
		}
		if profile.For(v.Protocol).Stance {
			correction.Y -= legacyEyeHeight
		}
		return name, true, v.handlePosition(correction)
	}
	return name, false, nil
}

func toF64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int8:
		return float64(n)
	case uint8:
		return float64(n)
	case int32:
		return float64(n)
	case uint32:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func teleportIDOf(m map[string]any) int64 {
	for _, key := range []string{"teleportId", "teleport_id", "id"} {
		if v, ok := m[key]; ok {
			switch iv := v.(type) {
			case int64:
				return iv
			case int32:
				return int64(iv)
			case int:
				return int64(iv)
			}
		}
	}
	return 0
}

// DecodeClientbound 解码 play 态 clientbound 包体（id 之后的内容）为字段值表。
// 行为层感知（实体追踪/世界状态）的公共入口——internal 边界内完成
// 帧层与解释器细节，消费方只面对语义值。
// 返回值 nil+false 表示该包名无类型定义（版本缺包）。
func (v *VersionedConn) DecodeClientbound(name string, body []byte) (map[string]any, bool, error) {
	ty, ok := v.Reg.PacketType("play", "toClient", name)
	if !ok {
		return nil, false, nil
	}
	r := wire.NewReader(body)
	vals, err := schema.ReadLenient(v.Reg, ty, r)
	m, _ := vals.(map[string]any)
	// 宽容语义：部分值优先返回，err 仅诊断——调用方按 m 非空即用
	if len(m) > 0 {
		return m, true, err
	}
	if err != nil {
		return nil, true, err
	}
	return m, true, nil
}

// DecodeTypedClientbound 类型化入站解码：生成码命中即静态解码返回
// 类型化结构体指针（零中间 map 分配，基准 21.6x 于解释器）；
// 未命中返回 (nil, false)——调用方回退 DecodeClientbound 解释器路径。
// body 为剥掉包 id 的包体。
func (v *VersionedConn) DecodeTypedClientbound(name string, body []byte) (any, bool) {
	codec, ok := genproto.Lookup(v.Protocol, "toClient", name)
	if !ok {
		return nil, false
	}
	out := codec.New()
	r := wire.NewReader(body)
	codec.Decode(r, out)
	if r.Err() != nil || r.Remaining() != 0 {
		return nil, false
	}
	return out, true
}

// SendPlayTyped 类型化出站直编：packet 为生成结构体指针（如
// &p763.C2SArmAnimation{...}）。生成码未命中返回错误——调用方
// 应回退 SendPlay 解释器路径。生成字节与解释器逐字节对拍锁定，
// 无运行时布局校验开销。
func (v *VersionedConn) SendPlayTyped(name string, packet any) error {
	codec, ok := genproto.Lookup(v.Protocol, "toServer", name)
	if !ok {
		return fmt.Errorf("play.toServer 包 %s 在协议 %d 无生成 codec", name, v.Protocol)
	}
	w := wire.NewWriterCap(64)
	w.VarInt(codec.ID)
	codec.Encode(w, packet)
	if err := w.Err(); err != nil {
		return err
	}
	if name == "configuration_acknowledged" {
		return v.acknowledgeConfiguration(w.Bytes())
	}
	return v.enqueuePlay(name, w.Bytes())
}
