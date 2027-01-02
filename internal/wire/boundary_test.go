package wire

import (
	"bytes"
	"errors"
	"testing"
)

func TestFrameEnvelopeLimits(t *testing.T) {
	for _, body := range [][]byte{{0x80, 0x80, 0x80}, {0x81, 0x80, 0x80, 0, 1}, {0}} {
		d := NewFrameDecoder(-1)
		if _, err := d.Feed(body); err == nil {
			t.Errorf("无效三字节帧前缀 %x 未拒绝", body)
		}
	}
	encoded := NewFrameEncoder(1).Encode([]byte{4, 5, 6})
	_, n, err := ReadVarInt(encoded)
	if err != nil {
		t.Fatal(err)
	}
	bad := append(AppendVarInt(nil, int32(len(encoded)-n+1)), append(bytes.Clone(encoded[n:]), 0xff)...)
	if _, err := NewFrameDecoder(1).Feed(bad); !errors.Is(err, ErrDecompressedLengthMismatch) {
		t.Fatalf("压缩流尾部未校验 %v", err)
	}
}

func TestStringUTF16Limit(t *testing.T) {
	for _, tc := range []struct {
		s     string
		n     int
		valid bool
	}{{"abcd", 1, false}, {"甲", 1, true}, {"😀", 1, false}, {"😀", 2, true}, {"\xff", 1, false}} {
		w := NewWriter()
		w.String(tc.s)
		r := NewReader(w.Bytes())
		got := r.String(tc.n)
		if tc.valid != (r.Err() == nil) || tc.valid && got != tc.s {
			t.Errorf("长度 %d，预期合法=%t，错误=%v", tc.n, tc.valid, r.Err())
		}
	}
}

func TestRejectOverflowInFinalByte(t *testing.T) {
	if _, _, err := ReadVarInt([]byte{255, 255, 255, 255, 16}); !errors.Is(err, ErrVarIntOverflow) {
		t.Fatalf("接受超宽 VarInt %v", err)
	}
	if _, _, err := ReadVarLong([]byte{255, 255, 255, 255, 255, 255, 255, 255, 255, 2}); !errors.Is(err, ErrVarLongOverflow) {
		t.Fatalf("接受超宽 VarLong %v", err)
	}
}

func TestVarIntShortAndLongBoundaries(t *testing.T) {
	for _, tc := range []struct {
		n       int32
		encoded []byte
	}{
		{0, []byte{0}}, {127, []byte{127}}, {128, []byte{128, 1}},
		{16383, []byte{255, 127}}, {16384, []byte{128, 128, 1}},
		{-1, []byte{255, 255, 255, 255, 15}}, {-2147483648, []byte{128, 128, 128, 128, 8}},
	} {
		w := NewWriter()
		w.VarInt(tc.n)
		if !bytes.Equal(w.Bytes(), tc.encoded) {
			t.Errorf("编码 %d 得到 %x", tc.n, w.Bytes())
		}
		r := NewReader(append(bytes.Clone(tc.encoded), 42))
		if r.VarInt() != tc.n || r.Byte() != 42 || r.Err() != nil {
			t.Errorf("解码或偏移错误 %d", tc.n)
		}
		for i := 0; i < len(tc.encoded); i++ {
			r := NewReader(tc.encoded[:i])
			r.VarInt()
			if !errors.Is(r.Err(), ErrBufferUnderflow) || r.Offset() != 0 {
				t.Fatalf("截断后仍消费字节 %d/%d", tc.n, i)
			}
		}
	}
}
