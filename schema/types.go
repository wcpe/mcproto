package schema

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Type 是 schema 类型代数的统一表示：
// 原生类型是字符串（如 "varint"、"i32"）；
// 构造子是 [tag, args] 二元组（如 ["array", {"type":"u8","count":3}]）。
// 命名引用也是字符串（在类型注册表中查表）——解析时靠注册表区分原生与引用。
type Type interface{ typeNode() }

// Native 原生或引用类型的名称。
type Native string

func (Native) typeNode() {}

// Container 字段序列容器。
type Container struct {
	Fields []Field
}

func (*Container) typeNode() {}

// Field 容器单字段；Anon 标记匿名内联字段（字段内容提升到父级）。
type Field struct {
	Name string
	Type Type
	Anon bool
}

// Array 数组：count 定长 / CountType 前缀变长 / 顶层续位终止由 buffer 形态表达。
type Array struct {
	Type      Type
	Count     int64  // 固定长度；<=0 表示非定长
	CountType Type   // 长度前缀类型（如 varint）
	CountExpr string // minecraft-data 1.21.x 偶见 count 为字段引用表达式，解释期求值
}

func (*Array) typeNode() {}

// Switch 按判别字段值分派类型。
type Switch struct {
	CompareTo string
	Fields    map[string]Type
	Default   Type // 可为 nil
}

func (*Switch) typeNode() {}

// Option 可选值：bool 前缀 + 存在时跟随内容。
type Option struct {
	Type Type
}

func (*Option) typeNode() {}

// Buffer 字节缓冲：CountType 长度前缀 / restBuffer 原生收尾。
type Buffer struct {
	CountType Type
	Count     int64
	CountExpr string // 字段引用长度（如旧版 chunk dataLength）
}

func (*Buffer) typeNode() {}

// Bitfield 位段打包。
type Bitfield struct {
	Entries []BitEntry
}

func (*Bitfield) typeNode() {}

// BitEntry 位段单字段。
type BitEntry struct {
	Name   string
	Size   int
	Signed bool
}

// Mapper 值映射：按底层类型读写后映射为语义值（字符串枚举或数字）。
type Mapper struct {
	Type     Type
	Mappings map[string]string // hex/数字 -> 语义名
	byValue  map[int32]string
	byName   map[string]int32
}

func (*Mapper) typeNode() {}

// Count 计入型：写入时把目标字段的值长度写进本字段（如 metadata count）。
type Count struct {
	Type     Type
	CountFor string
}

func (*Count) typeNode() {}

// EntityMetadataLoop 实体元数据循环项，直到 endVal 哨兵。
type EntityMetadataLoop struct {
	EndVal int64
	Type   Type
}

func (*EntityMetadataLoop) typeNode() {}

// TopBitSetTerminatedArray 顶层续位终止数组（minecraft-data 特有压缩形态）。
type TopBitSetTerminatedArray struct {
	Buffer Type
}

func (*TopBitSetTerminatedArray) typeNode() {}

// RegistryEntryHolder 注册表引用（1.20.5+ 引入：id 或内联数据二态）。
type RegistryEntryHolder struct {
	Coder  Type // 内联数据结构
	IdType Type // 注册表 id 类型（通常 varint）
}

func (*RegistryEntryHolder) typeNode() {}

// RegistryEntryHolderSet 注册表集合引用。零前缀后跟标签名，否则前缀为编号数量加一。
type RegistryEntryHolderSet struct {
	Base Type
}

func (*RegistryEntryHolderSet) typeNode() {}

// Pstring 计数前缀字符串（string 类型的真实定义形态）。
type Pstring struct {
	CountType Type
}

func (*Pstring) typeNode() {}

// Void 零字节类型。
type Void struct{}

func (*Void) typeNode() {}

// Bitflags 标志位数组（1.20.5+ 引入）。
type Bitflags struct {
	Type     Type
	Mappings map[string]int
}

func (*Bitflags) typeNode() {}

// TypeApply 参数化类型应用（如 ["particleData",{"compareTo":"particleId"}]）。
// minecraft-data 的参数化类型机制：被应用类型内部以 $compareTo 等形参引用实参。
type TypeApply struct {
	Name string
	Args map[string]json.RawMessage
}

func (*TypeApply) typeNode() {}

// ErrorOr 值或错误二态（login 登录校验等）。
type ErrorOr struct {
	Type Type
}

func (*ErrorOr) typeNode() {}

// ---- schema 文件解析 ----

// File 一份 protocol.json 的反序列化形态。
type File struct {
	Types         map[string]json.RawMessage `json:"types"`
	Handshaking   *StateTypes                `json:"handshaking"`
	Status        *StateTypes                `json:"status"`
	Login         *StateTypes                `json:"login"`
	Configuration *StateTypes                `json:"configuration"`
	Play          *StateTypes                `json:"play"`
}

// StateTypes 单状态的包定义。
type StateTypes struct {
	ToServer Direction `json:"toServer"`
	ToClient Direction `json:"toClient"`
}

// Direction 单方向类型集合。
type Direction struct {
	Types map[string]json.RawMessage `json:"types"`
}

// ParseType 把 protocol.json 的类型 JSON 解析为 Type 代数树。
// 原生形式：string；构造子形式：[ "tag", args ]。
func ParseType(raw json.RawMessage) (Type, error) {
	// 先试字符串
	var name string
	if err := json.Unmarshal(raw, &name); err == nil {
		return Native(name), nil
	}
	// 字段描述符归一化：{"name":..., "type":...} 对象在类型位置等价于内层类型
	// （名字仅作文档用途，编码形态不变）——新版本数据大量使用此形态
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		if inner, ok := obj["type"]; ok {
			if _, isString := obj["name"]; isString || len(obj) <= 2 {
				return ParseType(inner)
			}
		}
	}
	// 构造子数组
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil || len(arr) != 2 {
		return nil, fmt.Errorf("类型既非字符串亦非二元构造子: %.80s", raw)
	}
	var tag string
	if err := json.Unmarshal(arr[0], &tag); err != nil {
		return nil, fmt.Errorf("构造子 tag 非字符串: %w", err)
	}
	args := arr[1]
	switch tag {
	case "container":
		var fields []struct {
			Name string          `json:"name"`
			Type json.RawMessage `json:"type"`
			Anon bool            `json:"anon"`
		}
		if err := json.Unmarshal(args, &fields); err != nil {
			return nil, err
		}
		c := &Container{}
		for _, f := range fields {
			ft, err := ParseType(f.Type)
			if err != nil {
				return nil, fmt.Errorf("container 字段 %s: %w", f.Name, err)
			}
			c.Fields = append(c.Fields, Field{Name: f.Name, Type: ft, Anon: f.Anon})
		}
		return c, nil
	case "array":
		var a struct {
			Type      json.RawMessage `json:"type"`
			Count     json.RawMessage `json:"count"`
			CountType json.RawMessage `json:"countType"`
			CountRef  string          `json:"countExpr"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		out := &Array{CountExpr: a.CountRef}
		// count 形态二态：数字定长或字符串字段引用（动态长度）
		if len(a.Count) > 0 {
			var num int64
			if err := json.Unmarshal(a.Count, &num); err == nil {
				out.Count = num
			} else {
				var ref string
				if err := json.Unmarshal(a.Count, &ref); err == nil {
					out.CountExpr = ref
				}
			}
		}
		if len(a.Type) > 0 {
			t, err := ParseType(a.Type)
			if err != nil {
				return nil, err
			}
			out.Type = t
		}
		if len(a.CountType) > 0 {
			ct, err := ParseType(a.CountType)
			if err != nil {
				return nil, err
			}
			out.CountType = ct
		}
		return out, nil
	case "switch":
		var sw struct {
			CompareTo string                     `json:"compareTo"`
			Fields    map[string]json.RawMessage `json:"fields"`
			Default   json.RawMessage            `json:"default"`
		}
		if err := json.Unmarshal(args, &sw); err != nil {
			return nil, err
		}
		out := &Switch{CompareTo: sw.CompareTo, Fields: map[string]Type{}}
		for k, v := range sw.Fields {
			t, err := ParseType(v)
			if err != nil {
				return nil, fmt.Errorf("switch 分支 %s: %w", k, err)
			}
			out.Fields[k] = t
		}
		if len(sw.Default) > 0 && string(sw.Default) != "null" {
			t, err := ParseType(sw.Default)
			if err != nil {
				return nil, err
			}
			out.Default = t
		}
		return out, nil
	case "option":
		t, err := ParseType(args)
		if err != nil {
			return nil, err
		}
		return &Option{Type: t}, nil
	case "buffer":
		var b struct {
			CountType json.RawMessage `json:"countType"`
			Count     json.RawMessage `json:"count"`
		}
		if err := json.Unmarshal(args, &b); err != nil {
			return nil, err
		}
		out := &Buffer{}
		if len(b.Count) > 0 {
			var num int64
			if err := json.Unmarshal(b.Count, &num); err == nil {
				out.Count = num
			} else {
				var ref string
				if err := json.Unmarshal(b.Count, &ref); err == nil {
					out.CountExpr = ref
				}
			}
		}
		if len(b.CountType) > 0 {
			ct, err := ParseType(b.CountType)
			if err != nil {
				return nil, err
			}
			out.CountType = ct
		}
		return out, nil
	case "bitfield":
		var entries []struct {
			Name   string `json:"name"`
			Size   int    `json:"size"`
			Signed bool   `json:"signed"`
		}
		if err := json.Unmarshal(args, &entries); err != nil {
			return nil, err
		}
		bf := &Bitfield{}
		for _, e := range entries {
			bf.Entries = append(bf.Entries, BitEntry(e))
		}
		return bf, nil
	case "mapper":
		var m struct {
			Type     json.RawMessage   `json:"type"`
			Mappings map[string]string `json:"mappings"`
		}
		if err := json.Unmarshal(args, &m); err != nil {
			return nil, err
		}
		t, err := ParseType(m.Type)
		if err != nil {
			return nil, err
		}
		out := &Mapper{Type: t, Mappings: m.Mappings}
		buildMapperIndex(out)
		return out, nil
	case "count":
		var cn struct {
			Type     json.RawMessage `json:"type"`
			CountFor string          `json:"countFor"`
		}
		if err := json.Unmarshal(args, &cn); err != nil {
			return nil, err
		}
		t, err := ParseType(cn.Type)
		if err != nil {
			return nil, err
		}
		return &Count{Type: t, CountFor: cn.CountFor}, nil
	case "entityMetadataLoop":
		var em struct {
			EndVal int64           `json:"endVal"`
			Type   json.RawMessage `json:"type"`
		}
		if err := json.Unmarshal(args, &em); err != nil {
			return nil, err
		}
		t, err := ParseType(em.Type)
		if err != nil {
			return nil, err
		}
		return &EntityMetadataLoop{EndVal: em.EndVal, Type: t}, nil
	case "topBitSetTerminatedArray":
		var tb struct {
			Item   json.RawMessage `json:"type"`
			Buffer json.RawMessage `json:"buffer"`
		}
		if err := json.Unmarshal(args, &tb); err != nil {
			return nil, err
		}
		if len(tb.Buffer) == 0 {
			tb.Buffer = tb.Item
		}
		if len(tb.Buffer) == 0 {
			return nil, fmt.Errorf("续位数组缺少元素类型")
		}
		elem, err := ParseType(tb.Buffer)
		if err != nil {
			return nil, err
		}
		return &TopBitSetTerminatedArray{Buffer: elem}, nil
	case "registryEntryHolder":
		var rh struct {
			Coder     json.RawMessage `json:"coder"`
			IdType    json.RawMessage `json:"idType"`
			Otherwise struct {
				Type json.RawMessage `json:"type"`
			} `json:"otherwise"`
		}
		if err := json.Unmarshal(args, &rh); err != nil {
			return nil, err
		}
		out := &RegistryEntryHolder{}
		// 例如 767 的 ChatTypesHolder 用 otherwise.type 指定内联类型。仍优先兼容显式 coder。
		if len(rh.Coder) == 0 {
			rh.Coder = rh.Otherwise.Type
		}
		if len(rh.Coder) > 0 {
			c, err := ParseType(rh.Coder)
			if err != nil {
				return nil, err
			}
			out.Coder = c
		}
		if len(rh.IdType) > 0 {
			it, err := ParseType(rh.IdType)
			if err != nil {
				return nil, err
			}
			out.IdType = it
		}
		return out, nil
	case "registryEntryHolderSet":
		var rs struct {
			Base json.RawMessage `json:"base"`
		}
		if err := json.Unmarshal(args, &rs); err != nil {
			return nil, err
		}
		out := &RegistryEntryHolderSet{}
		if len(rs.Base) > 0 {
			b, err := ParseType(rs.Base)
			if err != nil {
				return nil, err
			}
			out.Base = b
		}
		return out, nil
	case "errorOr":
		t, err := ParseType(args)
		if err != nil {
			return nil, err
		}
		return &ErrorOr{Type: t}, nil
	case "pstring":
		var p struct {
			CountType json.RawMessage `json:"countType"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return nil, err
		}
		out := &Pstring{}
		if len(p.CountType) > 0 {
			ct, err := ParseType(p.CountType)
			if err != nil {
				return nil, err
			}
			out.CountType = ct
		}
		return out, nil
	case "void":
		return &Void{}, nil
	case "bitflags":
		var bf struct {
			Type     json.RawMessage `json:"type"`
			Flags    json.RawMessage `json:"flags"`
			Mappings json.RawMessage `json:"mappings"`
		}
		if err := json.Unmarshal(args, &bf); err != nil {
			return nil, err
		}
		out := &Bitflags{Mappings: map[string]int{}}
		if len(bf.Type) > 0 {
			t, err := ParseType(bf.Type)
			if err != nil {
				return nil, err
			}
			out.Type = t
		}
		// minecraft-data 1.21.x 主要用 flags 数组表示位序；旧数据或
		// 自定义 schema 可能改用 mappings 对象，这里两种形态都归一成
		// flag 名 -> 位下标。
		if len(bf.Flags) > 0 && string(bf.Flags) != "null" {
			var flags []string
			if err := json.Unmarshal(bf.Flags, &flags); err != nil {
				return nil, fmt.Errorf("bitflags flags 非字符串数组: %w", err)
			}
			for i, flag := range flags {
				out.Mappings[flag] = i
			}
		}
		if len(bf.Mappings) > 0 && string(bf.Mappings) != "null" {
			if err := parseBitflagsMappings(bf.Mappings, out.Mappings); err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		// 参数化类型应用兜底：tag 本身是类型名（如 particleData），
		// args 为形参实参表。解析期不展开，解释期按注册表求值。
		var argMap map[string]json.RawMessage
		if err := json.Unmarshal(args, &argMap); err == nil && len(argMap) > 0 {
			return &TypeApply{Name: tag, Args: argMap}, nil
		}
		return nil, fmt.Errorf("未知构造子: %s", tag)
	}
}

// parseBitflagsMappings 兼容三种历史 mappings 形态：
//   - {"flag":0} 名 -> 位下标
//   - {"0":"flag"} 位下标/十六进制 -> 名
//   - ["flag0","flag1"] 数组位序
func parseBitflagsMappings(raw json.RawMessage, dst map[string]int) error {
	var byName map[string]int
	if err := json.Unmarshal(raw, &byName); err == nil {
		for name, bit := range byName {
			if bit < 0 {
				return fmt.Errorf("bitflags 位下标不能为负: %s", name)
			}
			dst[name] = bit
		}
		return nil
	}
	var byBit map[string]string
	if err := json.Unmarshal(raw, &byBit); err == nil {
		for key, name := range byBit {
			var bit int64
			var err error
			if strings.HasPrefix(strings.ToLower(key), "0x") {
				bit, err = strconv.ParseInt(key, 0, 32)
			} else {
				bit, err = strconv.ParseInt(key, 10, 32)
			}
			if err != nil || bit < 0 {
				return fmt.Errorf("bitflags mappings 键 %q 不是有效位下标", key)
			}
			dst[name] = int(bit)
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		for i, name := range list {
			dst[name] = i
		}
		return nil
	}
	return fmt.Errorf("无法识别 bitflags mappings 形态: %.80s", raw)
}
