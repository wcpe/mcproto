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
	vv := reflect.ValueOf(val)
	if vv.Type().ConvertibleTo(fv.Type()) {
		fv.Set(vv.Convert(fv.Type()))
	}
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
	}
	return v
}
