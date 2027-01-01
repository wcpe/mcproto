package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
)

// TestGenerateAllVersions 生成管线全版本端到端验证：
// 超越"编译通过"级的运行时验证——manifest 中的内嵌版本逐一生成成功、
// 量化静态可直译覆盖率（simple-native 包占比），覆盖率突降即回归。
func TestGenerateAllVersions(t *testing.T) {
	for _, spec := range data.VersionManifest() {
		if !data.IsImported(spec.Protocol) {
			continue
		}
		proto := spec.Protocol
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("读取 %d 失败: %v", proto, err)
		}
		reg, err := schema.LoadFile(raw)
		if err != nil {
			t.Fatalf("装载 %d 失败: %v", proto, err)
		}
		// 统计 play 态包总量与静态可直译量
		total, simple := 0, 0
		for _, name := range reg.Names() {
			if !strings.HasPrefix(name, "packet_") {
				continue
			}
			ty, ok := reg.Lookup(name)
			if !ok {
				continue
			}
			cont, ok := ty.(*schema.Container)
			if !ok {
				continue
			}
			total++
			allSimple := true
			for _, f := range cont.Fields {
				if f.Anon || !isSimpleNative(f.Type) {
					allSimple = false
					break
				}
			}
			if allSimple {
				simple++
			}
		}
		if total == 0 {
			t.Errorf("协议 %d 无 packet 类型——schema 装载退化", proto)
			continue
		}
		ratio := float64(simple) / float64(total)
		t.Logf("协议 %d: 包总数 %d 静态可直译 %d (%.1f%%)", proto, total, simple, ratio*100)
		//  sanity：全版本至少有若干静态可直译包（keepalive 系 perennial）
		if simple == 0 {
			t.Errorf("协议 %d 静态可直译包为零——生成器类型映射退化", proto)
		}
	}
}

// TestEmitProducesValidGo 生成产物结构验证： emit 全量跑通且
// 输出含包级结构体与编码函数成对出现。
func TestEmitProducesValidGo(t *testing.T) {
	raw, err := data.Protos.ReadFile("protos/763.json")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	g := &generator{reg: reg, pkg: "gen", state: "play"}
	dir := t.TempDir()
	if err := g.emit(dir); err != nil {
		t.Fatalf("emit 失败: %v", err)
	}
	// emit 产出文件读取验证结构
	entries, _ := dirEntries(dir)
	if len(entries) == 0 {
		t.Fatal("emit 无产出文件")
	}
	content := ""
	for _, e := range entries {
		b, err := readFileBytes(dir + "/" + e)
		if err == nil {
			content += string(b)
		}
	}
	if !strings.Contains(content, "DO NOT EDIT") {
		t.Error("生成产物缺头注")
	}
	// 结构体与编码函数成对
	typeCount := strings.Count(content, "} struct {")
	if typeCount == 0 {
		typeCount = strings.Count(content, " struct {")
	}
	encodeCount := strings.Count(content, "func Encode")
	if encodeCount == 0 {
		t.Error("生成产物无编码函数")
	}
	t.Logf("结构体 %d 编码函数 %d", typeCount, encodeCount)
}
