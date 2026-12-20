package genproto

import "github.com/wcpe/mcproto/internal/wire"

// SimpleCodec 直译包通用 codec 面：生产分派与测试对拍双用。
// 类型安全说明：Encode/Decode 闭包内部做类型断言——生产直调具体类型
// 不经过本表，本表面向「按名分派」场景，断言失败即编程错误立即暴露。
type SimpleCodec struct {
	ID     int32
	New    func() any
	Encode func(w *wire.Writer, v any)
	Decode func(r *wire.Reader, v any)
}

// registry 协议号 → 直译包 codec 表（init 注册填充）。
var registry = map[int32]map[string]SimpleCodec{}

// Register 生成包 init 注册（键 "dir/name"）。
func Register(protocol int32, codecs map[string]SimpleCodec) {
	registry[protocol] = codecs
}

// Lookup 按协议号+方向+包名查生成 codec。
func Lookup(protocol int32, dir, name string) (SimpleCodec, bool) {
	m, ok := registry[protocol]
	if !ok {
		return SimpleCodec{}, false
	}
	c, ok := m[dir+"/"+name]
	return c, ok
}

// ---- 跨版本族接口：实体移动系消费统一面 ----
// 生成结构体按形态匹配实现（形态漂移的版本不实现，消费方断言失败
// 回退解释器）。单断言取字段，零反射零分配。

// RelMove 相对移动族（rel_entity_move/entity_move_look 位置分量）。
type RelMove interface {
	RelMoveFields() (entityID int32, dx, dy, dz int16, onGround bool)
}

// EntityCarrier 携 entityId 的最小读取面。
type EntityCarrier interface {
	EntityIDOf() int32
}

// EntityTeleport 绝对传送族。
type EntityTeleport interface {
	TeleportFields() (entityID int32, x, y, z float64)
}

// EntityLook 视角族（yaw/pitch 为 1/256 度压缩字节）。
type EntityLook interface {
	LookFields() (yaw, pitch int8)
}
