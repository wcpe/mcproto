package session

import (
	"encoding/binary"
	"strconv"
	"testing"

	"github.com/wcpe/mcproto/version"
)

// 这些帧按独立协议字段手工构造，不从待测 schema 反向编码期望包体。
func blockPositionWire(x, y, z int32) []byte {
	packed := (uint64(x)&0x3ffffff)<<38 | (uint64(z)&0x3ffffff)<<12 | uint64(y)&0xfff
	return binary.BigEndian.AppendUint64(nil, packed)
}

func blockBitfieldWire(chunkX, chunkZ, sectionY int32) []byte {
	packed := (uint64(chunkX)&0x3fffff)<<42 | (uint64(chunkZ)&0x3fffff)<<20 | uint64(sectionY)&0xfffff
	return binary.BigEndian.AppendUint64(nil, packed)
}

func blockVarInt(value int32) []byte {
	var out []byte
	for value&^0x7f != 0 {
		out = append(out, byte(value&0x7f)|0x80)
		value >>= 7
	}
	return append(out, byte(value))
}

func blockDecoder(t *testing.T, protocol int32) *VersionedConn {
	t.Helper()
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		t.Fatal(err)
	}
	return NewVersionedConn(nil, reg, protocol)
}

func TestDecodeBlockEventsCrossVersion(t *testing.T) {
	for _, protocol := range []int32{763, 767, 770, 774} {
		t.Run(strconv.Itoa(int(protocol)), func(t *testing.T) {
			v := blockDecoder(t, protocol)
			body := append(blockPositionWire(-17, 64, 33), blockVarInt(42)...)
			event, known, err := v.DecodeBlockEvent("block_change", body)
			if err != nil || !known || event.Kind != BlockEventChange || event.Change != (BlockChange{X: -17, Y: 64, Z: 33, StateID: 42}) {
				t.Fatalf("block_change = %+v known=%v err=%v", event, known, err)
			}

			// section(-2, 3, -4) 中的两个记录分别位于正负世界坐标边界。
			multi := blockBitfieldWire(-2, 3, -4)
			multi = append(multi, blockVarInt(2)...)
			multi = append(multi, blockVarInt((7<<12)|(15<<8)|(0<<4)|3)...)
			multi = append(multi, blockVarInt((11<<12)|(0<<8)|(15<<4)|12)...)
			event, known, err = v.DecodeBlockEvent("multi_block_change", multi)
			want := []BlockChange{{X: -17, Y: -61, Z: 48, StateID: 7}, {X: -32, Y: -52, Z: 63, StateID: 11}}
			if err != nil || !known || event.Kind != BlockEventMultiChange || len(event.Changes) != 2 || event.Changes[0] != want[0] || event.Changes[1] != want[1] {
				t.Fatalf("multi_block_change = %+v want=%+v known=%v err=%v", event.Changes, want, known, err)
			}

			event, known, err = v.DecodeBlockEvent("acknowledge_player_digging", blockVarInt(1234))
			if err != nil || !known || event.Kind != BlockEventDigAcknowledged || event.SequenceID != 1234 {
				t.Fatalf("dig ack = %+v known=%v err=%v", event, known, err)
			}
			if _, known, err := v.DecodeBlockEvent("system_chat", nil); err != nil || known {
				t.Fatalf("unknown event known=%v err=%v", known, err)
			}
		})
	}
}

func TestBlockEventRejectsMalformedAndTrailingBytes(t *testing.T) {
	v := blockDecoder(t, 767)
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"block_change", append(blockPositionWire(0, 64, 0), 0x80)},
		{"multi_block_change", append(blockBitfieldWire(0, 0, 0), blockVarInt(1)...)},
		{"acknowledge_player_digging", append(blockVarInt(1), 0)},
	} {
		if _, known, err := v.DecodeBlockEvent(tc.name, tc.body); !known || err == nil {
			t.Fatalf("%s malformed payload accepted known=%v err=%v", tc.name, known, err)
		}
	}
}
