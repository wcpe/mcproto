package schema

import (
	"math"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
)

// Registry 类型注册表：一份 protocol.json 全部命名类型的解析结果。
// 解释执行时按名字查表解析 Native 引用——查表在装载期一次性完成，
// 热路径不重复解析字符串（禁绕路规则的落地）。
type Registry struct {
	types map[string]Type
	// dirTypes[state][dir][name] 方向作用域类型——同名包双向并存的关键
	// （如 position 在 clientbound 是传送同步、serverbound 是移动上报，布局完全不同）。
	dirTypes map[string]map[string]map[string]Type
	// packets[state][direction] = 包 id → minecraft-data 语义包名。
	// 装载期从各状态方向的 packet mapper 提取——版本无关会话层的地基。
	packets map[string]map[string]map[int32]string
}

// PacketID 按状态/方向/语义名反查包 id。
func (r *Registry) PacketID(state, dir, name string) (int32, bool) {
	ids, ok := r.packets[state][dir]
	if !ok {
		return 0, false
	}
	for id, n := range ids {
		if n == name {
			return id, true
		}
	}
	return 0, false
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
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("protocol.json 解析失败: %w", err)
	}
	reg := &Registry{types: map[string]Type{}, dirTypes: map[string]map[string]map[string]Type{}}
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
						}
						reg.packets[se.name][de.name] = ids
					}
				}
			}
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
			var id int64
			if _, err := fmt.Sscanf(hexID, "0x%x", &id); err != nil {
				if v, err2 := strconv.ParseInt(hexID, 0, 32); err2 == nil {
					id = v
				} else {
					continue
				}
			}
			out[int32(id)] = name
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
	values map[string]any
	parent *scope
}

func (s *scope) get(path string) (any, bool) {
	if strings.HasPrefix(path, "../") {
		if s.parent == nil {
			return nil, false
		}
		return s.parent.get(path[3:])
	}
	v, ok := s.values[path]
	return v, ok
}

// 原生类型集合（minecraft-data natives）。
var natives = map[string]bool{
	"bool": true, "i8": true, "u8": true, "i16": true, "u16": true,
	"i32": true, "u32": true, "i64": true, "u64": true,
	"f32": true, "f64": true,
	"varint": true, "varlong": true, "varmint": true,
	"string": true, "pstring": true, "buffer": true, "restBuffer": true,
	"UUID": true, "nbt": true, "optionalNbt": true, "void": true,
	"bitflags": true, "slot": false, // slot 在各版本定义为命名类型而非原生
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
		return Read(reg, t.Type, r, sc)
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
		key := mapperKey(raw)
		if mapped, ok := t.Mappings[key]; ok {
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

func mapperKey(v any) string {
	switch x := v.(type) {
	case int32:
		return fmt.Sprintf("0x%02x", x)
	case int8:
		return fmt.Sprintf("0x%02x", x)
	case int64:
		return fmt.Sprintf("0x%02x", x)
	case string:
		return x
	}
	return fmt.Sprintf("%v", v)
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
	case "nbt":
		v := nbt.ReadNetworkRoot(r)
		return v, r.Err()
	case "optionalNbt":
		tag := r.Byte()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if tag == 0 {
			return nil, nil
		}
		// optionalNbt 网络形态：首字节非 0 时是完整 compound tag 头——
		// 实际协议形态为 tag+name+payload 或裸 body 依版本而异；
		// minecraft-data 语义为存在则完整 nbt。此处按回退一字节后整读处理。
		v := nbt.ReadNetworkRoot(r)
		return v, r.Err()
	case "lpVec3":
		// 1.21.2+ 量化速度向量（spawn_entity velocity）：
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
		packed := int64(c)*65536 + int64(b)<<8 + int64(a)
		scale := int64(a & 3)
		if a&4 == 4 {
			vi := r.VarInt()
			if r.Err() != nil {
				return nil, r.Err()
			}
			scale = int64(vi)*4 + scale
		}
		const maxQ = 32766.0
		unpack := func(p int64, shift uint) float64 {
			qi := int64(math.Floor(float64(p) / math.Pow(2, float64(shift)))) % 0x8000
		q := math.Min(float64(qi), maxQ)
			return (q * 2.0 / maxQ) - 1.0
		}
		fs := float64(scale)
		return map[string]any{
			"x": unpack(packed, 3) * fs,
			"y": unpack(packed, 18) * fs,
			"z": unpack(packed, 33) * fs,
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
	out := make([]any, 0, max(count, 0))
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
		v, err := Read(reg, em.Type, r, sc)
		if err != nil {
			return nil, err
		}
		iv := toInt64(v)
		if iv == em.EndVal || int64(uint8(iv)) == em.EndVal {
			return out, nil
		}
		out = append(out, v)
	}
}

func readTopBitArray(reg *Registry, ta *TopBitSetTerminatedArray, r *wire.Reader, sc *scope) (any, error) {
	out := []any{}
	for {
		// 每项 = 续位标志在最高位的 varint 长度 + 数据
		hdr := r.VarInt()
		if r.Err() != nil {
			return nil, r.Err()
		}
		more := hdr < 0 // 续位在最高位：int32 下表现为负数
		n := hdr & 0x7FFFFFFF
		if n > 0 {
			buf := r.Bytes(int(n))
			if r.Err() != nil {
				return nil, r.Err()
			}
			inner := wire.NewReader(buf)
			v, err := Read(reg, ta.Buffer, inner, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		if !more {
			return out, nil
		}
	}
}

func readEntryHolder(reg *Registry, rh *RegistryEntryHolder, r *wire.Reader, sc *scope) (any, error) {
	id := r.VarInt()
	if r.Err() != nil {
		return nil, r.Err()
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
	base := r.VarInt()
	if r.Err() != nil {
		return nil, r.Err()
	}
	if base != 0 {
		return map[string]any{"id": base - 1}, nil
	}
	n := r.VarInt()
	ids := make([]any, 0, n)
	for i := int32(0); i < n; i++ {
		ids = append(ids, r.VarInt())
	}
	return map[string]any{"ids": ids}, r.Err()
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
		// 值形态：整数掩码，或 map[标志名]bool 按位序合成掩码
		if m, ok := v.(map[string]any); ok {
			var mask int64
			for flag, bit := range t.Mappings {
				if on, _ := m[flag].(bool); on {
					mask |= 1 << uint(bit)
				}
			}
			return writeScalar(reg, t.Type, mask, w, sc)
		}
		return writeScalar(reg, t.Type, v, w, sc)
	case *Mapper:
		// 反映射：语义名 -> 底层值
		if s, ok := v.(string); ok {
			for hexKey, semantic := range t.Mappings {
				if semantic == s {
					if raw, err := parseHexKey(hexKey); err == nil {
						return Write(reg, t.Type, raw, w, sc)
					}
				}
			}
		}
		return Write(reg, t.Type, v, w, sc) // 未命中原样写（未知枚举兼容）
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
		return writeScalar(reg, t.Type, int32(t.EndVal), w, sc)
	case *Pstring:
		str, _ := v.(string)
		w.String(str)
		return nil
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

func writeScalar(reg *Registry, ty Type, v any, w *wire.Writer, sc *scope) error {
	return Write(reg, ty, v, w, sc)
}

func parseHexKey(key string) (int32, error) {
	key = strings.TrimPrefix(key, "0x")
	n, err := strconv.ParseInt(key, 16, 32)
	return int32(n), err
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
		w.String(s)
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
		scale := math.Ceil(maxv)
		needsCont := scale > 3
		var markers int64
		if needsCont {
			markers = int64(math.Mod(scale, 4)) | 4
		} else {
			markers = int64(scale)
		}
		pack := func(f float64) int64 {
			return int64(math.Round((f/scale*0.5+0.5)*maxQ))
		}
		packed := markers + pack(x)*0x8 + pack(y)*0x40000 + pack(z)*0x200000000
		w.Byte(byte(packed % 0x100))
		w.Byte(byte((packed / 0x100) % 0x100))
		w.Int32(int32((packed / 0x10000) % 0x100000000))
		if needsCont {
			w.VarInt(int32(int64(scale) / 4))
		}
	case "restBuffer", "buffer":
		if b, ok := v.([]byte); ok {
			w.Write(b)
		}
	case "nbt":
		if m, ok := v.(map[string]any); ok {
			nbt.WriteNetworkRoot(w, m)
		}
	case "optionalNbt":
		if v == nil {
			w.Byte(0)
		} else if m, ok := v.(map[string]any); ok {
			nbt.WriteNetworkRoot(w, m)
		}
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
		out[f.Name] = val
	}
	return out, firstErr
}
