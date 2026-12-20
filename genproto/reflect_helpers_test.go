package genproto_test

// 反射辅助（仅测试面）：样本填充与读数归一化。
// 生产路径零反射铁律不约束测试 harness——但对拍目标正是验证
// 生产静态码，测试本身反射开销无生产语义影响。

import (
	"fmt"
	"reflect"
	"strings"
)

func reflectValueOf(structPtr any) reflect.Value {
	rv := reflect.ValueOf(structPtr)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		panic("非结构体指针")
	}
	return rv.Elem()
}

// exportName snake_case 字段名转导出大驼峰——与生成器 goName 同规则。
func exportName(s string) string {
	parts := strings.Split(s, "_")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

func setField(rv reflect.Value, name string, val any) {
	fv := rv.FieldByName(name)
	if !fv.IsValid() || !fv.CanSet() {
		return
	}
	cv := convertValue(val, fv.Type())
	if cv.IsValid() {
		fv.Set(cv)
	}
}

// convertValue 解释器值形态到生成结构体字段类型的递归转换：
// option 指针分配、数组 []any→[]T 逐元素、标量直接 ConvertibleTo。
func convertValue(val any, rt reflect.Type) reflect.Value {
	if val == nil {
		return reflect.Value{}
	}
	if rt.Kind() == reflect.Ptr {
		ev := convertValue(val, rt.Elem())
		if !ev.IsValid() {
			return reflect.Value{}
		}
		pv := reflect.New(rt.Elem())
		pv.Elem().Set(ev)
		return pv
	}
	if rt.Kind() == reflect.Slice && rt.Elem().Kind() != reflect.Uint8 {
		arr, ok := val.([]any)
		if !ok {
			// 解释器偶发 []T 落地——直接可转即转
			vv := reflect.ValueOf(val)
			if vv.IsValid() && vv.Type().ConvertibleTo(rt) {
				return vv.Convert(rt)
			}
			return reflect.Value{}
		}
		sv := reflect.MakeSlice(rt, len(arr), len(arr))
		for i, e := range arr {
			ev := convertValue(e, rt.Elem())
			if !ev.IsValid() {
				return reflect.Value{}
			}
			sv.Index(i).Set(ev)
		}
		return sv
	}
	// []byte 目标：解释器数组值 []any 逐元素转字节——
	// 嵌套字节数组（update_light 光掩码）的落地路径。
	if rt.Kind() == reflect.Slice && rt.Elem().Kind() == reflect.Uint8 {
		if arr, ok := val.([]any); ok {
			bv := reflect.MakeSlice(rt, len(arr), len(arr))
			for i, e := range arr {
				ev := reflect.ValueOf(e)
				if !ev.IsValid() {
					return reflect.Value{}
				}
				if ev.Type().ConvertibleTo(rt.Elem()) {
					bv.Index(i).Set(ev.Convert(rt.Elem()))
				}
			}
			return bv
		}
	}
	vv := reflect.ValueOf(val)
	if vv.IsValid() && vv.Type().ConvertibleTo(rt) {
		return vv.Convert(rt)
	}
	return reflect.Value{}
}

func readField(rv reflect.Value, name string) any {
	fv := rv.FieldByName(name)
	if !fv.IsValid() {
		return nil
	}
	return fv.Interface()
}

// normalizeValue 数值归一化为可比较形态：整族→int64、浮点→float64、
// UUID/字节→hex 串、其余原样。消除解释器（int64 落地）与生成码
//（类型化落地）的类型差，聚焦语义值相等。
func normalizeValue(v any) any {
	switch x := v.(type) {
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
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
	case float32:
		return float64(x)
	case [16]byte:
		return fmt.Sprintf("%x", x[:])
	case []byte:
		return fmt.Sprintf("%x", x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizeValue(e)
		}
		return out
	}
	return v
}
