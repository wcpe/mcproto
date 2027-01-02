package session

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

var (
	// ErrContainerTruncated 表示窗口包在字段之间或字段内部提前结束。
	ErrContainerTruncated = errors.New("窗口包被截断")
	// ErrContainerTrailing 表示已读取完整窗口包但仍有多余字节。
	ErrContainerTrailing = errors.New("窗口包尾部存在多余字节")
	// ErrContainerField 表示窗口编号、槽位、标题或点击参数无效。
	ErrContainerField = errors.New("窗口字段无效")
	// ErrContainerItem 表示物品数量、标签或组件与当前协议不符。
	ErrContainerItem = errors.New("窗口物品格式无效")
	// ErrUnknownSlotComponent 表示当前协议没有定义该物品组件，无法推断后续字段边界。
	ErrUnknownSlotComponent = errors.New("未知物品组件")
	// ErrContainerHashRequired 表示点击请求缺少服务端协议所需的组件哈希。
	ErrContainerHashRequired = errors.New("点击请求缺少组件哈希")
)

// ContainerEventKind 标识一次服务端窗口同步。它不描述玩家操作是否成功。
type ContainerEventKind string

const (
	// ContainerEventOpen 表示服务端打开普通窗口。
	ContainerEventOpen ContainerEventKind = "open"
	// ContainerEventOpenHorse 表示坐骑窗口，附带实体编号。
	ContainerEventOpenHorse ContainerEventKind = "open_horse"
	// ContainerEventItems 表示完整的槽位、光标和状态编号。
	ContainerEventItems ContainerEventKind = "items"
	// ContainerEventSlot 表示指定窗口的单槽更新。
	ContainerEventSlot ContainerEventKind = "slot"
	// ContainerEventCursor 表示鼠标持有物单独更新。
	ContainerEventCursor ContainerEventKind = "cursor"
	// ContainerEventInventorySlot 表示直接更新玩家背包的一个槽位。
	ContainerEventInventorySlot ContainerEventKind = "inventory_slot"
	// ContainerEventClose 表示服务端关闭窗口。
	ContainerEventClose ContainerEventKind = "close"
)

// ContainerEvent 是一个完整的下行窗口包。Packet 保留原始包名。
// 按 Kind 和 Has 字段区分缺省值与合法的零编号。Items 为全量内容，Item 为单槽物品，
// CarriedItem 只在全量同步和光标更新时有效。Title 统一为 JSON 文本组件。
type ContainerEvent struct {
	Kind          ContainerEventKind
	Packet        string
	WindowID      int32
	HasWindowID   bool
	InventoryType int32
	// 1.8 到 1.13.2 使用字符串类型。1.7 的窗口使用数字类型和独立的标题标志。
	LegacyType       string
	UseProvidedTitle bool
	SlotCount        int32
	EntityID         int32
	StateID          int32
	HasStateID       bool
	Slot             int32
	HasSlot          bool
	Title            json.RawMessage
	Item             ContainerItem
	Items            []ContainerItem
	CarriedItem      ContainerItem
}

// StateFor 返回本次回写可用于当前窗口的状态编号。调用方必须按接收顺序传入同一轮窗口的事件。
// 旧版光标回写用 -1 代替窗口编号，仍可能推进当前窗口状态。直接背包更新不参与窗口事务。
func (e ContainerEvent) StateFor(activeWindowID int32) (int32, bool) {
	if !e.HasStateID || !e.HasWindowID || activeWindowID < 0 {
		return 0, false
	}
	switch e.Kind {
	case ContainerEventItems, ContainerEventSlot:
		if e.WindowID == activeWindowID {
			return e.StateID, true
		}
	case ContainerEventCursor:
		if e.WindowID == -1 {
			return e.StateID, true
		}
	}
	return 0, false
}

// DecodeContainerEvent 严格解码不含包号的 play 下行窗口包体。
// 未知包名返回 known=false。已识别的包若出错则返回零值事件，调用方可用 errors.Is 区分原因。
func (v *VersionedConn) DecodeContainerEvent(name string, body []byte) (ContainerEvent, bool, error) {
	e := ContainerEvent{Packet: name}
	switch name {
	case "open_window":
		e.Kind = ContainerEventOpen
	case "open_horse_window":
		e.Kind = ContainerEventOpenHorse
	case "window_items":
		e.Kind = ContainerEventItems
	case "set_slot":
		e.Kind = ContainerEventSlot
	case "set_cursor_item":
		e.Kind = ContainerEventCursor
	case "set_player_inventory":
		e.Kind = ContainerEventInventorySlot
	case "close_window":
		e.Kind = ContainerEventClose
	default:
		return ContainerEvent{}, false, nil
	}
	if v == nil || !payloadRegistry(v.Reg, v.Protocol) {
		return ContainerEvent{}, true, ErrPayloadProtocol
	}
	if _, ok := v.Reg.PacketID("play", "toClient", name); !ok {
		return ContainerEvent{}, true, ErrPayloadProtocol
	}
	r := wire.NewReader(body)
	err := e.read(v, r, body)
	if err = containerReadError(r, err); err != nil {
		return ContainerEvent{}, true, fmt.Errorf("协议 %d %s: %w", v.Protocol, name, err)
	}
	return e, true, nil
}

func containerReadError(r *wire.Reader, err error) error {
	if errors.Is(r.Err(), wire.ErrBufferUnderflow) || errors.Is(err, wire.ErrBufferUnderflow) {
		return ErrContainerTruncated
	}
	if err != nil {
		return err
	}
	if r.Err() != nil {
		return ErrContainerField
	}
	if r.Remaining() != 0 {
		return ErrContainerTrailing
	}
	return nil
}

func (e *ContainerEvent) read(v *VersionedConn, r *wire.Reader, body []byte) error {
	features := profile.For(v.Protocol)
	var err error
	switch e.Kind {
	case ContainerEventCursor:
		e.CarriedItem, err = v.readContainerItem(r, body)
		return err
	case ContainerEventInventorySlot:
		e.HasSlot = true
		e.Slot = r.VarInt()
		if e.Slot < 0 {
			return ErrContainerField
		}
		e.Item, err = v.readContainerItem(r, body)
		return err
	}

	e.HasWindowID = true
	switch {
	case e.Kind == ContainerEventOpen && v.Protocol >= 477 || features.WideContainerID:
		e.WindowID = r.VarInt()
	case e.Kind == ContainerEventSlot:
		// 766、767 的 ContainerID 虽声明为 u8，原版 set_slot 仍以有符号字节传递 -1、-2。
		e.WindowID = int32(int8(r.Byte()))
	default:
		e.WindowID = int32(r.Byte())
	}
	if e.WindowID < 0 && !(e.Kind == ContainerEventSlot && !features.WideContainerID && e.WindowID >= -2) {
		return ErrContainerField
	}
	switch e.Kind {
	case ContainerEventClose:
		return nil
	case ContainerEventOpen:
		if v.Protocol < 477 {
			return e.readLegacyOpen(v.Protocol, r)
		}
		e.InventoryType = r.VarInt()
		if e.InventoryType < 0 {
			return ErrContainerField
		}
		if !features.NBTChat {
			raw := r.String(32767)
			if !validEntityJSONComponent(raw) {
				return ErrContainerField
			}
			e.Title = json.RawMessage(raw)
		} else {
			tag := nbt.ReadTagged(r, false)
			if tag == nil || r.Err() != nil {
				return ErrContainerField
			}
			e.Title, err = json.Marshal(tag)
			if err != nil {
				return ErrContainerField
			}
		}
		return nil
	case ContainerEventOpenHorse:
		e.SlotCount, e.EntityID = r.VarInt(), r.Int32()
		if e.SlotCount < 0 {
			return ErrContainerField
		}
		return nil
	}

	e.HasStateID = features.StateID
	if e.HasStateID {
		e.StateID = r.VarInt()
		if e.StateID < 0 {
			return ErrContainerField
		}
	}
	if e.Kind == ContainerEventItems {
		// 1.17 及以前没有全量光标槽，数量是有符号短整数。
		var n int32
		if e.HasStateID {
			n = r.VarInt()
		} else {
			n = int32(r.Int16())
		}
		// 除去最后的光标物品，每槽至少占一个字节。单槽索引是有符号短整数。
		if n < 0 || n > 1<<15 {
			return ErrContainerField
		}
		if int(n) > r.Remaining() || e.HasStateID && int(n) == r.Remaining() {
			return ErrContainerTruncated
		}
		e.Items = make([]ContainerItem, n)
		for i := range e.Items {
			e.Items[i], err = v.readContainerItem(r, body)
			if err != nil {
				return err
			}
		}
		if e.HasStateID {
			e.CarriedItem, err = v.readContainerItem(r, body)
		}
		return err
	}
	e.HasSlot = true
	e.Slot = int32(r.Int16())
	switch e.WindowID {
	case -1:
		if e.Slot != -1 {
			return ErrContainerField
		}
		e.Kind = ContainerEventCursor
		e.CarriedItem, err = v.readContainerItem(r, body)
		return err
	case -2:
		e.Kind = ContainerEventInventorySlot
	}
	if e.Slot < 0 {
		return ErrContainerField
	}
	e.Item, err = v.readContainerItem(r, body)
	return err
}

// 1.7 标题是纯文本，转成 JSON 字符串。后续版本保留原始文本组件。
func (e *ContainerEvent) readLegacyOpen(protocol int32, r *wire.Reader) error {
	if protocol <= 5 {
		e.InventoryType = int32(r.Byte())
		e.Title, _ = json.Marshal(r.String(32))
		e.SlotCount = int32(r.Byte())
		switch r.Byte() {
		case 0:
		case 1:
			e.UseProvidedTitle = true
		default:
			return ErrContainerField
		}
		if e.InventoryType == 11 {
			e.EntityID = r.Int32()
		}
		return nil
	}
	e.LegacyType = r.String(32)
	title := r.String(32767)
	if e.LegacyType == "" || !validEntityJSONComponent(title) {
		return ErrContainerField
	}
	e.Title = json.RawMessage(title)
	e.SlotCount = int32(r.Byte())
	if e.LegacyType == "EntityHorse" {
		e.EntityID = r.Int32()
	}
	return nil
}
