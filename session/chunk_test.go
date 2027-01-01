package session

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"testing"
)

func testZipped(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zlib.NewWriter(&buf)
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBulkSectionsBothLayouts(t *testing.T) {
	for _, p := range []int32{4, 5, 47} {
		header := []byte{255, 255, 255, 255, 0, 0, 0, 2, 0, 5}
		var raw, body []byte
		if p == 47 {
			raw = make([]byte, 2*12288+256)
			binary.LittleEndian.PutUint16(raw[8192+2*(256*5+4):], 16)
			body = append([]byte{1, 1}, header...)
			body = append(body, raw...)
		} else {
			// 只有第 2 节额外携带高四位，且该列低八位为零。
			raw = make([]byte, 2*10240+2048+256)
			raw[2*10240+(256*5+4)/2] = 1
			zipped := testZipped(t, raw)
			body = binary.BigEndian.AppendUint32([]byte{0, 1}, uint32(len(zipped)))
			body = append(append(body, 1), zipped...)
			body = append(append(body, header...), 0, 4)
		}
		cols, err := DecodeBulkColumns(body, p)
		if err != nil || len(cols) != 1 || cols[0].X != -1 || cols[0].Z != 2 || cols[0].Heights[4] != 38 || cols[0].Heights[5] != 0 {
			t.Fatalf("%d 区块坐标或高位值错误 %v", p, err)
		}
		for _, bad := range [][]byte{body[:len(body)-1], append(body, 0)} {
			if _, err := DecodeBulkColumns(bad, p); err == nil {
				t.Errorf("%d 批量长度错误未拒绝", p)
			}
		}
	}
	// 不能按攻击者给出的压缩比无限增长缓冲。
	if _, err := inflateColumn(testZipped(t, make([]byte, 4096)), 10); err == nil {
		t.Fatal("解压应受声明大小限制")
	}
}

func TestPaletteAndLegacyUnloads(t *testing.T) {
	for _, p := range []int32{107, 340, 393, 404} {
		// 5 位调色板，第 12 项从首个 long 的第 60 位开始跨越边界。
		payload := []byte{5, 17}
		for i := 0; i <= 16; i++ {
			payload = append(payload, byte(i))
		}
		payload = append(payload, 0xc0, 2)
		prefix := len(payload)
		payload = append(payload, make([]byte, 320*8+4096+256)...)
		payload[prefix+15] = 1
		if p >= 393 {
			payload = append(payload, make([]byte, 768)...)
		}
		body := append(make([]byte, 8), 1, 1)
		body = binary.AppendUvarint(body, uint64(len(payload)))
		body = append(body, payload...)
		c, err := DecodeChunkColumn(body, p, 0, true)
		if err != nil || c.Heights[12] != 1 || c.Heights[11] != 0 {
			t.Fatalf("%d 调色板跨界错误 %v", p, err)
		}
		if _, err := DecodeChunkColumn(body[:len(body)-1], p, 0, true); err == nil {
			t.Fatalf("%d 截断未失败", p)
		}
		if p == 107 {
			padded := append(payload, make([]byte, (4096-320)*8)...)
			packet := binary.AppendUvarint(append(make([]byte, 8), 1, 1), uint64(len(padded)))
			packet = append(packet, padded...)
			col, err := DecodeChunkColumn(packet, p, 0, true)
			if err != nil || col.Heights[12] != 1 {
				t.Fatalf("1.9 原版填充区块 %v", err)
			}
			if _, err := DecodeChunkColumn(packet, 108, 0, true); err == nil {
				t.Fatal("1.9.1 不应接受旧版冗余填充")
			}
			packet[len(packet)-1] = 1
			if _, err := DecodeChunkColumn(packet, p, 0, true); err == nil {
				t.Fatal("冗余区出现非零数据")
			}
		}
	}
	for _, p := range []int32{4, 5, 47} {
		body := append(make([]byte, 8), 1, 0, 0, 0)
		if p <= 5 {
			body = append(body, 0, 0, 0, 0, 0)
		}
		c, err := DecodeChunkColumn(body, p, 0, true)
		if err != nil || !c.Unload || c.Heights != nil {
			t.Errorf("%d 旧版卸载 %+v %v", p, c, err)
		}
	}
}

func TestHeightmapLayouts(t *testing.T) {
	for _, p := range []int32{477, 578, 735, 736, 751, 754, 755, 756, 757, 763, 764, 769, 770, 779} {
		n := 37
		if p < 735 {
			n = 36
		}
		values := make([]uint64, n)
		for i := 0; i < 256; i++ {
			index, off := i/7, uint(i%7*9)
			if n == 36 {
				index, off = i*9/64, uint(i*9%64)
			}
			val := uint64(256 - i)
			values[index] |= val << off
			if off > 55 {
				values[index+1] |= val >> (64 - off)
			}
		}
		body := make([]byte, 8)
		if p < 755 {
			body = append(body, 1)
			if p == 735 || p == 736 {
				body = append(body, 0)
			}
			body = append(body, 3)
		} else if p < 757 {
			body = append(append(body, 1), make([]byte, 8)...)
		}
		if p >= 770 {
			body = append(body, 1, 4, byte(n))
		} else {
			body = append(body, 10)
			if p < 764 {
				body = append(body, 0, 0)
			}
			body = append(append(body, 12, 0, 15), "MOTION_BLOCKING"...)
			body = binary.BigEndian.AppendUint32(body, uint32(n))
		}
		for _, v := range values {
			body = binary.BigEndian.AppendUint64(body, v)
		}
		if p < 770 {
			body = append(body, 0)
		}
		for _, minY := range []int16{0, -64} {
			c, err := DecodeChunkColumn(body, p, minY, true)
			if err != nil || c.Heights == nil {
				t.Fatalf("%d 高度表 %v", p, err)
			}
			for i, got := range c.Heights {
				if got != minY+int16(256-i) {
					t.Fatalf("%d 列 %d 高度 %d", p, i, got)
				}
			}
		}
	}
}

func TestBlockChangeLayouts(t *testing.T) {
	for _, p := range []int32{4, 47, 404, 477, 751, 759, 762, 763, 779} {
		var body, updates []byte
		const x, y, z = -15, 35, -30
		if p <= 5 {
			body = []byte{255, 255, 255, 241, 35, 255, 255, 255, 226, 1, 2}
		} else {
			pos := uint64(x&0x3ffffff)<<38 | uint64(z&0x3ffffff)<<12 | y
			if p < 477 {
				pos = uint64(x&0x3ffffff)<<38 | uint64(y)<<26 | uint64(z&0x3ffffff)
			}
			body = append(binary.BigEndian.AppendUint64(nil, pos), 18)
		}
		a, b, c, state, err := DecodeBlockChange(body, p)
		if a != x || b != y || c != z || state != 18 || err != nil {
			t.Errorf("%d 单方块 %d,%d,%d #%d %v", p, a, b, c, state, err)
		}
		if p < 751 {
			updates = []byte{255, 255, 255, 255, 255, 255, 255, 254}
			if p <= 5 {
				updates = append(updates, 0, 1, 0, 0, 0, 4, 0x12, y, 0, 18)
			} else {
				updates = append(updates, 1, 0x12, y, 18)
			}
		} else {
			updates = binary.BigEndian.AppendUint64(nil, uint64(0x3fffff)<<42|uint64(0x3ffffe)<<20|2)
			if p < 763 {
				updates = append(updates, 1)
			}
			updates = binary.AppendUvarint(append(updates, 1), 18<<12|0x123)
		}
		count := 0
		apply := func(a, b, c int32, s int64) {
			count++
			if a != x || b != y || c != z || s != 18 {
				t.Errorf("%d 批量方块 %d,%d,%d #%d", p, a, b, c, s)
			}
		}
		if err := DecodeBlockChanges(updates, p, apply); err != nil || count != 1 {
			t.Errorf("%d 批量方块数量 %d %v", p, count, err)
		}
		if err := DecodeBlockChanges(updates[:len(updates)-1], p, apply); err == nil || count != 1 {
			t.Errorf("%d 截断批量更新污染状态", p)
		}
	}
}
