package genproto_test

// 字节级对拍门禁：生成码与解释器逐字节一致——protogen 生产化的正确性根基。
//
// 机制：逐版本逐直译包，按字段原生类型构造确定性样本（解释器取值惯例），
// 解释器编码字节 vs 生成码编码字节必须完全相等；反向解码字段值必须语义相等。
// 任何字段类型映射错误（如历史 i16 错编 varint）在此必现形。

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/genproto"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// sampleValue 按原生类型构造确定性样本（解释器取值惯例）。
// 种子按字段序变化，杜绝全零样本掩盖字节序错误。
func sampleValue(native string, seed int) any {
	switch native {
	case "compressedNbt":
		return map[string]any{"count": int32(42)}
	case "slot":
		return map[string]any{"blockId": int16(276), "itemCount": int8(1), "itemDamage": int16(7), "nbtData": map[string]any{"count": int32(42)}}
	case "position_isi":
		return map[string]any{"x": int32(-3), "y": int16(64), "z": int32(9)}
	case "position_ibi":
		return map[string]any{"x": int32(-3), "y": uint8(64), "z": int32(9)}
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
	for _, spec := range data.ImportedVersionManifest() {
		proto := spec.Protocol
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := schema.LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败", proto)
		}
		codecs := versionCodecs[proto]
		if len(codecs) == 0 {
			t.Errorf("%d 无生成 codec——生成管线退化", proto)
			continue
		}
		versionChecked := 0
		for key, codec := range codecs {
			dir := key[:bytes.IndexByte([]byte(key), '/')]
			name := key[len(dir)+1:]
			if id, ok := reg.PacketID("play", dir, name); !ok || id != codec.ID {
				t.Errorf("%d %s 静态包号 %d 与协议表不匹配", proto, key, codec.ID)
				continue
			}
			ty, ok := reg.PacketType("play", dir, name)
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
			if wg.Err() != nil {
				t.Errorf("%d %s 生成码写入失败 %v", proto, key, wg.Err())
				continue
			}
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
			if rg.Err() != nil || ri.Err() != nil || rg.Remaining() != 0 || ri.Remaining() != 0 {
				t.Errorf("%d %s 解码未精确消费包体", proto, key)
				continue
			}
			assertFieldsEqual(genOut, interpOut, cont, t, proto, key)
			versionChecked++
		}
		if versionChecked == 0 {
			t.Errorf("协议 %d 没有字节级对拍样本", proto)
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
		value := vals[f.Name]
		if row, ok := value.(map[string]any); ok {
			switch f.Type {
			case schema.Native("slot"):
				value = genproto.LegacySlot{BlockID: row["blockId"].(int16), Count: row["itemCount"].(int8), Damage: row["itemDamage"].(int16), NBT: row["nbtData"].(map[string]any)}
			case schema.Native("position_isi"), schema.Native("position_ibi"):
				value = genproto.LegacyPosition{X: row["x"].(int32), Y: int16(normalizeValue(row["y"]).(int64)), Z: row["z"].(int32)}
			}
		}
		setField(rv, exportName(f.Name), value)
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
		value := readField(rv, exportName(f.Name))
		switch v := value.(type) {
		case genproto.LegacySlot:
			value = map[string]any{"blockId": v.BlockID, "itemCount": v.Count, "itemDamage": v.Damage, "nbtData": v.NBT}
		case genproto.LegacyPosition:
			var y any = v.Y
			if f.Type == schema.Native("position_ibi") {
				y = uint8(v.Y)
			}
			value = map[string]any{"x": v.X, "y": y, "z": v.Z}
		}
		got := normalizeDeep(value)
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
