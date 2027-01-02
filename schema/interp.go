package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
)

// ErrDecodeTruncated 表示输入在 schema 字段完成前结束。
var ErrDecodeTruncated = errors.New("schema 数据被截断")

// ErrDecodeTrailing 表示完整字段后仍有未消费的字节。
var ErrDecodeTrailing = errors.New("schema 数据尾部存在多余字节")

// Decode 使用公开的字节切片入口解码一个完整 schema 值。
// 它不会返回部分成功值，适合外部模块处理结构化插件消息字段。
func Decode(reg *Registry, ty Type, data []byte) (any, error) {
	if reg == nil || ty == nil {
		return nil, fmt.Errorf("schema 注册表或类型为空")
	}
	r := wire.NewReader(data)
	value, err := Read(reg, ty, r, nil)
	if err != nil {
		if errors.Is(err, wire.ErrBufferUnderflow) || errors.Is(r.Err(), wire.ErrBufferUnderflow) {
			return nil, ErrDecodeTruncated
		}
		return nil, err
	}
	if errors.Is(r.Err(), wire.ErrBufferUnderflow) {
		return nil, ErrDecodeTruncated
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	if r.Remaining() != 0 {
		return nil, ErrDecodeTrailing
	}
	return value, nil
}

// Encode 使用公开的字节切片入口编码一个 schema 值。
// 返回的字节独立于内部 writer 缓冲区，调用方可以安全保留或修改。
func Encode(reg *Registry, ty Type, value any) ([]byte, error) {
	if reg == nil || ty == nil {
		return nil, fmt.Errorf("schema 注册表或类型为空")
	}
	w := wire.NewWriterCap(64)
	if err := Write(reg, ty, value, w, nil); err != nil {
		return nil, err
	}
	return append([]byte(nil), w.Bytes()...), nil
}

// Registry 类型注册表：一份 protocol.json 全部命名类型的解析结果。
// 解释执行时按名字查表解析 Native 引用——查表在装载期一次性完成，
// 热路径不重复解析字符串（禁绕路规则的落地）。
type Registry struct {
	protocol int32
	types    map[string]Type
	// dirTypes[state][dir][name] 方向作用域类型——同名包双向并存的关键
	// （如 position 在 clientbound 是传送同步、serverbound 是移动上报，布局完全不同）。
	dirTypes map[string]map[string]map[string]Type
	// packets[state][direction] = 包 id → minecraft-data 语义包名。
	// 装载期从各状态方向的 packet mapper 提取——版本无关会话层的地基。
	packets map[string]map[string]map[int32]string
	// 插件回复可能一帧触发多次发送，装载时同时构造反向索引。
	packetIDs   map[string]map[string]map[string]int32
	packetTypes map[string]map[string]map[string]Type
}

// PacketID 按状态/方向/语义名反查包 id。
func (r *Registry) PacketID(state, dir, name string) (int32, bool) {
	id, ok := r.packetIDs[state][dir][name]
	return id, ok
}

// PacketName 按状态/方向/id 查语义名。
func (r *Registry) PacketName(state string, dir string, id int32) (string, bool) {
	n, ok := r.packets[state][dir][id]
	return n, ok
}

// PacketIDs 导出某状态方向全部 id→名映射（拷贝）。
func (r *Registry) PacketIDs(state, dir string) map[int32]string {
	out := map[int32]string{}
	for id, n := range r.packets[state][dir] {
		out[id] = n
	}
	return out
}

// LoadFile 装载一份 protocol.json：types 顶层 + 各状态方向类型全部注册。
func LoadFile(data []byte) (*Registry, error) {
	return LoadProtocol(0, data)
}

// Protocol 返回注册表绑定的协议号。直接用 LoadFile 装载的自定义表返回 0。
func (r *Registry) Protocol() int32 { return r.protocol }

// LoadProtocol 在装载协议定义时保留版本，供会话核对阶段和双向包号。
func LoadProtocol(protocol int32, data []byte) (*Registry, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("protocol.json 解析失败: %w", err)
	}
	reg := &Registry{protocol: protocol, types: map[string]Type{}, dirTypes: map[string]map[string]map[string]Type{}}
	register := func(name string, raw json.RawMessage) error {
		if _, dup := reg.types[name]; dup {
			return fmt.Errorf("类型重复注册: %s", name)
		}
		t, err := ParseType(raw)
		if err != nil {
			return fmt.Errorf("类型 %s 解析失败: %w", name, err)
		}
		reg.types[name] = t
		return nil
	}
	for name, raw := range f.Types {
		if err := register(name, raw); err != nil {
			return nil, err
		}
	}
	reg.packets = map[string]map[string]map[int32]string{}
	reg.packetIDs = map[string]map[string]map[string]int32{}
	states := []struct {
		name string
		st   *StateTypes
	}{
		{"handshake", f.Handshaking},
		{"status", f.Status},
		{"login", f.Login},
		{"configuration", f.Configuration},
		{"play", f.Play},
	}
	for _, se := range states {
		if se.st == nil {
			continue
		}
		for _, de := range []struct {
			name string
			dir  Direction
		}{
			{"toServer", se.st.ToServer},
			{"toClient", se.st.ToClient},
		} {
			for name, raw := range de.dir.Types {
				// 各状态方向的类型与全局 types 同名者以后注册为准——
				// minecraft-data 语义本来就是方向内覆盖
				t, err := ParseType(raw)
				if err != nil {
					return nil, fmt.Errorf("状态类型 %s 解析失败: %w", name, err)
				}
				reg.types[name] = t
				if reg.dirTypes[se.name] == nil {
					reg.dirTypes[se.name] = map[string]map[string]Type{}
				}
				if reg.dirTypes[se.name][de.name] == nil {
					reg.dirTypes[se.name][de.name] = map[string]Type{}
				}
				reg.dirTypes[se.name][de.name][name] = t
				// packet 类型：提取 mapper 建立 id 表
				if name == "packet" {
					if ids := extractPacketIDs(t); ids != nil {
						if reg.packets[se.name] == nil {
							reg.packets[se.name] = map[string]map[int32]string{}
							reg.packetIDs[se.name] = map[string]map[string]int32{}
						}
						reg.packets[se.name][de.name] = ids
						names := make(map[string]int32, len(ids))
						for id, name := range ids {
							if prev, exists := names[name]; !exists || id < prev {
								names[name] = id
							}
						}
						reg.packetIDs[se.name][de.name] = names
					}
				}
			}
		}
	}
	// 全部类型装载后再解引用。直接按方向索引，避免每个包都遍历外层 container。
	reg.packetTypes = make(map[string]map[string]map[string]Type, len(reg.packets))
	for state, dirs := range reg.packetIDs {
		reg.packetTypes[state] = make(map[string]map[string]Type, len(dirs))
		for dir, ids := range dirs {
			bodies := make(map[string]Type, len(ids))
			for packet := range ids {
				if body, ok := reg.resolvePacketBody(state, dir, packet); ok {
					bodies[packet] = body
				}
			}
			reg.packetTypes[state][dir] = bodies
		}
	}
	return reg, nil
}

// extractPacketIDs 从 packet container 的 name 字段 mapper 提取 id→包名表。
func extractPacketIDs(t Type) map[int32]string {
	cont, ok := t.(*Container)
	if !ok {
		return nil
	}
	for _, f := range cont.Fields {
		if f.Name != "name" {
			continue
		}
		mp, ok := f.Type.(*Mapper)
		if !ok {
			return nil
		}
		out := map[int32]string{}
		for hexID, name := range mp.Mappings {
			id, err := parseMapperKey(hexID)
			if err != nil {
				continue
			}
			out[id] = name
		}
		return out
	}
	return nil
}

// LookupDir 方向作用域查类型：优先方向内注册，回退全局 types。
func (r *Registry) LookupDir(state, dir, name string) (Type, bool) {
	if t, ok := r.dirTypes[state][dir][name]; ok {
		return t, true
	}
	return r.Lookup(name)
}

// PacketType 按状态/方向/语义名解析 packet 参数类型。
// packet_<name> 未必存在：公共包体常以 packet_common_* 命名，必须经 params switch 解析。
func (r *Registry) PacketType(state, dir, name string) (Type, bool) {
	t, ok := r.packetTypes[state][dir][name]
	return t, ok
}

func (r *Registry) resolvePacketBody(state, dir, name string) (Type, bool) {
	t, ok := r.LookupDir(state, dir, "packet")
	if !ok {
		return nil, false
	}
	c, ok := t.(*Container)
	if !ok {
		return nil, false
	}
	for _, f := range c.Fields {
		if f.Name != "params" {
			continue
		}
		sw, ok := f.Type.(*Switch)
		if !ok {
			return nil, false
		}
		if ty, ok := sw.Fields[name]; ok {
			return r.resolveDirType(state, dir, ty), true
		}
		if sw.Default != nil {
			return r.resolveDirType(state, dir, sw.Default), true
		}
		return nil, false
	}
	return nil, false
}

// resolveDirType 沿 Native 引用逐层解析，优先当前状态/方向作用域。
// 同名包在两个方向布局不同（如 tab_complete），直接查全局表会拿错方向。
func (r *Registry) resolveDirType(state, dir string, ty Type) Type {
	for depth := 0; depth < 8; depth++ {
		native, ok := ty.(Native)
		if !ok {
			return ty
		}
		name := string(native)
		// 原生包体（例如 26.3 的 punch 是 void）不能继续解析到声明占位符 native。
		if IsNative(name) {
			return ty
		}
		if next, ok := r.dirTypes[state][dir][name]; ok {
			ty = next
			continue
		}
		if next, ok := r.types[name]; ok {
			ty = next
			continue
		}
		return ty
	}
	return ty
}

// Lookup 按名查类型。
func (r *Registry) Lookup(name string) (Type, bool) {
	t, ok := r.types[name]
	return t, ok
}

// Names 全部注册名（校验工具用）。
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.types))
	for n := range r.types {
		out = append(out, n)
	}
	return out
}

// scope 字段求值上下文：container 逐层压栈，switch 的 compareTo
// 可能引用上级字段（"../x" 形态）。
type scope struct {
	values   map[string]any
	parent   *scope
	bitflags map[string]*Bitflags
}

func (s *scope) get(path string) (any, bool) {
	for strings.HasPrefix(path, "../") {
		if s == nil || s.parent == nil {
			return nil, false
		}
		s = s.parent
		path = path[3:]
	}
	if s == nil {
		return nil, false
	}
	parts := strings.Split(path, "/")
	if len(parts) == 2 && s.bitflags != nil {
		if bf, ok := s.bitflags[parts[0]]; ok {
			if bit, ok := bf.Mappings[parts[1]]; ok {
				if mask, ok := toUint64(s.values[parts[0]]); ok {
					return (mask>>uint(bit))&1 == 1, true
				}
			}
		}
	}
	v, ok := s.values[parts[0]]
	if !ok {
		return nil, false
	}
	for _, part := range parts[1:] {
		switch m := v.(type) {
		case map[string]any:
			v, ok = m[part]
		case map[string]bool:
			v, ok = m[part]
		default:
			return nil, false
		}
		if !ok {
			return nil, false
		}
	}
	return v, true
}

func toUint64(v any) (uint64, bool) {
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
	case byte:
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

func resolveBitflags(reg *Registry, ty Type) *Bitflags {
	for depth := 0; depth < 4; depth++ {
		switch t := ty.(type) {
		case *Bitflags:
			return t
		case Native:
			// 原生标量由 readNative 和 writeNative 直接处理，不会解析到命名位集。
			switch t {
			case "bool", "i8", "u8", "i16", "u16", "i32", "u32", "i64", "u64", "f32", "f64", "varint", "varlong", "varmint", "string", "pstring", "UUID":
				return nil
			}
			next, ok := reg.Lookup(string(t))
			if !ok {
				return nil
			}
			ty = next
		default:
			return nil
		}
	}
	return nil
}

// 原生类型集合（minecraft-data natives）。
var natives = map[string]bool{
	"bool": true, "i8": true, "u8": true, "i16": true, "u16": true,
	"i32": true, "u32": true, "i64": true, "u64": true,
	"f32": true, "f64": true,
	"varint": true, "varlong": true, "varmint": true,
	"string": true, "pstring": true, "buffer": true, "restBuffer": true,
	"UUID": true, "nbt": true, "compressedNbt": true, "anonymousNbt": true, "anonOptionalNbt": true, "optionalNbt": true, "void": true,
	"bitflags": true, "entityDelta": true, "entityDeltaV2": true,
	"lpVec3": true, "nullableVarInt": true, "slot": false, // slot 在各版本定义为命名类型而非原生
}

// IsNative 判断名字是否原生类型。
func IsNative(name string) bool { return natives[name] }

// Read 按类型从流中解释读取一个动态值。
func Read(reg *Registry, ty Type, r *wire.Reader, sc *scope) (any, error) {
	switch t := ty.(type) {
	case Native:
		return readNative(reg, string(t), r, sc)
	case *Container:
		return readContainer(reg, t, r, sc)
	case *Array:
		return readArray(reg, t, r, sc)
	case *Switch:
		return readSwitch(reg, t, r, sc)
	case *Option:
		present := r.Bool()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if !present {
			return nil, nil
		}
		v, err := Read(reg, t.Type, r, sc)
		// 外层已声明存在时，必需的匿名标签不能再是 TAG_End，否则显示组件
		// 损坏会与未发送组件混淆，导致上层错误地显示原始聊天。
		if err == nil && v == nil && t.Type == Native("anonymousNbt") {
			return nil, nbt.ErrInvalidTag
		}
		return v, err
	case *Buffer:
		return readBuffer(reg, t, r, sc)
	case *Bitfield:
		return readBitfield(reg, t, r, sc)
	case *Bitflags:
		// 读侧返回底层整数掩码——标志名语义由调用方按位序解释，
		// 与写侧整数形态往返一致（幂等性测试依赖此对称）
		return Read(reg, t.Type, r, sc)
	case *Mapper:
		raw, err := Read(reg, t.Type, r, sc)
		if err != nil {
			return nil, err
		}
		if mapped, ok := t.lookupValue(raw); ok {
			return mapped, nil
		}
		return raw, nil // 未映射原样返回（新版本未知枚举兼容）
	case *Count:
		// 读取时按普通类型读——语义校验在写入侧
		return Read(reg, t.Type, r, sc)
	case *EntityMetadataLoop:
		return readMetadataLoop(reg, t, r, sc)
	case *TopBitSetTerminatedArray:
		return readTopBitArray(reg, t, r, sc)
	case *RegistryEntryHolder:
		return readEntryHolder(reg, t, r, sc)
	case *RegistryEntryHolderSet:
		return readEntryHolderSet(reg, t, r, sc)
	case *Pstring:
		return r.String(32767), r.Err()
	case *Void:
		return nil, nil
	case *TypeApply:
		// 参数化应用：解释期把形参绑定进作用域再求值目标类型
		resolved, err := resolveApply(reg, t)
		if err != nil {
			return nil, err
		}
		return Read(reg, resolved, r, sc)
	case *ErrorOr:
		return Read(reg, t.Type, r, sc)
	}
	return nil, fmt.Errorf("未支持的类型节点 %T", ty)
}

func readNative(reg *Registry, name string, r *wire.Reader, sc *scope) (any, error) {
	switch name {
	case "bool":
		return r.Bool(), r.Err()
	case "i8":
		return int8(r.Byte()), r.Err()
	case "u8":
		return r.Byte(), r.Err()
	case "i16":
		return r.Int16(), r.Err()
	case "u16":
		return r.Uint16(), r.Err()
	case "i32":
		return r.Int32(), r.Err()
	case "u32":
		return uint32(r.Int32()), r.Err()
	case "i64":
		return r.Int64(), r.Err()
	case "u64":
		return uint64(r.Int64()), r.Err()
	case "f32":
		return r.Float32(), r.Err()
	case "f64":
		return r.Float64(), r.Err()
	case "varint", "varmint":
		return r.VarInt(), r.Err()
	case "varlong":
		return r.VarLong(), r.Err()
	case "string", "pstring":
		return r.String(32767), r.Err()
	case "UUID":
		b := r.Bytes(16)
		if r.Err() != nil {
			return nil, r.Err()
		}
		var u [16]byte
		copy(u[:], b)
		return u, nil
	case "restBuffer":
		return r.Rest(), r.Err()
	case "buffer":
		return r.Rest(), r.Err() // 裸 buffer 无计数语义时读完（计数形态走 Buffer 构造子）
	case "compressedNbt":
		return nbt.ReadCompressed(r), r.Err()
	case "nullableVarInt":
		v := r.VarInt()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if v == 0 {
			return nil, nil
		}
		if v < 0 {
			return nil, fmt.Errorf("nullableVarInt 为负数: %d", v)
		}
		return v - 1, nil
	case "entityDelta", "entityDeltaV2":
		return readEntityDelta(r, name == "entityDeltaV2")
	case "nbt", "optionalNbt", "anonymousNbt", "anonOptionalNbt":
		v := nbt.ReadTagged(r, name == "nbt" || name == "optionalNbt")
		return v, r.Err()
	case "lpVec3":
		// 1.21.9+ 量化速度向量（spawn_entity velocity）：
		// 首字节含 scale 低 2 位与续位标记，48 位打包三分量，
		// 大 scale 时续 varint。零向量特判单字节 0。
		a := r.Byte()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if a == 0 {
			return map[string]any{"x": 0.0, "y": 0.0, "z": 0.0}, nil
		}
		b := r.Byte()
		c := uint32(r.Int32())
		if r.Err() != nil {
			return nil, r.Err()
		}
		// 与 LpVec3.read 一致：无符号拼接，避免把高位当负号。
		packed := uint64(c)<<16 | uint64(b)<<8 | uint64(a)
		scale := uint64(a & 3)
		if a&4 == 4 {
			vi := uint32(r.VarInt())
			if r.Err() != nil {
				return nil, r.Err()
			}
			scale |= uint64(vi) << 2
		}
		const maxQ = 32766.0
		unpack := func(shift uint) float64 {
			q := (packed >> shift) & 0x7fff
			if q > 32766 {
				q = 32766
			}
			return (float64(q)*2.0)/maxQ - 1.0
		}
		fs := float64(scale)
		return map[string]any{
			"x": unpack(3) * fs,
			"y": unpack(18) * fs,
			"z": unpack(33) * fs,
		}, nil
	case "void":
		return nil, nil
	}
	// 命名引用
	if t, ok := reg.Lookup(name); ok {
		return Read(reg, t, r, sc)
	}
	return nil, fmt.Errorf("未知类型: %s", name)
}

// readEntityDelta 解码 26.3+ 的实体相对位移。properties 的最低位是 onGround，
// 其余位是 step 数量。step 数为零时使用单组三个 short 的线性布局，
// 大于零时每个 step 先写 tick 偏移，再写三个 short。26.4 的 V2 在 stepped
// 布局前额外带 startImmediately 标志。
func readEntityDelta(r *wire.Reader, v2 bool) (any, error) {
	properties := r.VarInt()
	if r.Err() != nil {
		return nil, r.Err()
	}
	if properties < 0 {
		r.Fail(fmt.Errorf("entityDelta properties 为负数: %d", properties))
		return nil, r.Err()
	}
	stepCount := int(properties >> 1)
	out := map[string]any{"onGround": properties&1 != 0}
	if stepCount == 0 {
		out["steps"] = []any{map[string]any{
			"dX": r.Int16(), "dY": r.Int16(), "dZ": r.Int16(), "ticks": int32(0),
		}}
		if err := r.Err(); err != nil {
			return nil, err
		}
		return out, nil
	}
	if v2 {
		out["startImmediately"] = r.Bool()
		if err := r.Err(); err != nil {
			return nil, err
		}
	}
	// 每一步至少有一个 VarInt 和三个 short，分配前先校验包体。
	if stepCount > r.Remaining()/7 {
		r.Fail(fmt.Errorf("entityDelta 步数与包长不符: %d", stepCount))
		return nil, r.Err()
	}
	out["stepped"] = true
	steps := make([]any, 0, stepCount)
	for i := 0; i < stepCount; i++ {
		ticks := r.VarInt()
		step := map[string]any{"ticks": ticks, "dX": r.Int16(), "dY": r.Int16(), "dZ": r.Int16()}
		if err := r.Err(); err != nil {
			return nil, fmt.Errorf("entityDelta step %d: %w", i, err)
		}
		steps = append(steps, step)
	}
	out["steps"] = steps
	return out, nil
}

func writeEntityDelta(w *wire.Writer, value any, v2 bool) error {
	m, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("entityDelta 需要 map[string]any")
	}
	onGround, _ := m["onGround"].(bool)
	steps, ok := m["steps"].([]any)
	if !ok || len(steps) == 0 {
		return fmt.Errorf("entityDelta 需要非空 steps")
	}
	if len(steps) > math.MaxInt32>>1 {
		return fmt.Errorf("entityDelta 步数溢出")
	}
	stepped, _ := m["stepped"].(bool)
	_, hasStart := m["startImmediately"]
	linear := !stepped && !(v2 && hasStart) && len(steps) == 1 && toInt64(stepValue(steps[0], "ticks")) == 0
	stepCount := 0
	if !linear {
		stepCount = len(steps)
	}
	properties := int32(stepCount << 1)
	if onGround {
		properties |= 1
	}
	w.VarInt(properties)
	if !linear && v2 {
		startImmediately, _ := m["startImmediately"].(bool)
		w.Bool(startImmediately)
	}
	for i, raw := range steps {
		if !linear {
			ticks, ok := mapperInt64(stepValue(raw, "ticks"))
			if !ok || ticks < math.MinInt32 || ticks > math.MaxInt32 {
				return fmt.Errorf("entityDelta 第 %d 步 ticks 非法", i)
			}
			w.VarInt(int32(ticks))
		}
		for _, key := range [...]string{"dX", "dY", "dZ"} {
			n, ok := mapperInt64(stepValue(raw, key))
			if !ok || n < math.MinInt16 || n > math.MaxInt16 {
				return fmt.Errorf("entityDelta 第 %d 步 %s 非法", i, key)
			}
			w.Int16(int16(n))
		}
	}
	return nil
}

func stepValue(raw any, key string) any {
	if m, ok := raw.(map[string]any); ok {
		return m[key]
	}
	return nil
}

func readContainer(reg *Registry, c *Container, r *wire.Reader, parent *scope) (any, error) {
	out := map[string]any{}
	sc := &scope{values: out, parent: parent}
	for _, f := range c.Fields {
		v, err := Read(reg, f.Type, r, sc)
		if err != nil {
			return nil, fmt.Errorf("container 字段 %s: %w", f.Name, err)
		}
		if f.Anon {
			// 匿名字段：内容提升到父级
			if m, ok := v.(map[string]any); ok {
				for k, item := range m {
					out[k] = item
				}
			}
			continue
		}
		out[f.Name] = v
		if bf := resolveBitflags(reg, f.Type); bf != nil {
			if sc.bitflags == nil {
				sc.bitflags = map[string]*Bitflags{}
			}
			sc.bitflags[f.Name] = bf
		}
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	return out, nil
}

func readArray(reg *Registry, a *Array, r *wire.Reader, sc *scope) (any, error) {
	var count int64
	switch {
	case a.Count > 0:
		count = a.Count
	case a.CountType != nil:
		v, err := Read(reg, a.CountType, r, sc)
		if err != nil {
			return nil, err
		}
		count = toInt64(v)
	case a.CountExpr != "":
		// 字段引用形态：从作用域取已读字段值
		if v, ok := sc.get(a.CountExpr); ok {
			count = toInt64(v)
		}
	}
	if count < 0 {
		return nil, wire.ErrNegativeLength
	}
	// 聊天签名历史和过滤掩码等计数来自对端。截断的包不能仅凭计数预分配整张表。
	out := make([]any, 0, min(count, 1024))
	for i := int64(0); i < count; i++ {
		v, err := Read(reg, a.Type, r, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func readSwitch(reg *Registry, sw *Switch, r *wire.Reader, sc *scope) (any, error) {
	cv, ok := sc.get(sw.CompareTo)
	if !ok {
		return nil, fmt.Errorf("switch 判别字段 %s 不在作用域", sw.CompareTo)
	}
	key := switchKey(cv)
	branch, ok := sw.Fields[key]
	if !ok {
		if sw.Default == nil {
			// 无默认且无匹配：读 void（零字节）——minecraft-data 同语义
			return nil, nil
		}
		branch = sw.Default
	}
	return Read(reg, branch, r, sc)
}

func switchKey(v any) string {
	switch x := v.(type) {
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case byte:
		return strconv.FormatUint(uint64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return x
	}
	return fmt.Sprintf("%v", v)
}

func readBuffer(reg *Registry, b *Buffer, r *wire.Reader, sc *scope) (any, error) {
	var count int64
	switch {
	case b.Count > 0:
		count = b.Count
	case b.CountType != nil:
		v, err := Read(reg, b.CountType, r, sc)
		if err != nil {
			return nil, err
		}
		count = toInt64(v)
	case b.CountExpr != "":
		v, ok := sc.get(b.CountExpr)
		if !ok {
			return nil, fmt.Errorf("buffer 长度引用字段 %s 不在作用域", b.CountExpr)
		}
		count = toInt64(v)
	default:
		return r.Rest(), r.Err()
	}
	if count < 0 {
		return nil, wire.ErrNegativeLength
	}
	out := r.Bytes(int(count))
	return out, r.Err()
}

func readBitfield(reg *Registry, bf *Bitfield, r *wire.Reader, sc *scope) (any, error) {
	total := 0
	for _, e := range bf.Entries {
		total += e.Size
	}
	bytes := (total + 7) / 8
	raw := r.Bytes(bytes)
	if r.Err() != nil {
		return nil, r.Err()
	}
	// 协议位段为大端序打包：首字段占高位
	var acc uint64
	for _, b := range raw {
		acc = (acc << 8) | uint64(b)
	}
	out := map[string]any{}
	shift := uint(total)
	for _, e := range bf.Entries {
		shift -= uint(e.Size)
		mask := uint64((1 << uint(e.Size)) - 1)
		v := (acc >> shift) & mask
		if e.Signed && e.Size < 64 {
			signBit := uint64(1) << uint(e.Size-1)
			if v&signBit != 0 {
				out[e.Name] = int64(v) - int64(1<<uint(e.Size))
				continue
			}
			out[e.Name] = int64(v)
			continue
		}
		out[e.Name] = v
	}
	return out, nil
}

func readMetadataLoop(reg *Registry, em *EntityMetadataLoop, r *wire.Reader, sc *scope) (any, error) {
	out := []any{}
	for {
		if r.Err() != nil {
			return nil, r.Err()
		}
		if r.Remaining() == 0 {
			return nil, wire.ErrBufferUnderflow
		}
		// 哨兵是元数据条目的首字节（255），不存在独立条目体；
		// 先判哨兵再读整条，否则容器型条目会越界吞掉后续包。
		if int64(r.PeekByte()) == em.EndVal {
			r.Byte()
			return out, nil
		}
		v, err := Read(reg, em.Type, r, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

// 装备槽编号的最高位表示后面还有装备，不是 VarInt 长度前缀。
func readTopBitArray(reg *Registry, ta *TopBitSetTerminatedArray, r *wire.Reader, sc *scope) (any, error) {
	c, ok := ta.Buffer.(*Container)
	if !ok || len(c.Fields) < 2 || c.Fields[0].Type != Native("i8") {
		return nil, fmt.Errorf("无效的装备项布局")
	}
	var items []any
	for {
		header := r.PeekByte()
		if r.Err() != nil {
			return nil, r.Err()
		}
		item, err := readContainer(reg, c, r, sc)
		if err != nil {
			return nil, err
		}
		item.(map[string]any)[c.Fields[0].Name] = int8(header & 127)
		items = append(items, item)
		if header&128 == 0 {
			return items, nil
		}
	}
}

func writeTopBitArray(reg *Registry, ta *TopBitSetTerminatedArray, v any, w *wire.Writer, sc *scope) error {
	c, ok := ta.Buffer.(*Container)
	items, _ := v.([]any)
	if !ok || len(c.Fields) < 2 || c.Fields[0].Type != Native("i8") || len(items) == 0 {
		return fmt.Errorf("无效的装备数组")
	}
	for i, raw := range items {
		item, _ := raw.(map[string]any)
		slot, ok := mapperInt64(item[c.Fields[0].Name])
		if !ok || slot < 0 || slot > 127 {
			return fmt.Errorf("装备项 %d 槽位错误", i)
		}
		if i+1 < len(items) {
			slot |= 128
		}
		w.Byte(byte(slot))
		body := Container{Fields: c.Fields[1:]}
		if err := writeContainer(reg, &body, item, w, sc); err != nil {
			return err
		}
	}
	return nil
}

func readEntryHolder(reg *Registry, rh *RegistryEntryHolder, r *wire.Reader, sc *scope) (any, error) {
	id := r.VarInt()
	if r.Err() != nil {
		return nil, r.Err()
	}
	if id < 0 {
		return nil, fmt.Errorf("注册表引用编号无效")
	}
	if id != 0 {
		return map[string]any{"id": id - 1}, nil // 协议语义：0=内联，否则 id-1
	}
	if rh.Coder == nil {
		return nil, fmt.Errorf("registryEntryHolder 缺 coder 却收到内联数据")
	}
	v, err := Read(reg, rh.Coder, r, sc)
	if err != nil {
		return nil, err
	}
	return map[string]any{"inline": v}, nil
}

func readEntryHolderSet(reg *Registry, rs *RegistryEntryHolderSet, r *wire.Reader, sc *scope) (any, error) {
	prefix := r.VarInt()
	if r.Err() != nil {
		return nil, r.Err()
	}
	if prefix < 0 {
		return nil, wire.ErrNegativeLength
	}
	if prefix == 0 {
		name, err := Read(reg, rs.Base, r, sc)
		if err != nil {
			return nil, err
		}
		if s, ok := name.(string); !ok || s == "" {
			return nil, fmt.Errorf("注册表集合标签名无效")
		}
		return map[string]any{"name": name}, nil
	}
	// 与单个注册表引用不同，这里的正前缀编码列表长度，不是某一项的编号。
	n := prefix - 1
	if int(n) > r.Remaining() {
		return nil, wire.ErrBufferUnderflow
	}
	ids := make([]any, 0, min(int64(n), 1024))
	for i := int32(0); i < n; i++ {
		id := r.VarInt()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if id < 0 {
			return nil, fmt.Errorf("注册表集合编号无效")
		}
		ids = append(ids, id)
	}
	return map[string]any{"ids": ids}, nil
}

func writeEntryHolderSet(reg *Registry, rs *RegistryEntryHolderSet, v any, w *wire.Writer, sc *scope) error {
	set, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("注册表集合格式无效")
	}
	name, tag := set["name"]
	list, explicit := set["ids"]
	if tag == explicit {
		return fmt.Errorf("注册表集合需要标签名或编号列表")
	}
	if tag {
		if s, ok := name.(string); !ok || s == "" {
			return fmt.Errorf("注册表集合标签名无效")
		}
		w.VarInt(0)
		return Write(reg, rs.Base, name, w, sc)
	}
	ids, ok := list.([]any)
	if !ok || len(ids) >= 1<<31-1 {
		return fmt.Errorf("注册表集合长度无效")
	}
	w.VarInt(int32(len(ids) + 1))
	for _, raw := range ids {
		id, ok := mapperInt64(raw)
		if !ok || id < 0 || id > 1<<31-1 {
			return fmt.Errorf("注册表集合编号无效")
		}
		w.VarInt(int32(id))
	}
	return nil
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int32:
		return int64(x)
	case int64:
		return x
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case byte:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		return int64(x)
	case int:
		return int64(x)
	}
	return 0
}

func max(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// Write 把动态值按类型编码写入流。
func Write(reg *Registry, ty Type, v any, w *wire.Writer, sc *scope) error {
	switch t := ty.(type) {
	case Native:
		return writeNative(reg, string(t), v, w, sc)
	case *Container:
		return writeContainer(reg, t, v, w, sc)
	case *Array:
		return writeArray(reg, t, v, w, sc)
	case *TopBitSetTerminatedArray:
		return writeTopBitArray(reg, t, v, w, sc)
	case *RegistryEntryHolderSet:
		return writeEntryHolderSet(reg, t, v, w, sc)
	case *RegistryEntryHolder:
		fields, _ := v.(map[string]any)
		id, byID := fields["id"]
		value, inline := fields["inline"]
		if byID == inline {
			return fmt.Errorf("注册表引用必须且只能包含一种表示")
		}
		if inline {
			if t.Coder == nil {
				return fmt.Errorf("注册表引用缺少内联类型")
			}
			w.VarInt(0)
			return Write(reg, t.Coder, value, w, sc)
		}
		n, ok := mapperInt64(id)
		if !ok || n < 0 || n >= math.MaxInt32 {
			return fmt.Errorf("注册表引用编号无效")
		}
		w.VarInt(int32(n) + 1)
		return nil
	case *Switch:
		return writeSwitch(reg, t, v, w, sc)
	case *Option:
		if v == nil {
			w.Bool(false)
			return nil
		}
		w.Bool(true)
		return Write(reg, t.Type, v, w, sc)
	case *Buffer:
		return writeBuffer(reg, t, v, w, sc)
	case *Bitfield:
		return writeBitfield(reg, t, v, w)
	case *Bitflags:
		// 值形态：整数掩码，或 map[标志名]bool/数值 按位序合成掩码
		if isBitflagsMap(v) {
			var mask uint64
			for flag, bit := range t.Mappings {
				if bit < 0 || bit >= 64 {
					return fmt.Errorf("bitflags 位下标越界: %s=%d", flag, bit)
				}
				if on, ok := bitflagBool(v, flag); ok && on {
					mask |= 1 << uint(bit)
				}
			}
			return writeScalar(reg, t.Type, mask, w, sc)
		}
		return writeScalar(reg, t.Type, v, w, sc)
	case *Mapper:
		// 反映射：语义名 -> 底层值
		if s, ok := v.(string); ok {
			if raw, ok := t.lookupName(s); ok {
				return Write(reg, t.Type, raw, w, sc)
			}
			// 语义名在当前协议不存在时必须显式失败：落到下层整数编码会
			// 被 toInt64 静默写成 0，造成跨版本动作被悄悄替换。
			return fmt.Errorf("mapper 未识别语义值 %q", s)
		}
		// 原始数值形态仍允许透传，供调用方按当前 schema 使用未映射值。
		return Write(reg, t.Type, v, w, sc)
	case *Count:
		// 写入时从 countFor 目标数组长度推导
		target, ok := sc.get(t.CountFor)
		if !ok {
			return fmt.Errorf("count 引用字段 %s 不在作用域", t.CountFor)
		}
		if arr, ok := target.([]any); ok {
			return writeScalar(reg, t.Type, int32(len(arr)), w, sc)
		}
		return writeScalar(reg, t.Type, target, w, sc)
	case *EntityMetadataLoop:
		arr, _ := v.([]any)
		for _, item := range arr {
			if err := Write(reg, t.Type, item, w, sc); err != nil {
				return err
			}
		}
		if t.EndVal < 0 || t.EndVal > 255 {
			return fmt.Errorf("metadata loop 哨兵超出字节范围: %d", t.EndVal)
		}
		w.Byte(byte(t.EndVal))
		return nil
	case *Pstring:
		str, _ := v.(string)
		w.StringBounded(str, 32767)
		return w.Err()
	case *Void:
		return nil
	case *TypeApply:
		resolved, err := resolveApply(reg, t)
		if err != nil {
			return err
		}
		return Write(reg, resolved, v, w, sc)
	case *ErrorOr:
		return Write(reg, t.Type, v, w, sc)
	}
	return fmt.Errorf("未支持的类型节点 %T", ty)
}

func isBitflagsMap(v any) bool {
	switch v.(type) {
	case map[string]any, map[string]bool:
		return true
	}
	return false
}

func bitflagBool(v any, flag string) (bool, bool) {
	switch m := v.(type) {
	case map[string]any:
		raw, ok := m[flag]
		if !ok {
			return false, false
		}
		if b, ok := raw.(bool); ok {
			return b, true
		}
		return toInt64(raw) != 0, true
	case map[string]bool:
		b, ok := m[flag]
		return b, ok
	}
	return false, false
}

func writeScalar(reg *Registry, ty Type, v any, w *wire.Writer, sc *scope) error {
	return Write(reg, ty, v, w, sc)
}

// parseMapperKey 兼容 minecraft-data 两种键形态：十六进制前缀（包 id）
// 与十进制（动作/状态枚举）。无前缀时按十进制解释，避免 "10" 误作 16。
func parseMapperKey(key string) (int32, error) {
	if strings.HasPrefix(key, "0x") || strings.HasPrefix(key, "0X") {
		n, err := strconv.ParseInt(key[2:], 16, 32)
		return int32(n), err
	}
	n, err := strconv.ParseInt(key, 10, 32)
	return int32(n), err
}

func buildMapperIndex(m *Mapper) {
	m.byValue = make(map[int32]string, len(m.Mappings))
	m.byName = make(map[string]int32, len(m.Mappings))
	for key, semantic := range m.Mappings {
		value, err := parseMapperKey(key)
		if err != nil {
			continue
		}
		m.byValue[value] = semantic
		if previous, exists := m.byName[semantic]; !exists || value < previous {
			m.byName[semantic] = value
		}
	}
}

func (m *Mapper) lookupValue(v any) (string, bool) {
	value, ok := mapperInt64(v)
	if !ok {
		return "", false
	}
	if m.byValue == nil {
		buildMapperIndex(m)
	}
	mapped, ok := m.byValue[int32(value)]
	return mapped, ok
}

func (m *Mapper) lookupName(s string) (int32, bool) {
	if m.byName == nil {
		buildMapperIndex(m)
	}
	value, ok := m.byName[s]
	return value, ok
}

func mapperInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	}
	return 0, false
}

func writeNative(reg *Registry, name string, v any, w *wire.Writer, sc *scope) error {
	switch name {
	case "bool":
		b, _ := v.(bool)
		w.Bool(b)
	case "i8":
		w.Byte(byte(toInt64(v)))
	case "u8":
		w.Byte(byte(toInt64(v)))
	case "i16":
		w.Int16(int16(toInt64(v)))
	case "u16":
		w.Uint16(uint16(toInt64(v)))
	case "i32":
		w.Int32(int32(toInt64(v)))
	case "u32":
		w.Int32(int32(toInt64(v)))
	case "i64":
		w.Int64(toInt64(v))
	case "u64":
		w.Int64(int64(toInt64(v)))
	case "f32":
		if f, ok := v.(float32); ok {
			w.Float32(f)
		} else if f64, ok := v.(float64); ok {
			w.Float32(float32(f64))
		}
	case "f64":
		if f, ok := v.(float64); ok {
			w.Float64(f)
		} else if f32, ok := v.(float32); ok {
			w.Float64(float64(f32))
		}
	case "varint", "varmint":
		w.VarInt(int32(toInt64(v)))
	case "varlong":
		w.VarLong(toInt64(v))
	case "string", "pstring":
		s, _ := v.(string)
		w.StringBounded(s, 32767)
		return w.Err()
	case "UUID":
		if u, ok := v.([16]byte); ok {
			w.Write(u[:])
		}
	case "lpVec3":
		// 读侧的逆变换：量化打包+scale 续位编码
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("lpVec3 需要 map{x,y,z}，实得 %T", v)
		}
		num := func(key string) float64 {
			switch t := m[key].(type) {
			case float64:
				return t
			case float32:
				return float64(t)
			case int:
				return float64(t)
			case int64:
				return float64(t)
			}
			return 0
		}
		const absMin = 3.051944088384301e-5
		const absMax = 1.7179869183e10
		const maxQ = 32766.0
		san := func(f float64) float64 {
			if math.IsNaN(f) {
				return 0
			}
			return math.Max(-absMax, math.Min(f, absMax))
		}
		x, y, z := san(num("x")), san(num("y")), san(num("z"))
		maxv := math.Max(math.Abs(x), math.Max(math.Abs(y), math.Abs(z)))
		if maxv < absMin {
			w.Byte(0)
			return nil
		}
		scale := uint64(math.Ceil(maxv))
		needsCont := scale > 3
		markers := scale
		if needsCont {
			markers = (scale & 3) | 4
		}
		fs := float64(scale)
		pack := func(f float64) uint64 {
			return uint64(math.Round(((f/fs)*0.5 + 0.5) * maxQ))
		}
		packed := markers | pack(x)<<3 | pack(y)<<18 | pack(z)<<33
		w.Byte(byte(packed))
		w.Byte(byte(packed >> 8))
		w.Int32(int32(uint32(packed >> 16)))
		if needsCont {
			w.VarInt(int32(uint32(scale >> 2)))
		}
	case "restBuffer", "buffer":
		if b, ok := v.([]byte); ok {
			w.Write(b)
		}
	case "compressedNbt":
		return nbt.WriteCompressed(w, v)
	case "nullableVarInt":
		if v == nil {
			w.VarInt(0)
			return nil
		}
		value, ok := mapperInt64(v)
		if !ok || value < 0 || value >= math.MaxInt32 {
			return fmt.Errorf("nullableVarInt 超出无符号范围: %d", value)
		}
		w.VarInt(int32(value + 1))
		return nil
	case "entityDelta", "entityDeltaV2":
		return writeEntityDelta(w, v, name == "entityDeltaV2")
	case "nbt", "optionalNbt", "anonymousNbt", "anonOptionalNbt":
		return nbt.WriteTagged(w, v, name == "nbt" || name == "optionalNbt")
	case "void":
		// 零字节
	default:
		if t, ok := reg.Lookup(name); ok {
			return Write(reg, t, v, w, sc)
		}
		return fmt.Errorf("未知类型: %s", name)
	}
	return nil
}

func writeContainer(reg *Registry, c *Container, v any, w *wire.Writer, parent *scope) error {
	m, _ := v.(map[string]any)
	sc := &scope{values: m, parent: parent}
	for _, f := range c.Fields {
		fv := m[f.Name]
		if f.Anon {
			// 匿名字段值就是父 map 本身（字段提升）
			fv = m
		}
		if err := Write(reg, f.Type, fv, w, sc); err != nil {
			return fmt.Errorf("container 字段 %s: %w", f.Name, err)
		}
		if bf := resolveBitflags(reg, f.Type); bf != nil {
			if sc.bitflags == nil {
				sc.bitflags = map[string]*Bitflags{}
			}
			sc.bitflags[f.Name] = bf
		}
	}
	return nil
}

func writeArray(reg *Registry, a *Array, v any, w *wire.Writer, sc *scope) error {
	arr, _ := v.([]any)
	if a.CountType != nil {
		if err := writeScalar(reg, a.CountType, int32(len(arr)), w, sc); err != nil {
			return err
		}
	}
	for _, item := range arr {
		if err := Write(reg, a.Type, item, w, sc); err != nil {
			return err
		}
	}
	return nil
}

func writeSwitch(reg *Registry, sw *Switch, v any, w *wire.Writer, sc *scope) error {
	cv, ok := sc.get(sw.CompareTo)
	if !ok {
		return fmt.Errorf("switch 判别字段 %s 不在作用域", sw.CompareTo)
	}
	key := switchKey(cv)
	branch, ok := sw.Fields[key]
	if !ok {
		if sw.Default == nil {
			return nil
		}
		branch = sw.Default
	}
	return Write(reg, branch, v, w, sc)
}

func writeBuffer(reg *Registry, b *Buffer, v any, w *wire.Writer, sc *scope) error {
	buf, _ := v.([]byte)
	if b.CountType != nil {
		if err := writeScalar(reg, b.CountType, int32(len(buf)), w, sc); err != nil {
			return err
		}
	}
	w.Write(buf)
	return nil
}

func writeBitfield(reg *Registry, bf *Bitfield, v any, w *wire.Writer) error {
	m, _ := v.(map[string]any)
	total := 0
	for _, e := range bf.Entries {
		total += e.Size
	}
	var acc uint64
	for _, e := range bf.Entries {
		val := uint64(0)
		if fv, ok := m[e.Name]; ok {
			val = uint64(toInt64(fv)) & uint64((1<<uint(e.Size))-1)
		}
		acc = (acc << uint(e.Size)) | val
	}
	bytes := (total + 7) / 8
	out := make([]byte, bytes)
	for i := bytes - 1; i >= 0; i-- {
		out[i] = byte(acc)
		acc >>= 8
	}
	w.Write(out)
	return nil
}

// resolveApply 展开参数化类型应用：查注册表取目标定义，
// 浅层替换 compareTo 形参。深层参数化的完整求值（嵌套形参传播）
// 是已知边界，首版覆盖 particleData 这类单参数形态。
func resolveApply(reg *Registry, ta *TypeApply) (Type, error) {
	target, ok := reg.Lookup(ta.Name)
	if !ok {
		return nil, fmt.Errorf("参数化类型 %s 未注册", ta.Name)
	}
	// 目标本身是 switch 且 compareTo 为形参引用时，用实参替换
	if sw, ok := target.(*Switch); ok {
		if raw, ok := ta.Args["compareTo"]; ok {
			var lit string
			if err := json.Unmarshal(raw, &lit); err == nil {
				cp := *sw
				cp.CompareTo = lit
				return &cp, nil
			}
		}
	}
	return target, nil
}

// ReadLenient 宽容解码：container 逐字段解码，首个失败字段截断返回
// 已解出的部分值——感知层（实体追踪等）语义：位置等前缀字段有效即有用，
// 尾部 exotic 类型缺口（如 1.21.2+ lpVec3 原生打包类型）不得拖垮整包。
// 仅 container 顶层宽容；嵌套结构内部失败仍截断于该嵌套层。
// 返回值：部分字段表 + nil（有截断时 error 为非 nil 但 vals 仍有效——
// 调用方按 vals 优先、err 仅作诊断使用）。
func ReadLenient(reg *Registry, ty Type, r *wire.Reader) (any, error) {
	cont, ok := ty.(*Container)
	if !ok {
		return Read(reg, ty, r, nil)
	}
	out := map[string]any{}
	sc := &scope{values: out}
	var firstErr error
	for _, f := range cont.Fields {
		val, err := Read(reg, f.Type, r, sc)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("字段 %s: %w", f.Name, err)
			}
			break
		}
		if f.Anon {
			if fields, ok := val.(map[string]any); ok {
				for key, field := range fields {
					out[key] = field
				}
			}
		} else {
			out[f.Name] = val
		}
		if bf := resolveBitflags(reg, f.Type); bf != nil {
			if sc.bitflags == nil {
				sc.bitflags = map[string]*Bitflags{}
			}
			sc.bitflags[f.Name] = bf
		}
	}
	return out, firstErr
}
