package wire

import (
	"bytes"
	"testing"
)

func TestWriterReaderAllTypesRoundtrip(t *testing.T) {
	w := NewWriterCap(64)
	w.Byte(0x42)
	w.Bool(true)
	w.Bool(false)
	w.Int16(-12345)
	w.Uint16(54321)
	w.Int32(-123456789)
	w.Int64(-1234567890123)
	w.Float32(3.14)
	w.Float64(2.718281828)
	w.VarInt(25565)
	w.VarLong(1 << 40)
	w.String("你好 minecraft")
	w.VarBytes([]byte{1, 2, 3})

	r := NewReader(w.Bytes())
	checks := []struct {
		name string
		pass bool
	}{
		{"Byte", r.Byte() == 0x42},
		{"Bool true", r.Bool() == true},
		{"Bool false", r.Bool() == false},
		{"Int16", r.Int16() == -12345},
		{"Uint16", r.Uint16() == 54321},
		{"Int32", r.Int32() == -123456789},
		{"Int64", r.Int64() == -1234567890123},
		{"Float32", r.Float32() == float32(3.14)},
		{"Float64", r.Float64() == 2.718281828},
		{"VarInt", r.VarInt() == 25565},
		{"VarLong", r.VarLong() == 1<<40},
		{"String", r.String(32767) == "你好 minecraft"},
		{"VarBytes", bytes.Equal(r.VarBytes(), []byte{1, 2, 3})},
	}
	for _, c := range checks {
		if !c.pass {
			t.Errorf("%s 往返不一致", c.name)
		}
	}
	if err := r.Err(); err != nil {
		t.Fatalf("读取过程出错: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("剩余 %d 字节未消费", r.Remaining())
	}
}

func TestReaderErrorLatchNoopsFurtherReads(t *testing.T) {
	r := NewReader([]byte{0x01})
	r.Int32() // 需要 4 字节但只有 1 个——触发 underflow
	if r.Err() != ErrBufferUnderflow {
		t.Fatalf("期望 underflow, 得到 %v", r.Err())
	}
	// latch 之后继续读不得 panic、不得再消耗
	_ = r.Byte()
	_ = r.VarInt()
	if r.Err() != ErrBufferUnderflow {
		t.Errorf("latch 被破坏: %v", r.Err())
	}
}

func TestReaderStringTooLongError(t *testing.T) {
	w := NewWriter()
	w.VarInt(int32(256*4 + 1)) // 超长前缀，后面字节其实不够
	w.Write(bytes.Repeat([]byte{'a'}, 10))
	r := NewReader(w.Bytes())
	_ = r.String(256)
	if r.Err() != ErrStringTooLong {
		t.Errorf("期望 ErrStringTooLong, 得到 %v", r.Err())
	}
}

func TestReaderNegativeLengthError(t *testing.T) {
	w := NewWriter()
	w.VarInt(-1)
	r := NewReader(w.Bytes())
	_ = r.VarBytes()
	if r.Err() != ErrNegativeLength {
		t.Errorf("期望 ErrNegativeLength, 得到 %v", r.Err())
	}
}

func TestWriterResetReusesBuffer(t *testing.T) {
	w := NewWriterCap(64)
	w.Int32(1)
	first := w.Bytes()
	w.Reset()
	w.Int32(2)
	if w.Len() != 4 {
		t.Errorf("Reset 后 Len = %d, 期望 4", w.Len())
	}
	_ = first
}
