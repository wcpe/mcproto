package genproto

import "github.com/wcpe/mcproto/internal/wire"

// SimpleCodec 直译包通用 codec 面：生产分派与测试对拍双用。
// 按名分派时类型错误写入 Reader/Writer，不能让一个 Bot 的错误参数中断整个进程。
type SimpleCodec struct {
	ID     int32
	New    func() any
	Encode func(w *wire.Writer, v any)
	Decode func(r *wire.Reader, v any)
}

// Bind 将同一个包的读写函数绑定到统一类型。版本不同的同名包也必须拒绝交叉使用。
func Bind[T any](id int32, encode func(*wire.Writer, *T), decode func(*wire.Reader, *T)) SimpleCodec {
	return SimpleCodec{ID: id, New: func() any { return new(T) },
		Encode: func(w *wire.Writer, v any) {
			p, ok := v.(*T)
			if !ok || p == nil {
				w.Fail(wire.ErrPacketType)
				return
			}
			encode(w, p)
		},
		Decode: func(r *wire.Reader, v any) {
			p, ok := v.(*T)
			if !ok || p == nil {
				r.Fail(wire.ErrPacketType)
				return
			}
			decode(r, p)
		},
	}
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
