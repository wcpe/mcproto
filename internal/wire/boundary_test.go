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
