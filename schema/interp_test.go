package schema

import (
	"bytes"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
)

// 构造手工注册表辅助
func regWith(t *testing.T, entries map[string]string) *Registry {
	t.Helper()
	reg := &Registry{types: map[string]Type{}}
	for name, raw := range entries {
		ty, err := ParseType([]byte(raw))
		if err != nil {
			t.Fatalf("类型 %s 解析失败: %v", name, err)
		}
		reg.types[name] = ty
	}
	return reg
}

func roundtrip(t *testing.T, reg *Registry, ty Type, v any) any {
	t.Helper()
	w := wire.NewWriterCap(64)
	if err := Write(reg, ty, v, w, nil); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	r := wire.NewReader(w.Bytes())
	out, err := Read(reg, ty, r, nil)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	return out
}

func TestPrimitivesRoundtrip(t *testing.T) {
	reg := regWith(t, map[string]string{})
	for _, c := range []struct {
		ty Native
		v  any
	}{
		{"bool", true},
		{"i8", int8(-5)},
		{"u8", byte(200)},
		{"i16", int16(-1000)},
		{"u16", uint16(60000)},
		{"i32", int32(-100000)},
		{"i64", int64(-1 << 40)},
		{"f32", float32(3.14)},
		{"f64", float64(2.718)},
		{"varint", int32(25565)},
		{"varlong", int64(1 << 50)},
		{"string", "你好"},
	} {
		out := roundtrip(t, reg, c.ty, c.v)
		if out != c.v {
			t.Errorf("%s: %v -> %v", c.ty, c.v, out)
		}
	}
}

func TestContainerRoundtrip(t *testing.T) {
	ty := mustParse(t, `["container",[
	  {"name":"x","type":"f64"},
	  {"name":"y","type":"f64"},
	  {"name":"teleportId","type":"varint"}
	]]`)
	reg := regWith(t, map[string]string{})
	v := map[string]any{"x": 100.5, "y": 64.0, "teleportId": int32(42)}
	out := roundtrip(t, reg, ty, v).(map[string]any)
	if out["x"] != 100.5 || out["teleportId"] != int32(42) {
		t.Errorf("container 往返: %v", out)
	}
}

func TestArrayRoundtrip(t *testing.T) {
	ty := mustParse(t, `["array",{"type":"i32","countType":"varint"}]`)
	reg := regWith(t, map[string]string{})
	v := []any{int32(1), int32(2), int32(3)}
	out := roundtrip(t, reg, ty, v).([]any)
	if len(out) != 3 || out[1] != int32(2) {
		t.Errorf("array 往返: %v", out)
	}
}

func TestSwitchRoundtrip(t *testing.T) {
	// compareTo 引用同容器字段
	reg := regWith(t, map[string]string{
		"shape": `["container",[
		  {"name":"kind","type":"i8"},
		  {"name":"body","type":["switch",{"compareTo":"kind","fields":{"1":"i32","2":"string"}}]}
		]]`,
	})
	rt, _ := reg.Lookup("shape")
	v := map[string]any{"kind": int8(1), "body": int32(99)}
	out := roundtrip(t, reg, rt, v).(map[string]any)
	if out["body"] != int32(99) {
		t.Errorf("switch 分支 1 往返: %v", out)
	}
	v2 := map[string]any{"kind": int8(2), "body": "hello"}
	out2 := roundtrip(t, reg, rt, v2).(map[string]any)
	if out2["body"] != "hello" {
		t.Errorf("switch 分支 2 往返: %v", out2)
	}
}

func TestOptionRoundtrip(t *testing.T) {
	ty := mustParse(t, `["option","i32"]`)
	reg := regWith(t, map[string]string{})
	if out := roundtrip(t, reg, ty, int32(5)); out != int32(5) {
		t.Errorf("option some: %v", out)
	}
	if out := roundtrip(t, reg, ty, nil); out != nil {
		t.Errorf("option none: %v", out)
	}
}

func TestBitfieldRoundtrip(t *testing.T) {
	ty := mustParse(t, `["bitfield",[
	  {"name":"a","size":1,"signed":false},
	  {"name":"b","size":3,"signed":false},
	  {"name":"c","size":4,"signed":false}
	]]`)
	reg := regWith(t, map[string]string{})
	v := map[string]any{"a": uint64(1), "b": uint64(5), "c": uint64(9)}
	out := roundtrip(t, reg, ty, v).(map[string]any)
	if out["a"] != uint64(1) || out["b"] != uint64(5) || out["c"] != uint64(9) {
		t.Errorf("bitfield 往返: %v", out)
	}
}

func TestBitflagsParseAndWrite(t *testing.T) {
	reg := regWith(t, map[string]string{})
	ty := mustParse(t, `["bitflags",{"type":"u8","flags":["onGround","hasHorizontalCollision"]}]`)
	bf := ty.(*Bitflags)
	if bf.Mappings["onGround"] != 0 || bf.Mappings["hasHorizontalCollision"] != 1 {
		t.Fatalf("flags 位序未解析: %v", bf.Mappings)
	}
	w := wire.NewWriterCap(8)
	if err := Write(reg, ty, map[string]any{"onGround": true, "hasHorizontalCollision": true}, w, nil); err != nil {
		t.Fatal(err)
	}
	if len(w.Bytes()) != 1 || w.Bytes()[0] != 3 {
		t.Errorf("语义 map 编码 = %x，期望 03", w.Bytes())
	}
	w = wire.NewWriterCap(8)
	if err := Write(reg, ty, map[string]bool{"hasHorizontalCollision": true}, w, nil); err != nil {
		t.Fatal(err)
	}
	if len(w.Bytes()) != 1 || w.Bytes()[0] != 2 {
		t.Errorf("map[string]bool 编码 = %x，期望 02", w.Bytes())
	}
	// 历史 mappings 形态：名 -> 位下标与十六进制位 -> 名都要归一。
	nameToBit := mustParse(t, `["bitflags",{"type":"u8","mappings":{"a":0,"b":2}}]`).(*Bitflags)
	if nameToBit.Mappings["b"] != 2 {
		t.Errorf("mappings name->bit 解析错误: %v", nameToBit.Mappings)
	}
	bitToName := mustParse(t, `["bitflags",{"type":"u8","mappings":{"0x00":"a","0x02":"b"}}]`).(*Bitflags)
	if bitToName.Mappings["b"] != 2 {
		t.Errorf("mappings hex->name 解析错误: %v", bitToName.Mappings)
	}
}

func TestNestedBitfieldSwitches(t *testing.T) {
	raw, err := data.Protos.ReadFile("protos/763.json")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := LoadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	ty, ok := reg.Lookup("command_node")
	if !ok {
		t.Fatal("command_node 未注册")
	}
	// flags: has_redirect_node=1, command_node_type=1；children=0；
	// redirectNode=5；extraNodeData={name:"root"}；无 suggestionType。
	wireBytes := []byte{0x09, 0x00, 0x05, 0x04, 'r', 'o', 'o', 't'}
	r := wire.NewReader(wireBytes)
	vals, err := Read(reg, ty, r, nil)
	if err != nil || r.Remaining() != 0 {
		t.Fatalf("command_node 解码失败: %v rem=%d", err, r.Remaining())
	}
	m := vals.(map[string]any)
	flags := m["flags"].(map[string]any)
	if flags["has_redirect_node"] != uint64(1) || flags["command_node_type"] != uint64(1) {
		t.Errorf("flags = %v", flags)
	}
	if m["redirectNode"] != int32(5) {
		t.Errorf("redirectNode = %v", m["redirectNode"])
	}
	extra, _ := m["extraNodeData"].(map[string]any)
	if extra["name"] != "root" || m["suggestionType"] != nil {
		t.Errorf("extraNodeData = %v suggestionType=%v", m["extraNodeData"], m["suggestionType"])
	}
}

func TestMapperRoundtrip(t *testing.T) {
	ty := mustParse(t, `["mapper",{"type":"varint","mappings":{"0x00":"zombie","0x02":"skeleton"}}]`)
	reg := regWith(t, map[string]string{})
	out := roundtrip(t, reg, ty, "zombie")
	if out != "zombie" {
		t.Errorf("mapper 语义名往返: %v", out)
	}
}

func TestMapperRejectsUnknownSemanticString(t *testing.T) {
	ty := mustParse(t, `["mapper",{"type":"varint","mappings":{"0x00":"zombie","0x02":"skeleton"}}]`)
	reg := regWith(t, map[string]string{})
	w := wire.NewWriterCap(8)
	if err := Write(reg, ty, "creeper", w, nil); err == nil {
		t.Fatal("未知语义名应报错而非静默写 0")
	}
	if len(w.Bytes()) != 0 {
		t.Errorf("失败写入不应产生字节: %x", w.Bytes())
	}
	// 原始数值仍允许透传，并可按 schema 读回对应语义名。
	w = wire.NewWriterCap(8)
	if err := Write(reg, ty, int32(2), w, nil); err != nil {
		t.Fatalf("原始数值写入失败: %v", err)
	}
	out, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatalf("原始数值读回失败: %v", err)
	}
	if out != "skeleton" {
		t.Errorf("原始数值 2 读回 %v，期望 skeleton", out)
	}
}

func TestMapperKeyFormats(t *testing.T) {
	ty := mustParse(t, `["mapper",{"type":"varint","mappings":{"0x10":"hex16","10":"dec10","12":"dec12"}}]`)
	reg := regWith(t, map[string]string{})
	for _, tc := range []struct {
		name  string
		raw   int32
		value string
	}{
		{"解密十进制 10", 10, "dec10"},
		{"解密十进制 12", 12, "dec12"},
		{"解密十六进制 0x10", 16, "hex16"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wire.NewWriterCap(8)
			if err := Write(reg, ty, tc.value, w, nil); err != nil {
				t.Fatalf("写入 %s 失败: %v", tc.value, err)
			}
			out, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
			if err != nil {
				t.Fatalf("读取失败: %v", err)
			}
			if out != tc.value {
				t.Errorf("往返得到 %v，期望 %s", out, tc.value)
			}
			rawReader := wire.NewReader(w.Bytes())
			if got := rawReader.VarInt(); got != tc.raw {
				t.Errorf("底层编码 %d，期望 %d", got, tc.raw)
			}
		})
	}
}

func TestNamedReferenceRoundtrip(t *testing.T) {
	reg := regWith(t, map[string]string{
		"pos": `["container",[{"name":"x","type":"f64"},{"name":"y","type":"f64"}]]`,
	})
	rt, _ := reg.Lookup("pos")
	out := roundtrip(t, reg, Native("pos"), map[string]any{"x": 1.5, "y": 2.5}).(map[string]any)
	if out["x"] != 1.5 {
		t.Errorf("命名引用: %v", out)
	}
	_ = rt
}

func TestBufferCountTypeRoundtrip(t *testing.T) {
	ty := mustParse(t, `["buffer",{"countType":"varint"}]`)
	reg := regWith(t, map[string]string{})
	out := roundtrip(t, reg, ty, []byte{1, 2, 3, 4})
	if !bytes.Equal(out.([]byte), []byte{1, 2, 3, 4}) {
		t.Errorf("buffer: %v", out)
	}
}

func TestBufferFieldReferenceRoundtrip(t *testing.T) {
	ty := mustParse(t, `["container",[{"name":"dataLength","type":"i32"},{"name":"data","type":["buffer",{"count":"dataLength"}]}]]`)
	reg := regWith(t, map[string]string{})
	v := map[string]any{"dataLength": int32(4), "data": []byte{1, 2, 3, 4}}
	w := wire.NewWriterCap(16)
	if err := Write(reg, ty, v, w, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.Bytes(), []byte{0, 0, 0, 4, 1, 2, 3, 4}) {
		t.Errorf("字段引用 buffer 字节 %x", w.Bytes())
	}
	out, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := out.(map[string]any)
	if got["dataLength"] != int32(4) || !bytes.Equal(got["data"].([]byte), v["data"].([]byte)) {
		t.Errorf("字段引用 buffer 往返 %v", got)
	}
}

func TestMetadataLoopRoundtrip(t *testing.T) {
	ty := mustParse(t, `["entityMetadataLoop",{"endVal":255,"type":"i8"}]`)
	reg := regWith(t, map[string]string{})
	v := []any{int8(1), int8(2), int8(3)}
	w := wire.NewWriterCap(16)
	// 写入侧 loop 需要自己追加哨兵
	if err := Write(reg, ty, v, w, nil); err != nil {
		t.Fatal(err)
	}
	if got := w.Bytes(); !bytes.Equal(got, []byte{1, 2, 3, 255}) {
		t.Errorf("元数据循环字节 %x, 期望 010203ff", got)
	}
	out, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	arr := out.([]any)
	if len(arr) != 3 {
		t.Errorf("metadata loop 长度 %d, 期望 3", len(arr))
	}
}

func TestMetadataLoopContainerSentinel(t *testing.T) {
	ty := mustParse(t, `["entityMetadataLoop",{"endVal":255,"type":["container",[{"name":"key","type":"u8"},{"name":"value","type":"i8"}]]}]`)
	reg := regWith(t, map[string]string{})
	v := []any{
		map[string]any{"key": uint8(7), "value": int8(1)},
		map[string]any{"key": uint8(9), "value": int8(-2)},
	}
	w := wire.NewWriterCap(16)
	if err := Write(reg, ty, v, w, nil); err != nil {
		t.Fatal(err)
	}
	if got := w.Bytes(); !bytes.Equal(got, []byte{7, 1, 9, 254, 255}) {
		t.Fatalf("容器元数据循环字节 %x, 期望 070109feff", got)
	}
	out, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatalf("容器元数据循环读取失败: %v", err)
	}
	arr := out.([]any)
	if len(arr) != 2 {
		t.Fatalf("容器元数据循环长度 %d, 期望 2", len(arr))
	}
	if first := arr[0].(map[string]any); first["key"] != uint8(7) || first["value"] != int8(1) {
		t.Errorf("首条元数据错误: %#v", first)
	}
}

func TestMetadataLoopRequiresSentinel(t *testing.T) {
	ty := mustParse(t, `["entityMetadataLoop",{"endVal":255,"type":["container",[{"name":"key","type":"u8"},{"name":"value","type":"i8"}]]}]`)
	reg := regWith(t, map[string]string{})
	if _, err := Read(reg, ty, wire.NewReader([]byte{7, 1}), nil); err == nil {
		t.Fatal("缺少哨兵应返回 underflow 错误")
	}
}

func TestNbtRoundtrip(t *testing.T) {
	reg := regWith(t, map[string]string{})
	v := map[string]any{
		"name":  int8(3),
		"title": "你好",
	}
	out := roundtrip(t, reg, Native("nbt"), v).(map[string]any)
	if out["name"] != int8(3) || out["title"] != "你好" {
		t.Errorf("nbt: %v", out)
	}
}
