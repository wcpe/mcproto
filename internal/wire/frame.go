package wire

import (
	"bytes"
	"compress/zlib"
	"io"
)

// 协议 framing：每个包 = varint 总长度前缀 + 包体。
// 未压缩态包体 = varint 包 ID + 数据；
// 压缩态包体 = varint 数据长度 + （压缩或原样的）包 ID+数据：
// 数据长度为 0 表示未压缩原样跟随；非 0 表示解压后期望长度，且原数据必然 >= 压缩阈值。

// FrameEncoder 按协商的压缩阈值编码出站包。threshold < 0 表示压缩未启用。
type FrameEncoder struct {
	Threshold int
}

func NewFrameEncoder(threshold int) *FrameEncoder {
	return &FrameEncoder{Threshold: threshold}
}

// Encode 将（包 ID + 数据）载荷编码为一个完整帧。
// payload 不含任何长度前缀；本函数负责全部 framing。
func (e *FrameEncoder) Encode(payload []byte) []byte {
	out := NewWriterCap(len(payload) + 8)
	var body []byte
	if e.Threshold < 0 {
		// 无压缩：body = 载荷原样
		body = payload
	} else {
		w := NewWriterCap(len(payload) + 5)
		if len(payload) >= e.Threshold {
			// 压缩：数据长度 = 解压后长度
			w.VarInt(int32(len(payload)))
			compressed := zlibCompress(payload)
			w.Write(compressed)
		} else {
			// 小包不压缩：数据长度 0 + 原样
			w.VarInt(0)
			w.Write(payload)
		}
		body = w.Bytes()
	}
	out.VarInt(int32(len(body)))
	out.Write(body)
	return out.Bytes()
}

func zlibCompress(data []byte) []byte {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return buf.Bytes()
}

// FrameDecoder 逐帧解码入站字节流。内部维护半包缓冲，
// 调用方喂入任意分片的 TCP 字节，取走完整载荷（包 ID + 数据）。
type FrameDecoder struct {
	Threshold  int
	pending    []byte
	frames     [][]byte
	consumeOff int
}

func NewFrameDecoder(threshold int) *FrameDecoder {
	return &FrameDecoder{Threshold: threshold}
}

// Feed 喂入收到的字节，返回本次能完整解出的全部载荷。
// 半包留存内部缓冲，下次 Feed 续传。
// 零拷贝契约（热路径关键）：未压缩帧的载荷是内部缓冲的子切片，
// 仅在下次 Feed 前有效——消费方立即处理不得留存；需要留存必须自行拷贝。
// 压缩帧的解压载荷另分配，无此限制。
func (d *FrameDecoder) Feed(data []byte) ([][]byte, error) {
	return d.feed(data, false)
}

// FeedOne 在登录协商期间只解一帧，后面的字节可能已经切换压缩格式。
func (d *FrameDecoder) FeedOne(data []byte) ([][]byte, error) {
	return d.feed(data, true)
}

// Pending 返回下一帧尚未消费的字节数。
func (d *FrameDecoder) Pending() int { return len(d.pending) - d.consumeOff }

func (d *FrameDecoder) feed(data []byte, one bool) ([][]byte, error) {
	// 压缩在本轮开头：上轮产出帧的消费窗口（至上轮 Feed 返回后）已结束，
	// 此时覆写才安全——这是零拷贝契约的实现关键
	if d.consumeOff > 0 {
		rest := len(d.pending) - d.consumeOff
		if rest > 0 {
			copy(d.pending, d.pending[d.consumeOff:])
		}
		d.pending = d.pending[:rest]
		d.consumeOff = 0
	}
	d.pending = append(d.pending, data...)
	// 输出切片复用：高包率下每 Feed 一次分配是实测热点
	d.frames = d.frames[:0]
	off := 0
	for {
		// 试读总长度前缀
		prefix := d.pending[off:]
		if len(prefix) >= 3 && prefix[0]&prefix[1]&prefix[2]&0x80 != 0 {
			return d.frames, ErrInvalidFrameLength
		}
		bodyLen, nlen, err := ReadVarInt(prefix)
		if err == ErrBufferUnderflow {
			break // 半包：等更多字节
		}
		if err != nil {
			return d.frames, err
		}
		if bodyLen <= 0 {
			return d.frames, ErrInvalidFrameLength
		}
		if len(d.pending)-off-nlen < int(bodyLen) {
			break // 包体不全
		}
		body := d.pending[off+nlen : off+nlen+int(bodyLen)]
		payload, err := d.decodeBody(body)
		if err != nil {
			return d.frames, err
		}
		d.frames = append(d.frames, payload)
		off += nlen + int(bodyLen)
		if one {
			break
		}
	}
	// 已消费前缀仅记录偏移，物理搬移延至下轮开头（消费窗口保护）
	d.consumeOff = off
	return d.frames, nil
}

func (d *FrameDecoder) decodeBody(body []byte) ([]byte, error) {
	if d.Threshold < 0 {
		// 无压缩态零拷贝：直接子切片（有效性契约见 Feed 注释）
		return body, nil
	}
	r := NewReader(body)
	dataLen := r.VarInt()
	if err := r.Err(); err != nil {
		return nil, err
	}
	rest := r.Rest()
	if r.Err() != nil {
		return nil, r.Err()
	}
	if dataLen == 0 {
		if len(rest) == 0 {
			return nil, ErrInvalidFrameLength
		}
		// 压缩态但未压缩的小包：同为零拷贝子切片
		return rest, nil
	}
	if dataLen < 0 || dataLen > 8<<20 {
		return nil, ErrDecompressedLengthMismatch
	}
	compressed := bytes.NewReader(rest)
	zr, err := zlib.NewReader(compressed)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, int64(dataLen)+1))
	if err != nil {
		return nil, err
	}
	if len(out) != int(dataLen) || compressed.Len() != 0 {
		return nil, ErrDecompressedLengthMismatch
	}
	return out, nil
}
