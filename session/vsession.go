package session

import (
	"fmt"
	"sync"

	"github.com/wcpe/mcproto/genproto"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// VersionedConn 版本无关会话连接：包 id 按 schema 包表查，
// 包体按解释引擎编码——任何受支持协议号同一 API。
// 热路径说明：每包一次 map 查表 + 解释器递归编码，
// 静态生成码替换解释器为逐包渐进优化路径，语义不变。
type VersionedConn struct {
	*Conn
	Reg        *schema.Registry
	Protocol   int32
	OnTeleport func(x, y, z float64)
	// moveLayout 移动包布局校验缓存：name → 是否匹配静态假设。
	// 校验结果为 schema 静态属性，生命周期内不变——每包重校验曾使
	// fast path 比解释器还慢（基准实证 212ns vs 148ns），缓存后即返真。
	moveLayout sync.Map
	// OnCustomPayload 自定义负载回调（mod 通道流量）。
	// 返回 true 表示已消费（不再视为未处理包）。
	OnCustomPayload func(channel string, data []byte) bool
}

// NewVersionedConn 包装已有连接为版本无关会话。
func NewVersionedConn(c *Conn, reg *schema.Registry, protocol int32) *VersionedConn {
	return &VersionedConn{Conn: c, Reg: reg, Protocol: protocol}
}

// SendPlay 按语义名发 play 包：查包表取 id，解释器编码包体。
func (v *VersionedConn) SendPlay(name string, values map[string]any) error {
	id, ok := v.Reg.PacketID("play", "toServer", name)
	if !ok {
		return fmt.Errorf("play.toServer 包 %s 在协议 %d 不存在", name, v.Protocol)
	}
	// 移动系静态快速路径：20hz×N bot 的最大热路径。
	// 布局经 schema 校验匹配才启用，不符即回退解释器——正确性永远优先。
	if encoded, ok := v.tryFastMovement(id, name, values); ok {
		return v.Send(encoded)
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
	ground, ok6 := values["onGround"].(bool)
	if !ok6 {
		return nil, false
	}
	w.Bool(ground)
	return w.Bytes(), true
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
	want := []string{"x", "y", "z", "yaw", "pitch", "onGround"}
	switch name {
	case "position":
		want = []string{"x", "y", "z", "onGround"}
	case "look":
		want = []string{"yaw", "pitch", "onGround"}
	}
	if len(cont.Fields) != len(want) {
		return false
	}
	for i, f := range cont.Fields {
		if f.Name != want[i] {
			return false
		}
	}
	return true
}

func (v *VersionedConn) sendByID(state, dir string, id int32, name string, values map[string]any) error {
	body := wire.NewWriterCap(64)
	body.VarInt(id)
	tyName := "packet_" + name
	ty, ok := v.Reg.LookupDir(state, dir, tyName)
	if !ok {
		// 无类型定义的包：仅发 id（keepalive 等简单包的值手工编码由调用方负责的场景）
		if values == nil {
			return v.Send(body.Bytes())
		}
		return fmt.Errorf("包类型 %s 未注册", tyName)
	}
	if err := schema.Write(v.Reg, ty, values, body, nil); err != nil {
		return fmt.Errorf("包 %s 编码失败: %w", name, err)
	}
	return v.Send(body.Bytes())
}

// HandleFrame 版本无关包分派：keepalive 应答与传送确认按语义名识别。
// 返回 (包名, 是否已消费, error)。
func (v *VersionedConn) HandleFrame(payload []byte) (string, bool, error) {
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
	case "custom_payload":
		if v.OnCustomPayload == nil {
			return name, false, nil
		}
		channel := r.String(32767)
		data := r.Rest()
		if v.OnCustomPayload(channel, data) {
			return name, true, nil
		}
		return name, false, nil
	case "keep_alive":
		// 回应：serverbound keepalive 同值返回
		kaID, ok := v.Reg.PacketID("play", "toServer", "keep_alive")
		if !ok {
			return name, true, fmt.Errorf("serverbound keepalive 不存在")
		}
		// 载荷原样回显（id 之后的内容即 keepalive 值，全版本形态一致为单字段）
		rest := r.Rest()
		out := wire.NewWriterCap(len(rest) + 5)
		out.VarInt(kaID)
		out.Write(rest)
		if err := v.Send(out.Bytes()); err != nil {
			return name, true, err
		}
		return name, true, nil
	case "position", "position_look", "sync_position", "player_position":
		// 传送同步：解析 xyz + teleport id 并确认
		// 各版本字段布局差异大，用解释器解码 packet 类型
		ty, ok := v.Reg.Lookup("packet_" + name)
		if !ok {
			return name, false, nil
		}
		vals, err := schema.Read(v.Reg, ty, r, nil)
		if err != nil {
			return name, true, fmt.Errorf("传送包解析失败: %w", err)
		}
		if m, ok := vals.(map[string]any); ok {
			x := toF64(m["x"])
			y := toF64(m["y"])
			z := toF64(m["z"])
			tpID := teleportIDOf(m)
			if v.OnTeleport != nil {
				v.OnTeleport(x, y, z)
			}
			if err := v.SendPlay("teleport_confirm", map[string]any{"teleportId": int64(tpID)}); err != nil {
				return name, true, err
			}
		}
		return name, true, nil
	}
	return name, false, nil
}

func toF64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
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
	ty, ok := v.Reg.LookupDir("play", "toClient", "packet_"+name)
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
	return v.Send(w.Bytes())
}
