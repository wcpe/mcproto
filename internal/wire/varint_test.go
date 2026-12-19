package wire

import (
	"bytes"
	"testing"
)

// 参考值取自 wiki.vg 文档示例与 Java 实现交叉核对的标准编码。
var varintCases = []struct {
	v       int32
	encoded []byte
}{
	{0, []byte{0x00}},
	{1, []byte{0x01}},
	{2, []byte{0x02}},
	{127, []byte{0x7f}},
	{128, []byte{0x80, 0x01}},
	{255, []byte{0xff, 0x01}},
	{25565, []byte{0xdd, 0xc7, 0x01}},
	{2097151, []byte{0xff, 0xff, 0x7f}},
	{2147483647, []byte{0xff, 0xff, 0xff, 0xff, 0x07}},
	{-1, []byte{0xff, 0xff, 0xff, 0xff, 0x0f}},
	{-2147483648, []byte{0x80, 0x80, 0x80, 0x80, 0x08}},
}

var varlongCases = []struct {
	v       int64
	encoded []byte
}{
	{0, []byte{0x00}},
	{1, []byte{0x01}},
	{127, []byte{0x7f}},
	{128, []byte{0x80, 0x01}},
	{9223372036854775807, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f}},
	{-1, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}},
	{-9223372036854775808, []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}},
}

func TestVarIntEncodingMatchesReference(t *testing.T) {
	for _, c := range varintCases {
		got := AppendVarInt(nil, c.v)
		if !bytes.Equal(got, c.encoded) {
			t.Errorf("encode %d = % x, 期望 % x", c.v, got, c.encoded)
		}
	}
}

func TestVarIntDecodingMatchesReference(t *testing.T) {
	for _, c := range varintCases {
		v, n, err := ReadVarInt(c.encoded)
		if err != nil {
			t.Errorf("decode % x 出错: %v", c.encoded, err)
			continue
		}
		if v != c.v || n != len(c.encoded) {
			t.Errorf("decode % x = (%d, %d), 期望 (%d, %d)", c.encoded, v, n, c.v, len(c.encoded))
		}
	}
}

func TestVarIntRoundtrip(t *testing.T) {
	vals := []int32{0, 1, -1, 127, 128, 25565, 1 << 20, -1 << 20, 2147483647, -2147483648, 763, 774}
	for _, v := range vals {
		buf := AppendVarInt(nil, v)
		got, n, err := ReadVarInt(buf)
		if err != nil || got != v || n != len(buf) {
			t.Errorf("roundtrip %d 失败: got=%d n=%d err=%v", v, got, n, err)
		}
	}
}

func TestVarLongEncodingMatchesReference(t *testing.T) {
	for _, c := range varlongCases {
		got := AppendVarLong(nil, c.v)
		if !bytes.Equal(got, c.encoded) {
			t.Errorf("encode %d = % x, 期望 % x", c.v, got, c.encoded)
		}
	}
}

func TestVarLongRoundtrip(t *testing.T) {
	vals := []int64{0, 1, -1, 127, 128, 1 << 40, -1 << 40, 9223372036854775807, -9223372036854775808}
	for _, v := range vals {
		buf := AppendVarLong(nil, v)
		got, n, err := ReadVarLong(buf)
		if err != nil || got != v || n != len(buf) {
			t.Errorf("roundtrip %d 失败: got=%d n=%d err=%v", v, got, n, err)
		}
	}
}

func TestVarIntOverflowError(t *testing.T) {
	// 6 字节全部置续位：必须在第 5 字节后报溢出而非继续扫描
	evil := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}
	if _, _, err := ReadVarInt(evil); err != ErrVarIntOverflow {
		t.Errorf("期望 ErrVarIntOverflow, 得到 %v", err)
	}
}

func TestVarLongOverflowError(t *testing.T) {
	evil := bytes.Repeat([]byte{0xff}, 11)
	if _, _, err := ReadVarLong(evil); err != ErrVarLongOverflow {
		t.Errorf("期望 ErrVarLongOverflow, 得到 %v", err)
	}
}

func TestVarIntTruncatedError(t *testing.T) {
	// 续位置位但缓冲区结束
	truncated := []byte{0x80}
	if _, _, err := ReadVarInt(truncated); err != ErrBufferUnderflow {
		t.Errorf("期望 ErrBufferUnderflow, 得到 %v", err)
	}
	empty := []byte{}
	if _, _, err := ReadVarInt(empty); err != ErrBufferUnderflow {
		t.Errorf("空缓冲期望 ErrBufferUnderflow, 得到 %v", err)
	}
}

func TestVarIntLenMatchesEncoded(t *testing.T) {
	for _, c := range varintCases {
		if got := VarIntLen(c.v); got != len(c.encoded) {
			t.Errorf("VarIntLen(%d) = %d, 期望 %d", c.v, got, len(c.encoded))
		}
	}
}

func BenchmarkAppendVarInt(b *testing.B) {
	buf := make([]byte, 0, 5)
	for i := 0; i < b.N; i++ {
		buf = AppendVarInt(buf[:0], 25565)
	}
}

func BenchmarkReadVarInt(b *testing.B) {
	buf := AppendVarInt(nil, 25565)
	for i := 0; i < b.N; i++ {
		_, _, _ = ReadVarInt(buf)
	}
}
