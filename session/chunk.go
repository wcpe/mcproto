package session

import (
	"encoding/binary"
	"fmt"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

// ChunkColumn 是单列区块的水平坐标和 16×16 站立高度。旧版局部更新没有完整高度表，
// Heights 为 nil 时只处理明确的 Unload，不覆盖已经缓存的整列。
type ChunkColumn struct {
	X, Z    int32
	Heights *[256]int16
	Unload  bool
}

// DecodeChunkColumn 解码去掉包编号的 map_chunk。MinY 由实际维度决定。
// 早期协议没有高度表，只近似使用最高非空气方块，不还原碰撞形状。
func DecodeChunkColumn(body []byte, p int32, minY int16, skyLight bool) (ChunkColumn, error) {
	r := wire.NewReader(body)
	column := ChunkColumn{X: r.Int32(), Z: r.Int32()}
	if r.Err() != nil {
		return column, r.Err()
	}
	f := profile.For(p)
	if f.Chunks <= profile.Palette {
		return legacyColumn(r, column, p, skyLight)
	}
	switch {
	case p < 755:
		full := r.Bool()
		if p == 735 || p == 736 {
			if r.Byte() > 1 {
				return column, fmt.Errorf("区块光照标志无效")
			}
		}
		_ = r.VarInt()
		if !full {
			return column, r.Err()
		}
	case p < 757:
		count := int(r.VarInt())
		if count < 0 || count > r.Remaining()/8 {
			return column, fmt.Errorf("协议 %d 区段位图截断", p)
		}
		_ = r.Bytes(count * 8)
	}
	if r.Err() != nil {
		return column, r.Err()
	}
	var values []int64
	var err error
	if f.Chunks == profile.TypedHeight {
		values, err = typedHeightmap(r)
	} else {
		values, err = ReadHeightmapNBT(r.Rest(), !f.AnonymousNBT)
	}
	if err != nil {
		return column, fmt.Errorf("协议 %d map_chunk.heightmaps: %w", p, err)
	}
	column.Heights = UnpackHeightmap(values, minY, f.Chunks == profile.PackedHeight)
	if column.Heights == nil {
		return column, fmt.Errorf("协议 %d 高度表长度错误 %d", p, len(values))
	}
	return column, nil
}

// ReadHeightmapNBT 读取一个带或不带根名的高度表。其后仍可能有区块、光照等数据。
func ReadHeightmapNBT(body []byte, named bool) ([]int64, error) {
	r := wire.NewReader(body)
	root, _ := nbt.ReadTagged(r, named).(map[string]any)
	if r.Err() != nil {
		return nil, r.Err()
	}
	values, ok := root["MOTION_BLOCKING"].([]int64)
	if !ok {
		return nil, fmt.Errorf("缺少 MOTION_BLOCKING")
	}
	return values, nil
}

func typedHeightmap(r *wire.Reader) ([]int64, error) {
	count := int(r.VarInt())
	if count <= 0 || count > r.Remaining()/2 {
		return nil, fmt.Errorf("高度表数量错误")
	}
	var values []int64
	for i := 0; i < count; i++ {
		kind, n := r.VarInt(), int(r.VarInt())
		if r.Err() != nil || n < 0 || n > r.Remaining()/8 {
			return nil, fmt.Errorf("高度表数据截断")
		}
		if kind != 4 {
			_ = r.Bytes(n * 8)
			continue
		}
		if n != 37 || values != nil {
			return nil, fmt.Errorf("MOTION_BLOCKING 长度错误或重复")
		}
		values = make([]int64, n)
		for j := range values {
			values[j] = r.Int64()
		}
	}
	if values == nil {
		return nil, fmt.Errorf("缺少 MOTION_BLOCKING")
	}
	return values, r.Err()
}

// UnpackHeightmap 解出 256 列。1.14–1.15 使用连续的 9 位值，之后每 long 留一位填充。
func UnpackHeightmap(values []int64, minY int16, continuous bool) *[256]int16 {
	if continuous && len(values) != 36 || !continuous && len(values) != 37 {
		return nil
	}
	var out [256]int16
	for i := range out {
		index, shift := i/7, uint(i%7*9)
		if continuous {
			index, shift = i*9/64, uint(i*9%64)
		}
		v := uint64(values[index]) >> shift
		if shift > 55 {
			v |= uint64(values[index+1]) << (64 - shift)
		}
		out[i] = int16(v&511) + minY
	}
	return &out
}

// DecodeBlockChange 统一单方块更新。1.7 的 ID 和元数据按 1.8 的组合状态值表示。
func DecodeBlockChange(body []byte, p int32) (x, y, z int32, state int64, err error) {
	r := wire.NewReader(body)
	if p > 0 && p <= 5 {
		x, y, z = r.Int32(), int32(r.Byte()), r.Int32()
		id, meta := r.VarInt(), r.Byte()
		if id < 0 || id > 4095 || meta > 15 {
			return 0, 0, 0, 0, fmt.Errorf("协议 %d 方块编号或数据值越界", p)
		}
		state = int64(id)<<4 | int64(meta)
	} else {
		key := r.Int64()
		x = int32(key >> 38)
		if p > 0 && p < 477 {
			y, z = int32(key<<26>>52), int32(key<<38>>38)
		} else {
			y, z = int32(key<<52>>52), int32(key<<26>>38)
		}
		state = int64(r.VarInt())
	}
	if r.Err() != nil || r.Remaining() != 0 || state < 0 {
		err = fmt.Errorf("协议 %d block_change 载荷错误", p)
	}
	return
}

// DecodeBlockChanges 按区块或区段坐标还原批量更新。完整校验记录后再通知调用者。
func DecodeBlockChanges(body []byte, p int32, apply func(x, y, z int32, state int64)) error {
	r := wire.NewReader(body)
	bad := func() error { return fmt.Errorf("协议 %d multi_block_change 载荷错误", p) }
	if p > 0 && p < 751 {
		x, z := r.Int32()*16, r.Int32()*16
		if p <= 5 {
			n, size := int(r.Int16()), int(r.Int32())
			if r.Err() != nil || n < 0 || size != 4*n || size != r.Remaining() {
				return bad()
			}
			for i := 0; i < n; i++ {
				pos, y := r.Byte(), r.Byte()
				apply(x+int32(pos>>4), int32(y), z+int32(pos&15), int64(uint16(r.Int16())))
			}
			return nil
		}
		n := int(r.VarInt())
		if n < 0 || n > 65536 || n > r.Remaining()/3 {
			return bad()
		}
		records := r.Rest()
		for pass := 0; pass < 2; pass++ {
			reader := wire.NewReader(records)
			for i := 0; i < n; i++ {
				xy, y, state := reader.Byte(), reader.Byte(), reader.VarInt()
				if reader.Err() != nil || state < 0 {
					return bad()
				}
				if pass == 1 {
					apply(x+int32(xy>>4), int32(y), z+int32(xy&15), int64(state))
				}
			}
			if reader.Remaining() != 0 {
				return bad()
			}
		}
		return r.Err()
	}
	key := r.Int64()
	x, y, z := int32(key>>42)*16, int32(key<<44>>44)*16, int32(key<<22>>42)*16
	if p >= 751 && p < 763 {
		if r.Byte() > 1 {
			return bad()
		}
	}
	n := int(r.VarInt())
	if r.Err() != nil || n < 0 || n > 4096 || n > r.Remaining() {
		return bad()
	}
	records := r.Rest()
	for pass := 0; pass < 2; pass++ {
		raw := records
		for i := 0; i < n; i++ {
			v, k := binary.Uvarint(raw)
			if k <= 0 || v>>12 > 1<<31-1 {
				return bad()
			}
			raw = raw[k:]
			if pass == 1 {
				apply(x+int32(v>>8&15), y+int32(v&15), z+int32(v>>4&15), int64(v>>12))
			}
		}
		if len(raw) != 0 {
			return bad()
		}
	}
	return nil
}
