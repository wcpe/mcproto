package wire

import (
	"encoding/binary"
	"math"
)

// Writer 是协议字节流的顺序写入器。内部缓冲按需增长，
// 调用方通过 Bytes() 一次性取出结果；设计上鼓励预分配（NewWriterCap）
// 以避免热路径重复扩容。
type Writer struct {
	buf []byte
}

func NewWriter() *Writer { return &Writer{} }

// NewWriterCap 创建预分配容量的写入器。
func NewWriterCap(cap int) *Writer { return &Writer{buf: make([]byte, 0, cap)} }

// Reset 清空缓冲区复用内存，配合池化使用。
func (r *Writer) Reset() { r.buf = r.buf[:0] }

// Bytes 返回已写入内容（与内部缓冲共享内存，取出后不应再继续写入）。
func (r *Writer) Bytes() []byte { return r.buf }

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

func (r *Writer) VarInt(v int32) { r.buf = AppendVarInt(r.buf, v) }

func (r *Writer) VarLong(v int64) { r.buf = AppendVarLong(r.buf, v) }

// Write 追加原始字节，实现 io.Writer 契约。
func (r *Writer) Write(b []byte) (int, error) {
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
