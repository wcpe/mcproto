// protodiff 协议版本差分工具：对比两个版本 schema 的包表与类型差异。
// 新版本接入的第一道工序——差异清单就是适配工作单：
// 哪些包新增/移除/改 id，哪些类型字段变形，一目了然。
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
)

func main() {
	from := flag.Int("from", 763, "基准协议号")
	to := flag.Int("to", 779, "目标协议号")
	state := flag.String("state", "play", "过滤状态(play/login/configuration/status/handshake/all)")
	verbose := flag.Bool("v", false, "输出类型字段级差异细节")
	flag.Parse()
	if *from < 0 || *from > 1<<31-1 || *to < 0 || *to > 1<<31-1 {
		fmt.Fprintln(os.Stderr, "协议号超出范围")
		os.Exit(2)
	}

	reg := version.NewRegistry()
	// 差分发生在稳定准入之前，必须能读取已导入的待验收版本。
	regFrom, err := reg.LoadImported(int32(*from))
	if err != nil {
		fmt.Fprintln(os.Stderr, "装载基准失败:", err)
		os.Exit(1)
	}
	regTo, err := reg.LoadImported(int32(*to))
	if err != nil {
		fmt.Fprintln(os.Stderr, "装载目标失败:", err)
		os.Exit(1)
	}

	states := []string{"play", "login", "configuration", "status", "handshake"}
	if *state != "all" {
		states = []string{*state}
	}
	report := map[string]any{}
	totalDiff := 0
	for _, st := range states {
		for _, dir := range []string{"toClient", "toServer"} {
			d := diffPackets(regFrom, regTo, st, dir)
			if *verbose {
				d = append(d, diffFields(regFrom, regTo, st, dir)...)
			}
			if len(d) > 0 {
				report[st+"."+dir] = d
				totalDiff += len(d)
			}
		}
	}
	if *verbose {
		if d := diffTypes(regFrom, regTo); len(d) > 0 {
			report["types"] = d
			totalDiff += len(d)
		}
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	fmt.Fprintf(os.Stderr, "差异条目总数 %d\n", totalDiff)
}

// 即使两个版本的包表相同，字段类型或顺序也可能改变。嵌套变化归到最外层字段，
// 公共类型只列一次，避免把一个组件的变更展开到所有引用它的包。
func diffFields(from, to *schema.Registry, state, dir string) []string {
	var out []string
	for _, name := range from.PacketIDs(state, dir) {
		left, hasLeft := from.PacketType(state, dir, name)
		right, hasRight := to.PacketType(state, dir, name)
		if !hasLeft || !hasRight {
			continue
		}
		a, okA := left.(*schema.Container)
		b, okB := right.(*schema.Container)
		if !okA || !okB {
			if !sameType(left, right) {
				out = append(out, "body_changed:"+name)
			}
			continue
		}
		for i := 0; i < max(len(a.Fields), len(b.Fields)); i++ {
			var x, y schema.Field
			if i < len(a.Fields) {
				x = a.Fields[i]
			}
			if i < len(b.Fields) {
				y = b.Fields[i]
			}
			if x.Name != y.Name || x.Anon != y.Anon || !sameType(x.Type, y.Type) {
				out = append(out, fmt.Sprintf("field_changed:%s[%d].%s(%s)->%s(%s)", name, i, x.Name, typeLabel(x.Type), y.Name, typeLabel(y.Type)))
			}
		}
	}
	sort.Strings(out)
	return out
}

func typeLabel(ty schema.Type) string {
	switch t := ty.(type) {
	case nil:
		return "absent"
	case schema.Native:
		return string(t)
	case *schema.Array:
		return "[]" + typeLabel(t.Type)
	case *schema.Option:
		return "?" + typeLabel(t.Type)
	case *schema.Container:
		var fields []string
		for _, f := range t.Fields {
			fields = append(fields, f.Name+"="+typeLabel(f.Type))
		}
		return "{" + strings.Join(fields, ",") + "}"
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", ty), "*schema.")
}

func sameType(a, b schema.Type) bool {
	if fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
		return false
	}
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

func diffTypes(from, to *schema.Registry) []string {
	var out []string
	all := make(map[string]bool)
	for _, name := range append(from.Names(), to.Names()...) {
		if all[name] || name == "packet" || strings.HasPrefix(name, "packet_") {
			continue
		}
		all[name] = true
		left, _ := from.Lookup(name)
		right, _ := to.Lookup(name)
		if !sameType(left, right) {
			out = append(out, "type_changed:"+name)
		}
	}
	sort.Strings(out)
	return out
}

// diffPackets 包表差异：新增/移除/id 变更。
func diffPackets(from, to interface {
	PacketIDs(state, dir string) map[int32]string
}, state, dir string) []string {
	fm := from.PacketIDs(state, dir)
	tm := to.PacketIDs(state, dir)
	// 反查 name->id
	fByName := map[string]int32{}
	for id, n := range fm {
		fByName[n] = id
	}
	tByName := map[string]int32{}
	for id, n := range tm {
		tByName[n] = id
	}
	out := []string{}
	// 收集所有包名
	all := map[string]bool{}
	for n := range fByName {
		all[n] = true
	}
	for n := range tByName {
		all[n] = true
	}
	sorted := make([]string, 0, len(all))
	for n := range all {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		fid, hasF := fByName[n]
		tid, hasT := tByName[n]
		switch {
		case hasF && !hasT:
			out = append(out, fmt.Sprintf("removed:%s", n))
		case !hasF && hasT:
			out = append(out, fmt.Sprintf("added:%s(%#x)", n, tid))
		case fid != tid:
			out = append(out, fmt.Sprintf("id_changed:%s(%#x->%#x)", n, fid, tid))
		}
	}
	return out
}
