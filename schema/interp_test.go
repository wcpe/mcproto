package schema

import (
	"bytes"
	"testing"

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

func TestMapperRoundtrip(t *testing.T) {
	ty := mustParse(t, `["mapper",{"type":"varint","mappings":{"0x00":"zombie","0x02":"skeleton"}}]`)
	reg := regWith(t, map[string]string{})
	out := roundtrip(t, reg, ty, "zombie")
	if out != "zombie" {
		t.Errorf("mapper 语义名往返: %v", out)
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

func TestMetadataLoopRoundtrip(t *testing.T) {
	ty := mustParse(t, `["entityMetadataLoop",{"endVal":255,"type":"i8"}]`)
	reg := regWith(t, map[string]string{})
	v := []any{int8(1), int8(2), int8(3)}
	w := wire.NewWriterCap(16)
	// 写入侧 loop 需要自己追加哨兵
	if err := Write(reg, ty, v, w, nil); err != nil {
		t.Fatal(err)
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
