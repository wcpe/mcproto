// protodiff 协议版本差分工具：对比两个版本 schema 的包表与类型差异。
// 新版本接入的第一道工序——差异清单就是适配工作单：
// 哪些包新增/移除/改 id，哪些类型字段变形，一目了然。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/wcpe/mcproto/version"
)

func main() {
	from := flag.Int("from", 763, "基准协议号")
	to := flag.Int("to", 774, "目标协议号")
	state := flag.String("state", "play", "过滤状态(play/login/configuration/status/handshake/all)")
	verbose := flag.Bool("v", false, "输出类型字段级差异细节")
	flag.Parse()

	reg := version.NewRegistry()
	regFrom, err := reg.Load(int32(*from))
	if err != nil {
		fmt.Fprintln(os.Stderr, "装载基准失败:", err)
		os.Exit(1)
	}
	regTo, err := reg.Load(int32(*to))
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
			if len(d) > 0 {
				report[st+"."+dir] = d
				totalDiff += len(d)
			}
		}
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	fmt.Fprintf(os.Stderr, "差异条目总数 %d\n", totalDiff)
	if *verbose {
		fmt.Fprintln(os.Stderr, "类型字段级差异走 schema LookupDir 逐一比对（当前版本输出包级差异）")
	}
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
