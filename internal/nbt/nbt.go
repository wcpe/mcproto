// Package nbt 实现 NBT 二进制格式的最小完整编解码。
// 协议内嵌 NBT（物品、维度注册表等）使用无名称根 TAG_Compound 形态——
// 网络传输变体不含根 tag 的类型字节与名称，直接是复合内容。
package nbt

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/wcpe/mcproto/internal/wire"
)

const (
	TagEnd       = 0
	TagByte      = 1
	TagShort     = 2
	TagInt       = 3
	TagLong      = 4
	TagFloat     = 5
	TagDouble    = 6
	TagByteArray = 7
	TagString    = 8
	TagList      = 9
	TagCompound  = 10
	TagIntArray  = 11
	TagLongArray = 12
)

var ErrInvalidTag = errors.New("非法 NBT tag")

// Value 动态 NBT 值：map[string]any（compound）/ []any（list）/ 标量。
type Value = any

// WriteNetworkRoot 写入网络形态根 compound（无类型字节、无名称）。
func WriteNetworkRoot(w *wire.Writer, v map[string]any) {
	writeCompoundBody(w, v)
}

// ReadNetworkRoot 读取网络形态根 compound。
func ReadNetworkRoot(r *wire.Reader) map[string]any {
	return readCompoundBody(r, 0)
}

func writeCompoundBody(w *wire.Writer, m map[string]any) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// 写入顺序按 key 排序保证确定性（NBT 语义无序，但测试与调试需要可复现字节）
	sort.Strings(keys)
	for _, name := range keys {
		v := m[name]
		if v == nil {
			continue
		}
		tag, ok := tagOf(v)
		if !ok {
			continue
		}
		w.Byte(tag)
		writeString(w, name)
		writePayload(w, tag, v)
	}
	w.Byte(TagEnd)
}

// Java writeUTF 的长度是修改版 UTF-8 的字节数。NUL 占两字节，
// 补充平面字符按一对 UTF-16 代理项写成六字节。
func javaStringLen(s string) int {
	n := len(s)
	for _, ch := range s {
		switch {
		case ch == 0:
			n++
		case ch > 0xffff:
			n += 2
		}
	}
	return n
}

func writeString(w *wire.Writer, s string) {
	n := javaStringLen(s)
	w.Uint16(uint16(n))
	if n == len(s) {
		w.Write([]byte(s))
		return
	}
	start := 0
	for i, ch := range s {
		if ch != 0 && ch <= 0xffff {
			continue
		}
		w.Write([]byte(s[start:i]))
		if ch == 0 {
			w.Byte(0xc0)
			w.Byte(0x80)
			start = i + 1
		} else {
			hi, lo := utf16.EncodeRune(ch)
			for _, unit := range [...]rune{hi, lo} {
				w.Byte(0xe0 | byte(unit>>12))
				w.Byte(0x80 | byte(unit>>6&63))
				w.Byte(0x80 | byte(unit&63))
			}
			start = i + 4
		}
	}
	w.Write([]byte(s[start:]))
}

func validTagString(s string) bool {
	return len(s) <= 65535 && utf8.ValidString(s) && javaStringLen(s) <= 65535
}

func readString(r *wire.Reader) string {
	n := r.Uint16()
	b := r.Bytes(int(n))
	if utf8.Valid(b) {
		return string(b)
	}
	// Java 的 DataOutput.writeUTF 使用修改版 UTF-8。保留标准 UTF-8 快路，
	// 仅在必要时处理 NUL 和补充平面字符，避免组件文本在转成 JSON 时变成替换字符。
	var text strings.Builder
	text.Grow(len(b))
	for len(b) > 0 {
		c, size := utf8.DecodeRune(b)
		switch {
		case size > 1 || c != utf8.RuneError:
		case len(b) >= 2 && b[0] == 0xc0 && b[1] == 0x80:
			c, size = 0, 2
		case len(b) >= 6 && b[0] == 0xed && b[1]&0xf0 == 0xa0 && b[2]&0xc0 == 0x80 &&
			b[3] == 0xed && b[4]&0xf0 == 0xb0 && b[5]&0xc0 == 0x80:
			hi := 0xd800 | rune(b[1]&15)<<6 | rune(b[2]&63)
			lo := 0xdc00 | rune(b[4]&15)<<6 | rune(b[5]&63)
			c, size = utf16.DecodeRune(hi, lo), 6
		default:
			r.Fail(ErrInvalidTag)
			return ""
		}
		text.WriteRune(c)
		b = b[size:]
	}
	return text.String()
}

func tagOf(v any) (byte, bool) {
	switch v.(type) {
	case int8:
		return TagByte, true
	case int16:
		return TagShort, true
	case int32:
		return TagInt, true
	case int64:
		return TagLong, true
	case float32:
		return TagFloat, true
	case float64:
		return TagDouble, true
	case string:
		return TagString, true
	case map[string]any:
		return TagCompound, true
	case []any:
		return TagList, true
	case []int8:
		return TagByteArray, true
	case []int32:
		return TagIntArray, true
	case []int64:
		return TagLongArray, true
	}
	return 0, false
}

func writePayload(w *wire.Writer, tag byte, v any) {
	switch tag {
	case TagByte:
		w.Byte(byte(v.(int8)))
	case TagShort:
		w.Int16(v.(int16))
	case TagInt:
		w.Int32(v.(int32))
	case TagLong:
		w.Int64(v.(int64))
	case TagFloat:
		w.Float32(v.(float32))
	case TagDouble:
		w.Float64(v.(float64))
	case TagString:
		writeString(w, v.(string))
	case TagByteArray:
		arr := v.([]int8)
		w.Int32(int32(len(arr)))
		for _, b := range arr {
			w.Byte(byte(b))
		}
	case TagIntArray:
		arr := v.([]int32)
		w.Int32(int32(len(arr)))
		for _, x := range arr {
			w.Int32(x)
		}
	case TagLongArray:
		arr := v.([]int64)
		w.Int32(int32(len(arr)))
		for _, x := range arr {
			w.Int64(x)
		}
	case TagList:
		arr := v.([]any)
		if len(arr) == 0 {
			w.Byte(TagEnd)
			w.Int32(0)
			return
		}
		etag, _ := tagOf(arr[0])
		w.Byte(etag)
		w.Int32(int32(len(arr)))
		for _, item := range arr {
			writePayload(w, etag, item)
		}
	case TagCompound:
		writeCompoundBody(w, v.(map[string]any))
	}
}

// ReadTagged 读取带类型的根标签，1.20.2 起只省略名称，仍保留标签类型。
func ReadTagged(r *wire.Reader, named bool) any {
	tag := r.Byte()
	if tag == TagEnd {
		return nil
	}
	if named {
		_ = readString(r)
	}
	return readPayload(r, tag, 0)
}

// 列表只带一个元素类型。物品标签来自调用方，必须在写入前检查整棵树，
// 避免混合列表触发类型断言，或复合标签静默丢弃不支持的子项。
func validTagTree(value any, depth int) bool {
	if depth > 512 {
		return false
	}
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if !validTagString(key) || !validTagTree(child, depth+1) {
				return false
			}
		}
	case []any:
		var first byte
		for i, child := range v {
			tag, ok := tagOf(child)
			if !ok || i > 0 && tag != first || !validTagTree(child, depth+1) {
				return false
			}
			first = tag
		}
	case string:
		return validTagString(v)
	default:
		_, ok := tagOf(v)
		return ok
	}
	return true
}

// WriteTagged 写入带类型的根标签，空槽用单个结束标签。
func WriteTagged(w *wire.Writer, v any, named bool) error {
	if v == nil {
		w.Byte(TagEnd)
		return nil
	}
	tag, ok := tagOf(v)
	if !ok || !validTagTree(v, 0) {
		return ErrInvalidTag
	}
	w.Byte(tag)
	if named {
		writeString(w, "")
	}
	writePayload(w, tag, v)
	return nil
}

func readCompoundBody(r *wire.Reader, depth int) map[string]any {
	out := map[string]any{}
	for {
		tag := r.Byte()
		if r.Err() != nil {
			return out
		}
		if tag == TagEnd {
			return out
		}
		name := readString(r)
		out[name] = readPayload(r, tag, depth+1)
	}
}

func readPayload(r *wire.Reader, tag byte, depth int) any {
	if depth > 512 {
		r.Fail(ErrInvalidTag)
		return nil
	}
	count := func(width int) int32 {
		n := r.Int32()
		if n < 0 || int(n) > r.Remaining()/width {
			r.Fail(ErrInvalidTag)
			return 0
		}
		return n
	}
	switch tag {
	case TagByte:
		return int8(r.Byte())
	case TagShort:
		return r.Int16()
	case TagInt:
		return r.Int32()
	case TagLong:
		return r.Int64()
	case TagFloat:
		return r.Float32()
	case TagDouble:
		return r.Float64()
	case TagString:
		return readString(r)
	case TagByteArray:
		n := count(1)
		out := make([]int8, n)
		for i := range out {
			out[i] = int8(r.Byte())
		}
		return out
	case TagIntArray:
		n := count(4)
		out := make([]int32, n)
		for i := range out {
			out[i] = r.Int32()
		}
		return out
	case TagLongArray:
		n := count(8)
		out := make([]int64, n)
		for i := range out {
			out[i] = r.Int64()
		}
		return out
	case TagList:
		etag := r.Byte()
		n := count(1)
		out := make([]any, 0, min(n, 1024))
		for i := int32(0); i < n; i++ {
			out = append(out, readPayload(r, etag, depth+1))
			if r.Err() != nil {
				return nil
			}
		}
		return out
	case TagCompound:
		return readCompoundBody(r, depth)
	}
	r.Fail(ErrInvalidTag)
	return nil
}
