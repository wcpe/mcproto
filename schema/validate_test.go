package schema

import (
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
)

// 校验器本身必须在全部真实版本上跑通且不误报——
// 真实数据的干净度即 minecraft-data 的质量基线。
func TestValidateAllRealVersions(t *testing.T) {
	for _, proto := range data.Versions {
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败: %v", proto, err)
		}
		diags := ValidateRegistry(reg)
		if len(diags) != 0 {
			t.Errorf("%d(%s) 共 %d 条诊断，首条为 %+v", proto, data.GameVersion[proto], len(diags), diags[0])
		}
	}
}

// 负向验证：悬空引用必须被抓到。
func TestValidateDetectsDanglingRef(t *testing.T) {
	doc := []byte(`{"types":{"foo":["container",[{"name":"x","type":"ghost_type"}]],"bar":"i32"}}`)
	reg, err := LoadFile(doc)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	diags := ValidateRegistry(reg)
	found := false
	for _, d := range diags {
		if d.Kind == "missing-type" {
			found = true
		}
	}
	if !found {
		t.Error("悬空引用未被检出")
	}
}

func TestValidateShadowedTypes(t *testing.T) {
	reg, err := LoadFile([]byte(`{"types":{"missingCodec":"native"},"play":{"toServer":{"types":{"packet_ping":"i32"}},"toClient":{"types":{"packet_ping":["container",[{"name":"response","type":"missingResponse"}]]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, diag := range ValidateRegistry(reg) {
		found[diag.Kind] = true
	}
	if !found["missing-type"] || !found["unknown-native"] {
		t.Fatalf("方向覆盖或未实现类型漏检 %v", found)
	}
}
