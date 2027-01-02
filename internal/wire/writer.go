package wire

import (
	"encoding/binary"
	"math"
	"unicode/utf8"
)

// Writer 是协议字节流的顺序写入器。内部缓冲按需增长，
// 调用方通过 Bytes() 一次性取出结果；设计上鼓励预分配（NewWriterCap）
// 以避免热路径重复扩容。
type Writer struct {
	buf []byte
	err error
}

func NewWriter() *Writer { return &Writer{} }

// NewWriterCap 创建预分配容量的写入器。
func NewWriterCap(cap int) *Writer { return &Writer{buf: make([]byte, 0, cap)} }

// Reset 清空缓冲区复用内存，配合池化使用。
func (r *Writer) Reset() { r.buf = r.buf[:0]; r.err = nil }

// Fail 记录静态编码过程中首次出现的错误，调用方不得发送部分包体。
func (r *Writer) Fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// Err 供生成码和解释器在交付帧前核对写入结果。
func (r *Writer) Err() error { return r.err }

// Bytes 返回已写入内容（与内部缓冲共享内存，取出后不应再继续写入）。
func (r *Writer) Bytes() []byte {
	if r.err != nil {
		return nil
	}
	return r.buf
}

// Len 返回已写入字节数。
func (r *Writer) Len() int { return len(r.buf) }

func (r *Writer) Byte(v byte) { r.buf = append(r.buf, v) }

func (r *Writer) Bool(v bool) {
	if v {
		r.buf = append(r.buf, 1)
	} else {
		r.buf = append(r.buf, 0)
	}
}

func (r *Writer) Int16(v int16) {
	r.buf = binary.BigEndian.AppendUint16(r.buf, uint16(v))
}

func (r *Writer) Uint16(v uint16) {
	r.buf = binary.BigEndian.AppendUint16(r.buf, v)
}

func (r *Writer) Int32(v int32) {
	r.buf = binary.BigEndian.AppendUint32(r.buf, uint32(v))
}

func (r *Writer) Int64(v int64) {
	r.buf = binary.BigEndian.AppendUint64(r.buf, uint64(v))
}

func (r *Writer) Float32(v float32) {
	r.Int32(int32(math.Float32bits(v)))
}

func (r *Writer) Float64(v float64) {
	r.Int64(int64(math.Float64bits(v)))
}

func (r *Writer) VarInt(v int32) {
	switch {
	case uint32(v) < 128:
		r.buf = append(r.buf, byte(v))
	case uint32(v) < 1<<14:
		r.buf = append(r.buf, byte(v)|128, byte(v>>7))
	default:
		r.buf = AppendVarInt(r.buf, v)
	}
}

func (r *Writer) VarLong(v int64) { r.buf = AppendVarLong(r.buf, v) }

// Write 追加原始字节，实现 io.Writer 契约。
func (r *Writer) Write(b []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	r.buf = append(r.buf, b...)
	return len(b), nil
}

// VarBytes 写入 varint 长度前缀引导的字节切片。
func (r *Writer) VarBytes(b []byte) {
	r.VarInt(int32(len(b)))
	r.buf = append(r.buf, b...)
}

// String 写入 varint 长度前缀引导的 UTF-8 字符串。
func (r *Writer) String(s string) {
	r.VarInt(int32(len(s)))
	r.buf = append(r.buf, s...)
}

// StringBounded 按 Java UTF-16 码元校验长度。先验证再写入，避免把错误字段的前缀发给对端。
func (r *Writer) StringBounded(s string, maxChars int) {
	if r.err != nil {
		return
	}
	if maxChars < 0 || len(s) > 0 && (len(s)-1)/3 >= maxChars || len(s) > math.MaxInt32 {
		r.Fail(ErrStringTooLong)
		return
	}
	units := 0
	for rest := s; len(rest) > 0; {
		ch, n := utf8.DecodeRuneInString(rest)
		if ch == utf8.RuneError && n == 1 {
			r.Fail(ErrInvalidUTF8)
			return
		}
		units++
		if ch > 0xffff {
			units++
		}
		if units > maxChars {
			r.Fail(ErrStringTooLong)
			return
		}
		rest = rest[n:]
	}
	r.String(s)
}
