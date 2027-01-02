package session

import (
	"fmt"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

// PlayerEntry 是玩家列表中用于实体关联和旁观者过滤的字段。
type PlayerEntry struct {
	UUID        [16]byte
	Name        string
	GameMode    int32
	HasGameMode bool
	Removed     bool
}

// ReadPlayers 按 action 位读取每个玩家的可选字段，避免将一次列表更新误读成单一操作。
func (v *VersionedConn) ReadPlayers(body []byte) ([]PlayerEntry, error) {
	r := wire.NewReader(body)
	if v.Protocol > 0 && v.Protocol <= 5 {
		entry := PlayerEntry{Name: r.String(16), Removed: !r.Bool()}
		_ = r.Int16()
		if r.Err() != nil || r.Remaining() != 0 {
			return nil, fmt.Errorf("协议 %d 旧版玩家列表长度异常", v.Protocol)
		}
		return []PlayerEntry{entry}, nil
	}
	legacy := v.Protocol > 5 && v.Protocol < 761
	var flags byte
	if legacy {
		// 1.8–1.19.2 一帧只带一个操作码。将共有字段映射到更新位，附加签名在末尾。
		switch action := r.VarInt(); action {
		case 0:
			flags = 1 | 4 | 16 | 32
		case 1:
			flags = 4
		case 2:
			flags = 16
		case 3:
			flags = 32
		case 4:
			flags = 0
		default:
			return nil, fmt.Errorf("协议 %d 未知玩家列表操作 %d", v.Protocol, action)
		}
	} else {
		flags = r.Byte()
	}
	n := r.VarInt()
	if n < 0 || int(n) > r.Remaining()/16 || r.Err() != nil {
		return nil, fmt.Errorf("玩家列表长度异常")
	}
	out := make([]PlayerEntry, 0, n)
	for i := int32(0); i < n; i++ {
		p := PlayerEntry{Removed: legacy && flags == 0}
		copy(p.UUID[:], r.Bytes(16))
		if flags&1 != 0 {
			p.Name = r.String(16)
			props := r.VarInt()
			if props < 0 || int(props) > r.Remaining()/3 {
				return nil, fmt.Errorf("玩家属性数无效")
			}
			for j := int32(0); j < props; j++ {
				_ = r.String(32767)
				_ = r.String(32767)
				if r.Bool() {
					_ = r.String(32767)
				}
			}
		}
		if flags&2 != 0 && r.Bool() {
			_ = r.Bytes(16 + 8)
			for k := 0; k < 2; k++ {
				size := r.VarInt()
				if size < 0 || int(size) > r.Remaining() {
					return nil, fmt.Errorf("玩家会话长度异常")
				}
				_ = r.Bytes(int(size))
			}
		}
		if flags&4 != 0 {
			p.GameMode = r.VarInt()
			p.HasGameMode = true
		}
		if flags&8 != 0 {
			// 1.20 起 listed 由 bool 改为 VarInt 枚举（listed/unlisted）。
			_ = r.VarInt()
		}
		if flags&16 != 0 {
			_ = r.VarInt()
		}
		if flags&32 != 0 && r.Bool() {
			if !profile.For(v.Protocol).NBTChat {
				_ = r.String(262144)
			} else {
				if err := skipDisplayName(r); err != nil {
					return nil, err
				}
			}
		}
		if legacy && flags&1 != 0 && v.Protocol >= 759 && r.Bool() {
			_ = r.Int64()
			_ = r.VarBytes()
			_ = r.VarBytes()
		}
		order, hat := byte(64), byte(128)
		if profile.PlayerListHat(v.Protocol) && !profile.HatAfterOrder(v.Protocol) {
			order, hat = hat, order
		}
		if profile.PlayerListOrder(v.Protocol) && flags&order != 0 {
			_ = r.VarInt()
		}
		if profile.PlayerListHat(v.Protocol) && flags&hat != 0 {
			_ = r.Bool()
		}
		if r.Err() != nil {
			return nil, r.Err()
		}
		out = append(out, p)
	}
	if r.Remaining() != 0 {
		return nil, fmt.Errorf("玩家列表多余 %d 字节", r.Remaining())
	}
	return out, nil
}

func skipDisplayName(r *wire.Reader) error {
	before := r.Remaining()
	if before == 0 {
		return fmt.Errorf("玩家显示名缺失")
	}
	value := nbt.ReadTagged(r, false)
	if err := r.Err(); err != nil {
		return fmt.Errorf("玩家显示名解析失败: %w", err)
	}
	if value == nil && before-r.Remaining() == 1 {
		return fmt.Errorf("玩家显示名为空标签")
	}
	return nil
}
