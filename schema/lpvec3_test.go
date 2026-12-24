package schema

import (
	"bytes"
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

// TestLpVec3MatchesVanillaBytes 对照 Java 1.21.11 LpVec3.write/read
// 的真实输出，覆盖负象限、大 scale 续位、极值和第三 byte 进位。
func TestLpVec3MatchesVanillaBytes(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	cases := []struct {
		x, y, z    float64
		raw        []byte
		rx, ry, rz float64
	}{
		{0, 0, 0, []byte{0x00}, 0, 0, 0},
		{0.5, -0.25, 1.0, []byte{0xf9, 0xff, 0xff, 0xfc, 0xbf, 0xfe}, 0.50003051944088380, -0.25001525972044190, 1.0000000000000000},
		{2.9, -3.1, 0.1, []byte{0x2c, 0x73, 0x83, 0x32, 0x39, 0x9b, 0x01}, 2.9000793505462976, -3.1000427272172373, 0.10010376609900540},
		{12.5, 0.0, -8.75, []byte{0x45, 0xec, 0x29, 0xd8, 0xff, 0xff, 0x03}, 12.500091558322653, 0.0, -8.7499847402795580},
		{-0.00004, 0.00002, -0.00001, []byte{0xf1, 0xff, 0x7f, 0xfe, 0xff, 0xfd}, -6.1038881767672140e-05, 0, 0},
		{1.7179869183e10, -1.7179869183e10, 0, []byte{0xf7, 0xff, 0x7f, 0xfe, 0x00, 0x03, 0xff, 0xff, 0xff, 0xff, 0x0f}, 1.7179869183e10, -1.7179869183e10, 0},
		{32766, 32765, 32764, []byte{0xf6, 0xff, 0xff, 0xfb, 0xff, 0xfb, 0xff, 0x3f}, 32766, 32766, 32764},
	}
	for _, tc := range cases {
		w := wire.NewWriterCap(32)
		if err := writeNative(reg, "lpVec3", map[string]any{"x": tc.x, "y": tc.y, "z": tc.z}, w, nil); err != nil {
			t.Fatalf("写入 (%v,%v,%v) 失败: %v", tc.x, tc.y, tc.z, err)
		}
		if !bytes.Equal(w.Bytes(), tc.raw) {
			t.Errorf("编码 (%v,%v,%v) = %x，期望 %x", tc.x, tc.y, tc.z, w.Bytes(), tc.raw)
		}
		got, err := readNative(reg, "lpVec3", wire.NewReader(tc.raw), nil)
		if err != nil {
			t.Fatalf("读取 (%v,%v,%v) 失败: %v", tc.x, tc.y, tc.z, err)
		}
		m := got.(map[string]any)
		for axis, want := range map[string]float64{"x": tc.rx, "y": tc.ry, "z": tc.rz} {
			if diff := math.Abs(m[axis].(float64) - want); diff > 1e-12 {
				t.Errorf("(%v,%v,%v) %s = %.17g，期望 %.17g (diff %g)", tc.x, tc.y, tc.z, axis, m[axis], want, diff)
			}
		}
	}
}
