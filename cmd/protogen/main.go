// protogen 静态 codec 代码生成器：把 protocol.json 的包定义编译为 Go 源码。
// 生成码编译期直连、零反射、零动态类型查找——压测热路径的性能基础。
// 覆盖不住的构造子（entityMetadataLoop 等长尾）生成回退到解释引擎的桥接，
// 保证功能正确性优先、性能按需渐进。
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/wcpe/mcproto/data"

	"github.com/wcpe/mcproto/schema"
)

func main() {
	in := flag.String("in", "", "protocol.json 路径")
	out := flag.String("out", "", "输出目录")
	pkg := flag.String("pkg", "gen", "生成包名")
	state := flag.String("state", "play", "目标状态（play/login/status/handshaking）")
	list := flag.Bool("list", false, "列出清单中已导入的协议号，包含待验收版本")
	flag.Parse()
	if *list {
		ids := make([]string, 0)
		for _, spec := range data.ImportedVersionManifest() {
			ids = append(ids, strconv.Itoa(int(spec.Protocol)))
		}
		// 保持与以文件名排序的历史生成结果一致。
		sort.Strings(ids)
		fmt.Println(strings.Join(ids, " "))
		return
	}
	if *in == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "用法: protogen -in protocol.json -out <dir> [-pkg gen] [-state play]")
		os.Exit(2)
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取失败:", err)
		os.Exit(1)
	}
	reg, err := schema.LoadFile(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema 装载失败:", err)
		os.Exit(1)
	}
	g := &generator{reg: reg, pkg: *pkg, state: *state}
	if err := g.emit(*out); err != nil {
		fmt.Fprintln(os.Stderr, "生成失败:", err)
		os.Exit(1)
	}
	fmt.Println("生成完成:", *out)
}
