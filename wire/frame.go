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
	Threshold int
	pending   []byte
}

func NewFrameDecoder(threshold int) *FrameDecoder {
	return &FrameDecoder{Threshold: threshold}
}

// Feed 喂入收到的字节，返回本次能完整解出的全部载荷。
// 半包留存内部缓冲，下次 Feed 续传。
func (d *FrameDecoder) Feed(data []byte) ([][]byte, error) {
	d.pending = append(d.pending, data...)
	var frames [][]byte
	for {
		// 试读总长度前缀
		bodyLen, nlen, err := ReadVarInt(d.pending)
		if err == ErrBufferUnderflow {
			break // 半包：等更多字节
		}
		if err != nil {
			return frames, err
		}
		if bodyLen < 0 {
			return frames, ErrNegativeLength
		}
		if len(d.pending)-nlen < int(bodyLen) {
			break // 包体不全
		}
		body := d.pending[nlen : nlen+int(bodyLen)]
		payload, err := d.decodeBody(body)
		if err != nil {
			return frames, err
		}
		frames = append(frames, payload)
		d.pending = d.pending[nlen+int(bodyLen):]
	}
	return frames, nil
}

func (d *FrameDecoder) decodeBody(body []byte) ([]byte, error) {
	if d.Threshold < 0 {
		// 无压缩态：包体即载荷；拷贝防共享底层数组被覆写
		out := make([]byte, len(body))
		copy(out, body)
		return out, nil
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
		out := make([]byte, len(rest))
		copy(out, rest)
		return out, nil
	}
	zr, err := zlib.NewReader(bytes.NewReader(rest))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	if len(out) != int(dataLen) {
		return nil, ErrDecompressedLengthMismatch
	}
	return out, nil
}
