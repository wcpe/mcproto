package schema

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
)

// TestAuditNativeCoverage 可执行覆盖审计（issue #31 的永久形态）：
// 遍历全部内嵌版本的全部包定义，收集解析后仍是 native 占位的类型引用——
// 这些是 protodef 原生 exotic 类型，是解释器的真实盲区。
// 盲区清单被断言固定：新盲区出现或旧盲区消除都会打破测试，
// 审计从此不是一次性文档而是持续回归。
func TestAuditNativeCoverage(t *testing.T) {
	// 已知盲区白名单（修复后从此表移除即倒逼测试更新）
	knownGaps := map[string]string{}
	// 真原生类型（解释器已实现）——native 占位出现在这些名字下是合法的
	trueNatives := map[string]bool{
		"bool": true, "i8": true, "u8": true, "i16": true, "u16": true,
		"i32": true, "u32": true, "i64": true, "u64": true, "f32": true, "f64": true,
		"varint": true, "varlong": true, "string": true, "pstring": true,
		"UUID": true, "nbt": true, "compressedNbt": true, "optionalNbt": true, "anonymousNbt": true,
		"anonOptionalNbt": true, "restBuffer": true, "void": true,
		"entityMetadataLoop": true, "topBitSetTerminatedArray": true,
		"registryEntryHolder": true, "registryEntryHolderSet": true,
		"array": true, "container": true, "switch": true, "mapper": true,
		"bitfield": true, "buffer": true, "option": true, "count": true, "bitflags": true,
		"entityDelta": true, "entityDeltaV2": true, "nullableVarInt": true,
		"lpVec3": true,
	}
	// 各版本 types 里值为 "native" 的命名类型清单 vs 已知盲区比对
	found := map[string][]int{}
	for _, spec := range data.ImportedVersionManifest() {
		proto := spec.Protocol
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("读取 %d 失败: %v", proto, err)
		}
		var f struct {
			Types map[string]json.RawMessage `json:"types"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("解析 %d 失败: %v", proto, err)
		}
		// 全局 types 里的 native 占位
		for name, rawT := range f.Types {
			var str string
			if err := json.Unmarshal(rawT, &str); err == nil && str == "native" {
				if !trueNatives[name] {
					found[name] = append(found[name], int(proto))
				}
			}
		}
	}
	// 盲区断言：发现的必须全部在已知白名单，白名单必须全部被仍在发现
	for name, protos := range found {
		if _, ok := knownGaps[name]; !ok {
			t.Errorf("新盲区类型 %s 出现于版本 %v——需评估实现或登记", name, protos)
		}
	}
	for name := range knownGaps {
		if _, ok := found[name]; !ok {
			t.Errorf("已知盲区 %s 已不存在于数据——请从白名单移除并确认实现", name)
		}
	}
	if len(found) > 0 {
		t.Logf("当前盲区清单: %v", found)
	}
}
