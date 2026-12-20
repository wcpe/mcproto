package genproto_test

// 字节级对拍门禁：生成码与解释器逐字节一致——protogen 生产化的正确性根基。
//
// 机制：逐版本逐直译包，按字段原生类型构造确定性样本（解释器取值惯例），
// 解释器编码字节 vs 生成码编码字节必须完全相等；反向解码字段值必须语义相等。
// 任何字段类型映射错误（如历史 i16 错编 varint）在此必现形。

import (
	"reflect"
	"bytes"
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/genproto/p763"
	"github.com/wcpe/mcproto/genproto/p764"
	"github.com/wcpe/mcproto/genproto/p765"
	"github.com/wcpe/mcproto/genproto/p766"
	"github.com/wcpe/mcproto/genproto/p767"
	"github.com/wcpe/mcproto/genproto/p768"
	"github.com/wcpe/mcproto/genproto/p769"
	"github.com/wcpe/mcproto/genproto/p770"
	"github.com/wcpe/mcproto/genproto/p771"
	"github.com/wcpe/mcproto/genproto/p772"
	"github.com/wcpe/mcproto/genproto/p773"
	"github.com/wcpe/mcproto/genproto/p774"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

type codecEntry struct {
	ID     int32
	New    func() any
	Encode func(w *wire.Writer, v any)
	Decode func(r *wire.Reader, v any)
}

func versionCodecs(proto int32) map[string]codecEntry {
	conv := func(m map[string]struct {
		ID     int32
		New    func() any
		Encode func(w *wire.Writer, v any)
		Decode func(r *wire.Reader, v any)
	}) map[string]codecEntry {
		out := make(map[string]codecEntry, len(m))
		for k, v := range m {
			out[k] = codecEntry(v)
		}
		return out
	}
	_ = conv
	switch proto {
	case 763:
		return conv763()
	case 764:
		return conv764()
	case 765:
		return conv765()
	case 766:
		return conv766()
	case 767:
		return conv767()
	case 768:
		return conv768()
	case 769:
		return conv769()
	case 770:
		return conv770()
	case 771:
		return conv771()
	case 772:
		return conv772()
	case 773:
		return conv773()
	case 774:
		return conv774()
	}
	return nil
}

// 逐版本转换函数：生成包 SimpleCodec 与本地 codecEntry 结构相同但类型不同名，
// 逐版本写显式转换（生成类型导出后即可泛化——首版显式直白）。
func conv763() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p763.Codecs))
	for k, v := range p763.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv764() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p764.Codecs))
	for k, v := range p764.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv765() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p765.Codecs))
	for k, v := range p765.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv766() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p766.Codecs))
	for k, v := range p766.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv767() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p767.Codecs))
	for k, v := range p767.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv768() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p768.Codecs))
	for k, v := range p768.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv769() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p769.Codecs))
	for k, v := range p769.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv770() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p770.Codecs))
	for k, v := range p770.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv771() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p771.Codecs))
	for k, v := range p771.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv772() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p772.Codecs))
	for k, v := range p772.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv773() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p773.Codecs))
	for k, v := range p773.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}
func conv774() map[string]codecEntry {
	out := make(map[string]codecEntry, len(p774.Codecs))
	for k, v := range p774.Codecs {
		out[k] = codecEntry(v)
	}
	return out
}

// sampleValue 按原生类型构造确定性样本（解释器取值惯例）。
// 种子按字段序变化，杜绝全零样本掩盖字节序错误。
func sampleValue(native string, seed int) any {
	switch native {
	case "bool":
		return seed%2 == 0
	case "i8":
		return int8(-seed)
	case "u8":
		return byte(seed * 3)
	case "i16":
		return int16(-seed * 100)
	case "u16":
		return uint16(seed * 1000)
	case "i32":
		return int32(-seed * 100000)
	case "u32":
		return int32(seed * 200000)
	case "i64":
		return int64(-seed) * 1e9
	case "u64":
		return int64(seed) * 1e10
	case "varint", "varmint":
		return int64(seed * 77)
	case "varlong":
		return int64(seed) * 999983
	case "f32":
		return float32(seed) + 0.5
	case "f64":
		return float64(seed)*1e3 + 0.25
	case "string", "pstring":
		return fmt.Sprintf("sample%d", seed)
	case "UUID":
		var u [16]byte
		for i := range u {
			u[i] = byte(seed + i)
		}
		return u
	}
	return nil
}

// sampleTypedValue 递归样本生成（解释器值形态）：数组产出两元素 []any，
// option 产出呈现值（nil 即缺席——样本固定呈现以覆盖编码路径）。
func sampleTypedValue(ty schema.Type, seed int) any {
	switch t := ty.(type) {
	case schema.Native:
		return sampleValue(string(t), seed)
	case *schema.Array:
		return []any{sampleTypedValue(t.Type, seed), sampleTypedValue(t.Type, seed+1)}
	case *schema.Option:
		return sampleTypedValue(t.Type, seed)
	}
	return nil
}

func TestByteExactGeneratedVsInterp(t *testing.T) {
	totalChecked := 0
	for _, proto := range data.Versions {
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := schema.LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败", proto)
		}
		codecs := versionCodecs(proto)
		if len(codecs) == 0 {
			t.Errorf("%d 无生成 codec——生成管线退化", proto)
			continue
		}
		versionChecked := 0
		for key, codec := range codecs {
			dir := key[:bytes.IndexByte([]byte(key), '/')]
			name := key[len(dir)+1:]
			ty, ok := reg.LookupDir("play", dir, "packet_"+name)
			if !ok {
				t.Errorf("%d %s schema 类型缺失", proto, key)
				continue
			}
			cont, ok := ty.(*schema.Container)
			if !ok {
				continue
			}
			// 构造样本值（解释器 map 形态）
			vals := map[string]any{}
			seed := 1
			for _, f := range cont.Fields {
				vals[f.Name] = sampleTypedValue(f.Type, seed)
				seed++
			}
			// 解释器编码
			wi := wire.NewWriterCap(128)
			if err := schema.Write(reg, ty, vals, wi, nil); err != nil {
				t.Errorf("%d %s 解释器编码失败: %v", proto, key, err)
				continue
			}
			// 生成码编码：同值填入类型化结构体
			genVal := codec.New()
			fillStruct(genVal, cont, vals, t, proto, key)
			wg := wire.NewWriterCap(128)
			codec.Encode(wg, genVal)
			if !bytes.Equal(wi.Bytes(), wg.Bytes()) {
				t.Errorf("%d %s 字节不一致:\n  interp %x\n  gen    %x", proto, key, wi.Bytes(), wg.Bytes())
				continue
			}
			// 反向解码对拍：生成码解码结果与解释器读数语义相等
			ri := wire.NewReader(wi.Bytes())
			interpOut, err := schema.Read(reg, ty, ri, nil)
			if err != nil {
				t.Errorf("%d %s 解释器解码失败: %v", proto, key, err)
				continue
			}
			genOut := codec.New()
			rg := wire.NewReader(wi.Bytes())
			codec.Decode(rg, genOut)
			assertFieldsEqual(genOut, interpOut, cont, t, proto, key)
			versionChecked++
		}
		t.Logf("协议 %d: %d 个直译包字节级对拍通过", proto, versionChecked)
		totalChecked += versionChecked
	}
	if totalChecked == 0 {
		t.Fatalf("对拍覆盖为零——测试本身失效")
	}
	t.Logf("总计 %d 个包字节级对拍通过", totalChecked)
}

// fillStruct 反射填值：样本 map 写入生成结构体同名字段（测试专用）。
func fillStruct(structPtr any, cont *schema.Container, vals map[string]any, t *testing.T, proto int32, key string) {
	rv := reflectValueOf(structPtr)
	for _, f := range cont.Fields {
		setField(rv, exportName(f.Name), vals[f.Name])
	}
}

func assertFieldsEqual(structPtr any, interpOut any, cont *schema.Container, t *testing.T, proto int32, key string) {
	m, ok := interpOut.(map[string]any)
	if !ok {
		t.Errorf("%d %s 解释器输出非 map", proto, key)
		return
	}
	rv := reflectValueOf(structPtr)
	for _, f := range cont.Fields {
		got := normalizeDeep(readField(rv, exportName(f.Name)))
		want := normalizeValue(m[f.Name])
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%d %s 字段 %s 解码不一致: gen=%v(%T) interp=%v(%T)", proto, key, f.Name, got, got, want, want)
		}
	}
}

// normalizeDeep 生成结构体读数递归归一：指针解引用、切片逐元素——
// 与解释器值形态对齐后 DeepEqual 可比。
func normalizeDeep(v any) any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		return normalizeDeep(rv.Elem().Interface())
	}
	if rv.Kind() == reflect.Slice {
		// 字节切片亦逐元素归一——解释器嵌套数组落地 []any 数字列，
		// 两边统一为嵌套数字列才能 DeepEqual（hex 串形态只在顶层
		// 直译字段比较有意义，嵌套内必为数组语义）。
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = normalizeDeep(rv.Index(i).Interface())
		}
		return out
	}
	return normalizeValue(v)
}
