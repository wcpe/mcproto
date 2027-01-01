package wire

import (
	"encoding/binary"
	"math"
	"unicode/utf8"
)

// Reader 是协议字节流的顺序读取器。零拷贝直接建在调用方提供的缓冲区上，
// 读取失败时内部错误被 latch 住，后续读取立即失败——调用方可在字段序列
// 读完之后统一检查 Err()，避免每一步都写错误分支。
type Reader struct {
	buf []byte
	off int
	err error
}

func NewReader(buf []byte) *Reader { return &Reader{buf: buf} }

// Err 返回首个发生的错误；一旦非 nil，后续所有读取都是 no-op。
func (r *Reader) Err() error { return r.err }

// Remaining 返回未消费字节数。
func (r *Reader) Remaining() int { return len(r.buf) - r.off }

// Offset 返回已消费字节数。
func (r *Reader) Offset() int { return r.off }

// Fail 供嵌套协议类型保存首个格式错误，后续读取不再推进偏移。
func (r *Reader) Fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *Reader) take(n int) []byte {
	if n < 0 {
		r.Fail(ErrNegativeLength)
		return nil
	}
	if r.err != nil {
		return nil
	}
	if r.Remaining() < n {
		r.err = ErrBufferUnderflow
		return nil
	}
	b := r.buf[r.off : r.off+n]
	r.off += n
	return b
}

func (r *Reader) Byte() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

// PeekByte 返回下一个字节但不消费；无剩余字节或已出错时返回 0。
func (r *Reader) PeekByte() byte {
	if r.err != nil || r.off >= len(r.buf) {
		return 0
	}
	return r.buf[r.off]
}

func (r *Reader) Bool() bool { return r.Byte() != 0 }

func (r *Reader) Int16() int16 {
	if r.err != nil {
		return 0
	}
	if r.Remaining() < 2 {
		r.err = ErrBufferUnderflow
		return 0
	}
	v := binary.BigEndian.Uint16(r.buf[r.off:])
	r.off += 2
	return int16(v)
}

func (r *Reader) Uint16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func (r *Reader) Int32() int32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return int32(binary.BigEndian.Uint32(b))
}

func (r *Reader) Int64() int64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return int64(binary.BigEndian.Uint64(b))
}

func (r *Reader) Float32() float32 {
	return math.Float32frombits(uint32(r.Int32()))
}

func (r *Reader) Float64() float64 {
	return math.Float64frombits(uint64(r.Int64()))
}

func (r *Reader) VarInt() int32 {
	if r.err != nil {
		return 0
	}
	// 实体编号大多只占一到两个字节。长编码仍走统一的溢出与截断检查。
	buf := r.buf[r.off:]
	if len(buf) > 0 {
		if buf[0] < 128 {
			r.off++
			return int32(buf[0])
		}
		if len(buf) > 1 && buf[1] < 128 {
			r.off += 2
			return int32(buf[0]&127) | int32(buf[1])<<7
		}
	}
	v, n, err := ReadVarInt(buf)
	if err != nil {
		r.err = err
		return 0
	}
	r.off += n
	return v
}

func (r *Reader) VarLong() int64 {
	if r.err != nil {
		return 0
	}
	v, n, err := ReadVarLong(r.buf[r.off:])
	if err != nil {
		r.err = err
		return 0
	}
	r.off += n
	return v
}

// Bytes 读取 n 字节切片（零拷贝，与底层缓冲区共享内存）。
func (r *Reader) Bytes(n int) []byte { return r.take(n) }

// Rest 返回全部剩余字节。
func (r *Reader) Rest() []byte { return r.take(r.Remaining()) }

// VarBytes 读取 varint 长度前缀引导的字节切片。
func (r *Reader) VarBytes() []byte {
	n := r.VarInt()
	if r.err != nil {
		return nil
	}
	if n < 0 {
		r.err = ErrNegativeLength
		return nil
	}
	return r.take(int(n))
}

// String 读取 varint 长度前缀引导的 UTF-8 字符串。
// maxChars 为协议约束的最大字符数（如聊天 256、服务器名 32767），
// 字节长度超限按协议规定判错，防止恶意长度前缀导致巨额分配。
func (r *Reader) String(maxChars int) string {
	n := r.VarInt()
	if r.err != nil {
		return ""
	}
	if n < 0 {
		r.err = ErrNegativeLength
		return ""
	}
	if maxChars < 0 || int(n) > 0 && (int(n)-1)/3 >= maxChars {
		r.err = ErrStringTooLong
		return ""
	}
	b := r.take(int(n))
	if b == nil {
		return ""
	}
	// Java String 的长度以 UTF-16 码元计算，补充平面字符要占两个。
	units := 0
	for rest := b; len(rest) > 0; {
		ch, size := utf8.DecodeRune(rest)
		if ch == utf8.RuneError && size == 1 {
			r.Fail(ErrInvalidUTF8)
			return ""
		}
		units++
		if ch > 0xffff {
			units++
		}
		if units > maxChars {
			r.Fail(ErrStringTooLong)
			return ""
		}
		rest = rest[size:]
	}
	return string(b)
}

// ArrayCount 在生成码分配数组前检查计数和剩余包体的最小长度。
func (r *Reader) ArrayCount(count int32, minBytes int) bool {
	if count < 0 {
		r.Fail(ErrNegativeLength)
	}
	if minBytes <= 0 || int(count) > r.Remaining()/minBytes {
		r.Fail(ErrInvalidCount)
	}
	return r.Err() == nil
}
