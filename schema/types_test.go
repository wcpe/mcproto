package schema

import (
	"encoding/json"
	"testing"
)

func mustParse(t *testing.T, raw string) Type {
	t.Helper()
	ty, err := ParseType(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	return ty
}

func TestParseNativeReference(t *testing.T) {
	ty := mustParse(t, `"varint"`)
	if n, ok := ty.(Native); !ok || string(n) != "varint" {
		t.Errorf("期望 Native varint, 得到 %T %v", ty, ty)
	}
}

func TestParseContainer(t *testing.T) {
	ty := mustParse(t, `["container",[
	  {"name":"x","type":"f64"},
	  {"name":"meta","type":["switch",{"compareTo":"x","fields":{}}],"anon":true}
	]]`)
	c, ok := ty.(*Container)
	if !ok || len(c.Fields) != 2 {
		t.Fatalf("期望 2 字段 container, 得到 %T", ty)
	}
	if c.Fields[0].Name != "x" || c.Fields[0].Anon {
		t.Error("首字段应为命名非匿名 x")
	}
	if !c.Fields[1].Anon {
		t.Error("次字段应为匿名")
	}
	if _, ok := c.Fields[1].Type.(*Switch); !ok {
		t.Error("次字段类型应为 Switch")
	}
}

func TestParseArrayVariants(t *testing.T) {
	fixed := mustParse(t, `["array",{"type":"u8","count":4}]`).(*Array)
	if fixed.Count != 4 {
		t.Error("定长数组 count 应为 4")
	}
	varlen := mustParse(t, `["array",{"type":"i32","countType":"varint"}]`).(*Array)
	if ct, ok := varlen.CountType.(Native); !ok || string(ct) != "varint" {
		t.Error("变长数组 countType 应为 varint")
	}
}

func TestParseOptionAndMapper(t *testing.T) {
	opt := mustParse(t, `["option","string"]`).(*Option)
	if n, ok := opt.Type.(Native); !ok || string(n) != "string" {
		t.Error("option 内应为 string")
	}
	mp := mustParse(t, `["mapper",{"type":"varint","mappings":{"0x00":"zombie","0x01":"skeleton"}}]`).(*Mapper)
	if mp.Mappings["0x00"] != "zombie" {
		t.Error("mapper 映射缺失")
	}
}

func TestParseBitfield(t *testing.T) {
	bf := mustParse(t, `["bitfield",[
	  {"name":"onFire","size":1,"signed":false},
	  {"name":"crouching","size":1,"signed":false},
	  {"name":"unused","size":6,"signed":false}
	]]`).(*Bitfield)
	if len(bf.Entries) != 3 || bf.Entries[0].Name != "onFire" {
		t.Fatal("bitfield 解析不符")
	}
	total := 0
	for _, e := range bf.Entries {
		total += e.Size
	}
	if total != 8 {
		t.Errorf("位段总长 %d, 期望 8", total)
	}
}

func TestParseEntityMetadataLoopAndHolders(t *testing.T) {
	em := mustParse(t, `["entityMetadataLoop",{"endVal":255,"type":"i8"}]`).(*EntityMetadataLoop)
	if em.EndVal != 255 {
		t.Error("endVal 应为 255")
	}
	rh := mustParse(t, `["registryEntryHolder",{"coder":"i8","idType":"varint"}]`).(*RegistryEntryHolder)
	if rh.Coder == nil {
		t.Error("coder 缺失")
	}
	for _, tc := range []struct{ raw, want string }{
		{`["registryEntryHolder",{"baseName":"chatType","otherwise":{"name":"data","type":"ChatTypes"}}]`, "ChatTypes"},
		{`["registryEntryHolder",{"coder":"i8","otherwise":{"name":"data","type":"ChatTypes"}}]`, "i8"},
	} {
		got := mustParse(t, tc.raw).(*RegistryEntryHolder)
		if got.Coder != Native(tc.want) {
			t.Fatalf("内联类型 %v，期望 %s", got.Coder, tc.want)
		}
	}
	if _, err := ParseType(json.RawMessage(`["topBitSetTerminatedArray",{"buffer":"buffer"}]`)); err != nil {
		t.Errorf("topBitSetTerminatedArray 解析失败: %v", err)
	}
}

func TestParseUnknownTagError(t *testing.T) {
	if _, err := ParseType(json.RawMessage(`["nonexistent",{}]`)); err == nil {
		t.Error("未知构造子应报错")
	}
}

// 真实数据烟测：763 protocol.json 的抽样结构（手工摘录，验证真实形态兼容）
func TestRealWorldShapeSample(t *testing.T) {
	// 摘自 minecraft-data pc/1.20：position 包字段形态
	ty := mustParse(t, `["container",[
	  {"name":"x","type":"f64"},
	  {"name":"y","type":"f64"},
	  {"name":"z","type":"f64"},
	  {"name":"yaw","type":"f32"},
	  {"name":"pitch","type":"f32"},
	  {"name":"flags","type":"i8"},
	  {"name":"teleportId","type":"varint"}
	]]`)
	c := ty.(*Container)
	if len(c.Fields) != 7 {
		t.Errorf("position 形态应为 7 字段, 得到 %d", len(c.Fields))
	}
}
