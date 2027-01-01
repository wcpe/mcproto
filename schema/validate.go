package schema

import (
	"fmt"
	"sort"
)

// Diagnostic 校验诊断项。
type Diagnostic struct {
	Kind    string // missing-type / unknown-native
	Message string
}

// ValidateRegistry 装载后注册表一致性校验：
// 检查原生类型声明和所有方向的类型引用，防止同名包覆盖后遗漏错误。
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
		if ty == Native("native") {
			if !IsNative(n) && !isConstructor(n) {
				out = append(out, Diagnostic{Kind: "unknown-native", Message: fmt.Sprintf("缺少原生类型实现 %s", n)})
			}
			continue
		}
		out = append(out, checkType(reg, inset, n, ty)...)
	}
	for state, dirs := range reg.dirTypes {
		for dir, types := range dirs {
			for n, ty := range types {
				if reg.types[n] != ty {
					out = append(out, checkType(reg, inset, state+"/"+dir+"/"+n, ty)...)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

func isConstructor(name string) bool {
	switch name {
	case "array", "container", "switch", "mapper", "bitfield", "option", "count", "entityMetadataLoop", "topBitSetTerminatedArray", "registryEntryHolder", "registryEntryHolderSet", "errorOr":
		return true
	}
	return false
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
	case *TypeApply:
		out = append(out, checkType(reg, inset, ctx, Native(t.Name))...)
	case *Buffer:
		out = append(out, checkType(reg, inset, ctx+".countType", t.CountType)...)
	case *Count:
		out = append(out, checkType(reg, inset, ctx+".count", t.Type)...)
	case *ErrorOr:
		out = append(out, checkType(reg, inset, ctx+".result", t.Type)...)
	case *EntityMetadataLoop:
		out = append(out, checkType(reg, inset, ctx+".metadata", t.Type)...)
	case *TopBitSetTerminatedArray:
		out = append(out, checkType(reg, inset, ctx+".entries", t.Buffer)...)
	case *RegistryEntryHolder:
		out = append(out, checkType(reg, inset, ctx+".coder", t.Coder)...)
		out = append(out, checkType(reg, inset, ctx+".id", t.IdType)...)
	case *RegistryEntryHolderSet:
		out = append(out, checkType(reg, inset, ctx+".base", t.Base)...)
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
