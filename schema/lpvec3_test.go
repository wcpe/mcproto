package schema

import (
	"math"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

// TestLpVec3RoundTrip lpVec3 量化速度向量读写互逆：
// 零向量/常规三轴/大 scale 续位三形态。
func TestLpVec3RoundTrip(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	cases := []map[string]any{
		{"x": 0.0, "y": 0.0, "z": 0.0},
		{"x": 0.5, "y": -0.25, "z": 1.0},
		{"x": 2.9, "y": -3.1, "z": 0.1},
		{"x": 12.5, "y": 0.0, "z": -8.75},
	}
	for _, tc := range cases {
		w := wire.NewWriterCap(64)
		if err := writeNative(reg, "lpVec3", tc, w, nil); err != nil {
			t.Fatalf("写入失败 %v: %v", tc, err)
		}
		r := wire.NewReader(w.Bytes())
		got, err := readNative(reg, "lpVec3", r, nil)
		if err != nil {
			t.Fatalf("读回失败 %v: %v", tc, err)
		}
		m := got.(map[string]any)
		// 量化精度损失是协议固有——断言量化级误差界而非精确相等
		for _, axis := range []string{"x", "y", "z"} {
			want := tc[axis].(float64)
			if math.Abs(m[axis].(float64)-want) > 0.02 {
				t.Errorf("%s 轴偏差过大: want %v got %v", axis, want, m[axis])
			}
		}
	}
}

// TestLpVec3ZeroVectorEncoding 零向量必须是单字节 0（协议特判形态）
func TestLpVec3ZeroVectorEncoding(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	w := wire.NewWriterCap(64)
	if err := writeNative(reg, "lpVec3", map[string]any{"x": 0.0, "y": 0.0, "z": 0.0}, w, nil); err != nil {
		t.Fatal(err)
	}
	if len(w.Bytes()) != 1 || w.Bytes()[0] != 0 {
		t.Errorf("零向量编码应为单字节 0，实得 %x", w.Bytes())
	}
}
