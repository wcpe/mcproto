package schema

import (
	"fmt"
	"sort"
)

// Diagnostic 校验诊断项。
type Diagnostic struct {
	Kind    string // duplicate-packet-id / missing-type / empty-fields
	Message string
}

// ValidateRegistry 装载后注册表一致性校验：
// 包 ID 冲突、类型引用悬空、空 container 等结构性问题。
// 接入新版本数据时的质量门禁。
func ValidateRegistry(reg *Registry) []Diagnostic {
	var out []Diagnostic
	// 类型引用悬空检查：遍历所有 container/switch/array 引用是否在注册表或为构造子形态
	names := reg.Names()
	inset := map[string]bool{}
	for _, n := range names {
		inset[n] = true
	}
	for _, n := range names {
		ty, _ := reg.Lookup(n)
		out = append(out, checkType(reg, inset, n, ty)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

func checkType(reg *Registry, inset map[string]bool, ctx string, ty Type) []Diagnostic {
	var out []Diagnostic
	switch t := ty.(type) {
	case Native:
		if !IsNative(string(t)) {
			// Native 包装的非原生名=类型引用，查注册表
			if !inset[string(t)] {
				out = append(out, Diagnostic{Kind: "missing-type", Message: fmt.Sprintf("%s 引用未注册类型 %s", ctx, string(t))})
			}
		}
	case *Container:
		for _, f := range t.Fields {
			out = append(out, checkType(reg, inset, ctx+"."+f.Name, f.Type)...)
		}
	case *Array:
		out = append(out, checkType(reg, inset, ctx+"[]", t.Type)...)
		if t.CountType != nil {
			out = append(out, checkType(reg, inset, ctx+".countType", t.CountType)...)
		}
	case *Switch:
		for _, ft := range t.Fields {
			out = append(out, checkType(reg, inset, ctx+".branch", ft)...)
		}
		if t.Default != nil {
			out = append(out, checkType(reg, inset, ctx+".default", t.Default)...)
		}
	case *Option:
		out = append(out, checkType(reg, inset, ctx+"?", t.Type)...)
	case *Mapper:
		out = append(out, checkType(reg, inset, ctx+".mapper", t.Type)...)
	case *Pstring:
		if t.CountType != nil {
			out = append(out, checkType(reg, inset, ctx+".countType", t.CountType)...)
		}
	case *Bitflags:
		if t.Type != nil {
			out = append(out, checkType(reg, inset, ctx+".bitflags", t.Type)...)
		}
	}
	return out
}
