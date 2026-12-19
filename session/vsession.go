package session

import (
	"fmt"

	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/wire"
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
	return v.sendByID("play", "toServer", id, name, values)
}

func (v *VersionedConn) sendByID(state, dir string, id int32, name string, values map[string]any) error {
	body := wire.NewWriterCap(64)
	body.VarInt(id)
	tyName := "packet_" + name
	ty, ok := v.Reg.Lookup(tyName)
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
