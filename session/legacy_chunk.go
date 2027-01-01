package session

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

var errLegacyChunk = errors.New("旧版区块长度、位图或调色板错误")

type legacyHeader struct {
	x, z      int32
	mask, add uint16
}

func (h legacyHeader) size(p int32, sky bool) int {
	// 方块 ID 和元数据后跟方块光、可选天光、扩展 ID 及整列生物群系。
	bytesPerSection := 8192
	if p == 47 {
		bytesPerSection = 10240
	}
	if sky {
		bytesPerSection += 2048
	}
	return bits.OnesCount16(h.mask)*bytesPerSection + bits.OnesCount16(h.add)*2048 + 256
}

func inflateColumn(raw []byte, size int) ([]byte, error) {
	in, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer in.Close()
	buf, err := io.ReadAll(io.LimitReader(in, int64(size)+1))
	if err != nil {
		return nil, err
	}
	if len(buf) != size {
		return nil, errLegacyChunk
	}
	return buf, nil
}

func legacyColumn(r *wire.Reader, col ChunkColumn, p int32, sky bool) (ChunkColumn, error) {
	full := r.Bool()
	h := legacyHeader{x: col.X, z: col.Z}
	if p < 107 {
		h.mask = uint16(r.Int16())
		var payload []byte
		if p <= 5 {
			h.add = uint16(r.Int16())
			payload = r.Bytes(int(r.Int32()))
		} else {
			payload = r.VarBytes()
		}
		if r.Err() != nil || h.add & ^h.mask != 0 {
			return col, errLegacyChunk
		}
		if !full || h.mask == 0 {
			col.Unload = full && h.mask == 0
			return col, nil
		}
		size := h.size(p, sky)
		if p <= 5 {
			var err error
			payload, err = inflateColumn(payload, size)
			if err != nil {
				return col, err
			}
		}
		if len(payload) != size {
			return col, errLegacyChunk
		}
		col.Heights = legacyHeights(h, p, payload, sky)
		return col, nil
	}
	mask := r.VarInt()
	raw := r.VarBytes()
	if r.Err() != nil || mask < 0 || mask > 65535 {
		return col, errLegacyChunk
	}
	if !full {
		return col, nil
	}
	heights, err := paletteHeights(uint16(mask), p, raw, sky)
	col.Heights = heights
	return col, err
}

// DecodeBulkColumns 读取 1.7 与 1.8 的整批区块。以位图推算解压上限，
// 并在返回任何列之前验证元数据和每一段的实际长度。
func DecodeBulkColumns(body []byte, p int32) ([]ChunkColumn, error) {
	if p != 4 && p != 5 && p != 47 {
		return nil, fmt.Errorf("%w: 协议 %d 没有 map_chunk_bulk", profile.ErrUnsupported, p)
	}
	r := wire.NewReader(body)
	var count int
	var sky bool
	var raw []byte
	if p <= 5 {
		count = int(r.Int16())
		size := r.Int32()
		sky = r.Bool()
		raw = r.Bytes(int(size))
	} else {
		sky = r.Bool()
		count = int(r.VarInt())
	}
	if r.Err() != nil || count < 1 || count > 64 || count > r.Remaining()/10 {
		return nil, errLegacyChunk
	}
	headers := make([]legacyHeader, count)
	total := 0
	for i := range headers {
		h := legacyHeader{x: r.Int32(), z: r.Int32(), mask: uint16(r.Int16())}
		if p <= 5 {
			h.add = uint16(r.Int16())
		}
		if r.Err() != nil || h.add & ^h.mask != 0 {
			return nil, errLegacyChunk
		}
		headers[i] = h
		total += h.size(p, sky)
	}
	if p <= 5 {
		if r.Remaining() != 0 {
			return nil, errLegacyChunk
		}
		var err error
		raw, err = inflateColumn(raw, total)
		if err != nil {
			return nil, err
		}
	} else {
		raw = r.Rest()
	}
	if len(raw) != total {
		return nil, errLegacyChunk
	}
	out := make([]ChunkColumn, count)
	for i, h := range headers {
		n := h.size(p, sky)
		out[i] = ChunkColumn{X: h.x, Z: h.z, Heights: legacyHeights(h, p, raw[:n], sky)}
		raw = raw[n:]
	}
	return out, nil
}

func legacyHeights(h legacyHeader, p int32, raw []byte, sky bool) *[256]int16 {
	var heights [256]int16
	n := bits.OnesCount16(h.mask)
	high := n * 8192
	if sky {
		high += n * 2048
	}
	offset := 0
	for section := 0; section < 16; section++ {
		if h.mask&(1<<section) == 0 {
			continue
		}
		extra := h.add&(1<<section) != 0
		for i := 0; i < 4096; i++ {
			var id uint16
			if p == 47 {
				id = binary.LittleEndian.Uint16(raw[offset+i*2:]) >> 4
			} else {
				id = uint16(raw[offset+i])
				if extra {
					id |= uint16((raw[high+i/2]>>uint(i%2*4))&15) << 8
				}
			}
			if id != 0 {
				heights[i&255] = int16(section*16 + i/256 + 1)
			}
		}
		offset += 4096
		if p == 47 {
			offset += 4096
		}
		if extra {
			high += 2048
		}
	}
	return &heights
}

func paletteHeights(mask uint16, p int32, raw []byte, sky bool) (*[256]int16, error) {
	r := wire.NewReader(raw)
	var heights [256]int16
	padding := 0
	for section := 0; section < 16; section++ {
		if mask&(1<<section) == 0 {
			continue
		}
		width := int(r.Byte())
		if width < 4 {
			width = 4
		}
		if width > 16 {
			return nil, errLegacyChunk
		}
		var palette [256]int32
		size := 0
		if width <= 8 {
			size = int(r.VarInt())
			if size < 1 || size > 1<<width {
				return nil, errLegacyChunk
			}
			for i := 0; i < size; i++ {
				palette[i] = r.VarInt()
				if palette[i] < 0 {
					return nil, errLegacyChunk
				}
			}
		} else if p < 393 && r.VarInt() != 0 {
			return nil, errLegacyChunk
		}
		words := int(r.VarInt())
		if words != 4096*width/64 {
			return nil, errLegacyChunk
		}
		// 仅 1.9 的原版写端按 4096 个方块而不是压缩后的 long 数预分配，
		// 生物群系之后的剩余字节全部为零。1.9.1 起改为实际数组长度。
		if p == 107 {
			padding += (4096 - words) * 8
		}
		data := r.Bytes(words * 8)
		_ = r.Bytes(2048)
		if sky {
			_ = r.Bytes(2048)
		}
		if r.Err() != nil {
			return nil, errLegacyChunk
		}
		for i := 0; i < 4096; i++ {
			bit := i * width
			off, shift := bit/64*8, uint(bit%64)
			word := binary.BigEndian.Uint64(data[off:]) >> shift
			if int(shift)+width > 64 {
				word |= binary.BigEndian.Uint64(data[off+8:]) << (64 - shift)
			}
			value := int32(word & ((1 << width) - 1))
			if size > 0 {
				if int(value) >= size {
					return nil, errLegacyChunk
				}
				value = palette[value]
			}
			if value == 0 || (p == 393 || p == 401) && (value == 8574 || value == 8575) || p == 404 && (value == 8591 || value == 8592) {
				continue
			}
			heights[i&255] = int16(section*16 + i/256 + 1)
		}
	}
	biomes := 256
	if p >= 393 {
		biomes *= 4
	}
	if padding > 0 && r.Remaining() == biomes+padding {
		_ = r.Bytes(biomes)
		for _, b := range r.Rest() {
			if b != 0 {
				return nil, errLegacyChunk
			}
		}
		return &heights, nil
	}
	if r.Remaining() != biomes {
		return nil, errLegacyChunk
	}
	return &heights, nil
}
