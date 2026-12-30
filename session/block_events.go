package session

import (
	"fmt"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// BlockEventKind 标识服务端方块变化或挖掘确认事件。
type BlockEventKind string

const (
	// BlockEventChange 表示单个方块状态变化。
	BlockEventChange BlockEventKind = "change"
	// BlockEventMultiChange 表示同一区块批量方块状态变化。
	BlockEventMultiChange BlockEventKind = "multi_change"
	// BlockEventDigAcknowledged 表示服务端确认一个客户端 sequence。
	BlockEventDigAcknowledged BlockEventKind = "dig_acknowledged"
)

// BlockChange 保存服务端确认的世界坐标和方块状态编号。
// StateID 是协议中的全局方块状态，不是方块类型或客户端自算的结果。
type BlockChange struct {
	X, Y, Z int32
	StateID int32
}

// BlockEvent 是服务端方块同步事件。协议层只解码事实，不判断挖掘或放置业务是否成功。
type BlockEvent struct {
	Kind       BlockEventKind
	Change     BlockChange
	Changes    []BlockChange
	SequenceID int32
}

// DecodeBlockEvent 严格解码去掉包号的方块变化或挖掘确认包体。
// 未知包名返回 known=false，截断包和尾部多余字节返回错误。
func (v *VersionedConn) DecodeBlockEvent(name string, body []byte) (event BlockEvent, known bool, err error) {
	kind, ok := blockEventKind(name)
	if !ok {
		return BlockEvent{}, false, nil
	}
	if v == nil || v.Reg == nil {
		return BlockEvent{}, true, fmt.Errorf("方块事件 %s 缺少协议注册表", name)
	}
	ty, ok := v.Reg.PacketType("play", "toClient", name)
	if !ok {
		return BlockEvent{}, true, fmt.Errorf("协议 %d 缺少下行方块包 %s", v.Protocol, name)
	}
	r := wire.NewReader(body)
	value, err := schema.Read(v.Reg, ty, r, nil)
	if err != nil {
		return BlockEvent{}, true, fmt.Errorf("方块包 %s 解码失败: %w", name, err)
	}
	if r.Err() != nil || r.Remaining() != 0 {
		return BlockEvent{}, true, fmt.Errorf("方块包 %s 含有不完整或多余字段", name)
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return BlockEvent{}, true, fmt.Errorf("方块包 %s 解码结果不是字段对象", name)
	}
	event.Kind = kind
	switch kind {
	case BlockEventChange:
		position, ok := blockPosition(fields["location"])
		if !ok {
			return BlockEvent{}, true, fmt.Errorf("方块包 %s 缺少 location", name)
		}
		state, ok := blockInt(fields["type"])
		if !ok {
			return BlockEvent{}, true, fmt.Errorf("方块包 %s 缺少 type", name)
		}
		event.Change = BlockChange{X: position[0], Y: position[1], Z: position[2], StateID: state}
	case BlockEventMultiChange:
		chunk, ok := blockChunkPosition(fields["chunkCoordinates"])
		if !ok {
			return BlockEvent{}, true, fmt.Errorf("方块包 %s 缺少 chunkCoordinates", name)
		}
		records, ok := fields["records"].([]any)
		if !ok {
			return BlockEvent{}, true, fmt.Errorf("方块包 %s 缺少 records", name)
		}
		event.Changes = make([]BlockChange, 0, len(records))
		for i, raw := range records {
			record, ok := blockInt(raw)
			if !ok || record < 0 {
				return BlockEvent{}, true, fmt.Errorf("方块包 %s 第 %d 条 record 无效", name, i)
			}
			// SectionBlocksUpdate 的 record 是 state<<12 | x<<8 | z<<4 | y。
			event.Changes = append(event.Changes, BlockChange{
				X:       chunk[0]*16 + int32(record>>8&0xf),
				Y:       chunk[2]*16 + int32(record&0xf),
				Z:       chunk[1]*16 + int32(record>>4&0xf),
				StateID: int32(record >> 12),
			})
		}
	case BlockEventDigAcknowledged:
		sequence, ok := blockInt(fields["sequenceId"])
		if !ok {
			return BlockEvent{}, true, fmt.Errorf("方块包 %s 缺少 sequenceId", name)
		}
		event.SequenceID = sequence
	}
	return event, true, nil
}

func blockEventKind(name string) (BlockEventKind, bool) {
	switch name {
	case "block_change":
		return BlockEventChange, true
	case "multi_block_change":
		return BlockEventMultiChange, true
	case "acknowledge_player_digging":
		return BlockEventDigAcknowledged, true
	default:
		return "", false
	}
}

func blockPosition(value any) ([3]int32, bool) {
	fields, ok := value.(map[string]any)
	if !ok {
		return [3]int32{}, false
	}
	x, okX := blockInt(fields["x"])
	y, okY := blockInt(fields["y"])
	z, okZ := blockInt(fields["z"])
	return [3]int32{x, y, z}, okX && okY && okZ
}

func blockChunkPosition(value any) ([3]int32, bool) {
	fields, ok := value.(map[string]any)
	if !ok {
		return [3]int32{}, false
	}
	x, okX := blockInt(fields["x"])
	z, okZ := blockInt(fields["z"])
	sectionY, okY := blockInt(fields["y"])
	return [3]int32{x, z, sectionY}, okX && okY && okZ
}

func blockInt(value any) (int32, bool) {
	switch n := value.(type) {
	case int8:
		return int32(n), true
	case uint8:
		return int32(n), true
	case int16:
		return int32(n), true
	case uint16:
		return int32(n), true
	case int32:
		return n, true
	case uint32:
		return int32(n), n <= 1<<31-1
	case int64:
		return int32(n), int64(int32(n)) == n
	case uint64:
		return int32(n), n <= 1<<31-1
	case int:
		return int32(n), int64(int32(n)) == int64(n)
	case uint:
		return int32(n), uint64(n) <= 1<<31-1
	default:
		return 0, false
	}
}
