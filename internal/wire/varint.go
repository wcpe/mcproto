package wire

import "errors"

// 协议 varint 采用 Minecraft 的 7bit 小端分组编码：
// 每字节低 7 位为数据、最高位为续位标记。int32 最多 5 字节、int64 最多 10 字节。
// 超长编码（续位永远置位）必须判错而不是死循环——这是恶意/损坏输入的唯一防线。

var (
	ErrVarIntOverflow  = errors.New("varint 超过 5 字节上限")
	ErrVarLongOverflow = errors.New("varlong 超过 10 字节上限")
	ErrBufferUnderflow = errors.New("缓冲区剩余字节不足")
)

// AppendVarInt 将 v 以 varint 编码追加到 buf，返回追加后的切片。
// 与 append 语义一致：调用方必须使用返回值（底层数组可能重分配）。
func AppendVarInt(buf []byte, v int32) []byte {
	uv := uint32(v)
	for {
		b := byte(uv & 0x7F)
		uv >>= 7
		if uv == 0 {
			return append(buf, b)
		}
		buf = append(buf, b|0x80)
	}
}

// AppendVarLong 将 v 以 varlong 编码追加到 buf，返回追加后的切片。
func AppendVarLong(buf []byte, v int64) []byte {
	uv := uint64(v)
	for {
		b := byte(uv & 0x7F)
		uv >>= 7
		if uv == 0 {
			return append(buf, b)
		}
		buf = append(buf, b|0x80)
	}
}

// ReadVarInt 从 buf 起始处解码 varint，返回数值与消费字节数。
// 消费字节数仅在 err 为 nil 时有意义。
func ReadVarInt(buf []byte) (v int32, n int, err error) {
	var result uint32
	for i := 0; i < 5; i++ {
		if i >= len(buf) {
			return 0, 0, ErrBufferUnderflow
		}
		b := buf[i]
		if i == 4 && b&0xf0 != 0 {
			return 0, 0, ErrVarIntOverflow
		}
		result |= uint32(b&0x7F) << (7 * i)
		if b&0x80 == 0 {
			return int32(result), i + 1, nil
		}
	}
	return 0, 0, ErrVarIntOverflow
}

// ReadVarLong 从 buf 起始处解码 varlong，返回数值与消费字节数。
func ReadVarLong(buf []byte) (v int64, n int, err error) {
	var result uint64
	for i := 0; i < 10; i++ {
		if i >= len(buf) {
			return 0, 0, ErrBufferUnderflow
		}
		b := buf[i]
		if i == 9 && b&0xfe != 0 {
			return 0, 0, ErrVarLongOverflow
		}
		result |= uint64(b&0x7F) << (7 * i)
		if b&0x80 == 0 {
			return int64(result), i + 1, nil
		}
	}
	return 0, 0, ErrVarLongOverflow
}

// VarIntLen 返回 v 编码后的字节数，用于预分配与长度前缀计算。
func VarIntLen(v int32) int {
	uv := uint32(v)
	n := 1
	for uv >= 0x80 {
		uv >>= 7
		n++
	}
	return n
}
