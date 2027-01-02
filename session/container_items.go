package session

import (
	"bytes"
	"errors"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// ContainerItem 是窗口中的一组物品，零值为空槽。765 及以前使用 NBT，766 起使用组件补丁。
type ContainerItem struct {
	ItemID int32
	// Damage 保存 1.7 至 1.12.2 的物品数据值。
	Damage            int16
	Count             int32
	NBT               map[string]any
	Components        []ContainerComponent
	RemovedComponents []string
}

// ContainerComponent 用当前协议的组件名标识补丁。Data 仅包含组件值的原始编码，
// 不含类型编号，独立于收包缓冲区。770 起点击时由调用方提供 Hash，零也是有效哈希。
type ContainerComponent struct {
	Type string
	Data []byte
	Hash *int32
}

// Empty 报告槽位中是否没有物品。
func (item ContainerItem) Empty() bool { return item.Count == 0 }

func (item ContainerItem) zero() bool {
	return item.Empty() && item.ItemID == 0 && item.Damage == 0 && item.NBT == nil && len(item.Components)+len(item.RemovedComponents) == 0
}

func (v *VersionedConn) readContainerItem(r *wire.Reader, body []byte) (ContainerItem, error) {
	var item ContainerItem
	features := profile.For(v.Protocol)
	if features.Slots != profile.Components {
		layout := features.Slots
		if layout < profile.Present {
			item.ItemID = int32(r.Int16())
			if item.ItemID == -1 {
				item.ItemID = 0
				return item, nil
			}
		} else {
			switch r.Byte() {
			case 0:
				return item, nil
			case 1:
			default:
				return item, ErrContainerItem
			}
			item.ItemID = r.VarInt()
		}
		item.Count = int32(int8(r.Byte()))
		if item.ItemID < 0 || item.Count <= 0 {
			return item, ErrContainerItem
		}
		if layout < profile.FlatID {
			item.Damage = r.Int16()
		}
		var tag any
		if layout == profile.CompressedNBT {
			tag = nbt.ReadCompressed(r)
		} else {
			tag = nbt.ReadTagged(r, !features.AnonymousNBT)
		}
		if tag != nil {
			var ok bool
			item.NBT, ok = tag.(map[string]any)
			if !ok {
				return item, ErrContainerItem
			}
		}
		if r.Err() != nil {
			return item, ErrContainerItem
		}
		return item, nil
	}
	if profile.ByteComponentCount(v.Protocol) {
		item.Count = int32(int8(r.Byte()))
	} else {
		item.Count = r.VarInt()
	}
	if r.Err() != nil || item.Count < 0 {
		return item, ErrContainerItem
	}
	if item.Empty() {
		return item, nil
	}
	item.ItemID = r.VarInt()
	return v.readComponents(r, body, item, false)
}

func (v *VersionedConn) readClickItem(r *wire.Reader, body []byte) (ContainerItem, error) {
	if !profile.For(v.Protocol).HashedClick {
		return v.readContainerItem(r, body)
	}
	switch r.Byte() {
	case 0:
		return ContainerItem{}, nil
	case 1:
	default:
		return ContainerItem{}, ErrContainerItem
	}
	item := ContainerItem{ItemID: r.VarInt(), Count: r.VarInt()}
	if item.Count <= 0 {
		return ContainerItem{}, ErrContainerItem
	}
	return v.readComponents(r, body, item, true)
}

func (v *VersionedConn) readComponents(r *wire.Reader, body []byte, item ContainerItem, hashed bool) (ContainerItem, error) {
	// Slot 先发两个计数。HashedSlot 将移除数放在新增的哈希序列之后。
	added := r.VarInt()
	var removed int32
	if !hashed || added == 0 {
		removed = r.VarInt()
	}
	if r.Err() != nil || item.ItemID < 0 || added < 0 || removed < 0 {
		return item, ErrContainerItem
	}
	if added == 0 && removed == 0 {
		return item, nil
	}
	branches, err := componentBranches(v.Reg)
	if err != nil {
		return item, err
	}
	if int64(added)+int64(removed) > int64(len(branches)) {
		return item, ErrContainerItem
	}
	seen := make(map[string]bool)
	readType := func() (string, error) {
		raw, err := schema.Read(v.Reg, schema.Native("SlotComponentType"), r, nil)
		if err != nil {
			return "", ErrContainerItem
		}
		name, ok := raw.(string)
		if _, known := branches[name]; !ok || !known {
			return "", ErrUnknownSlotComponent
		}
		if seen[name] {
			return "", ErrContainerItem
		}
		seen[name] = true
		return name, nil
	}
	for i := int32(0); i < added; i++ {
		name, err := readType()
		if err != nil {
			return item, err
		}
		component := ContainerComponent{Type: name}
		if hashed {
			n := r.Int32()
			if r.Err() != nil {
				return item, ErrContainerItem
			}
			component.Hash = &n
		} else {
			start := r.Offset()
			if err := consumeComponent(v.Reg, branches[name], r); err != nil {
				return item, err
			}
			component.Data = bytes.Clone(body[start:r.Offset()])
		}
		item.Components = append(item.Components, component)
	}
	if hashed && added > 0 {
		removed = r.VarInt()
		if r.Err() != nil || removed < 0 || int64(added)+int64(removed) > int64(len(branches)) {
			return item, ErrContainerItem
		}
	}
	for i := int32(0); i < removed; i++ {
		name, err := readType()
		if err != nil {
			return item, err
		}
		item.RemovedComponents = append(item.RemovedComponents, name)
	}
	return item, nil
}

// 由协议表选择组件值布局。未知类型没有长度前缀，不能猜成空值继续读下一槽。
func componentBranches(reg *schema.Registry) (map[string]schema.Type, error) {
	ty, _ := reg.Lookup("SlotComponent")
	c, ok := ty.(*schema.Container)
	if !ok || len(c.Fields) != 2 || c.Fields[1].Name != "data" {
		return nil, ErrContainerItem
	}
	values, ok := c.Fields[1].Type.(*schema.Switch)
	if !ok || values.CompareTo != "type" {
		return nil, ErrContainerItem
	}
	return values.Fields, nil
}

func consumeComponent(reg *schema.Registry, ty schema.Type, r *wire.Reader) error {
	value, err := schema.Read(reg, ty, r, nil)
	// 嵌套集合可以在实际读取前按长度拒绝截断数据，此时 Reader 本身尚未记录错误。
	if errors.Is(err, wire.ErrBufferUnderflow) {
		return ErrContainerTruncated
	}
	if err != nil || r.Err() != nil || value == nil && ty == schema.Native("anonymousNbt") {
		return ErrContainerItem
	}
	return nil
}

func (v *VersionedConn) writeClickItem(w *wire.Writer, item ContainerItem) error {
	features := profile.For(v.Protocol)
	if item.Count < 0 || item.ItemID < 0 || item.Damage != 0 && (features.Slots >= profile.FlatID || item.Empty()) {
		return ErrContainerItem
	}
	if item.Empty() && !item.zero() {
		return ErrContainerItem
	}
	switch {
	case features.Slots != profile.Components:
		if len(item.Components)+len(item.RemovedComponents) != 0 || item.Count > 127 {
			return ErrContainerItem
		}
		layout := features.Slots
		if layout < profile.Present {
			if item.Empty() {
				w.Int16(-1)
				return nil
			}
			if item.ItemID > 32767 {
				return ErrContainerItem
			}
			w.Int16(int16(item.ItemID))
		} else {
			w.Bool(!item.Empty())
			if item.Empty() {
				return nil
			}
			w.VarInt(item.ItemID)
		}
		w.Byte(byte(item.Count))
		if layout < profile.FlatID {
			w.Int16(item.Damage)
		}
		if layout == profile.CompressedNBT {
			if item.NBT == nil {
				w.Int16(-1)
				return nil
			}
			if err := nbt.WriteCompressed(w, item.NBT); err != nil {
				return ErrContainerItem
			}
			return nil
		}
		if item.NBT == nil {
			w.Byte(0)
		} else if err := nbt.WriteTagged(w, item.NBT, !features.AnonymousNBT); err != nil {
			return ErrContainerItem
		}
		return nil
	case item.NBT != nil:
		return ErrContainerItem
	case features.HashedClick:
		// 只有点击变更与光标使用 Option<HashedSlot>。下行仍为完整 Slot。
		w.Bool(!item.Empty())
		if item.Empty() {
			return nil
		}
		w.VarInt(item.ItemID)
		w.VarInt(item.Count)
	default:
		if profile.ByteComponentCount(v.Protocol) {
			if item.Count > 127 {
				return ErrContainerItem
			}
			w.Byte(byte(item.Count))
		} else {
			w.VarInt(item.Count)
		}
		if item.Empty() {
			return nil
		}
		w.VarInt(item.ItemID)
	}
	return v.writeContainerComponents(w, item)
}

func (v *VersionedConn) writeContainerComponents(w *wire.Writer, item ContainerItem) error {
	hashed := profile.For(v.Protocol).HashedClick
	added, removed := len(item.Components), len(item.RemovedComponents)
	w.VarInt(int32(added))
	if !hashed {
		w.VarInt(int32(removed))
	}
	if added == 0 && removed == 0 {
		if hashed {
			w.VarInt(0)
		}
		return nil
	}
	branches, err := componentBranches(v.Reg)
	if err != nil {
		return err
	}
	if added+removed > len(branches) {
		return ErrContainerItem
	}
	seen := make(map[string]bool, added+removed)
	writeType := func(name string) error {
		if seen[name] {
			return ErrContainerItem
		}
		seen[name] = true
		if _, ok := branches[name]; !ok {
			return ErrUnknownSlotComponent
		}
		if err := schema.Write(v.Reg, schema.Native("SlotComponentType"), name, w, nil); err != nil {
			return ErrUnknownSlotComponent
		}
		return nil
	}
	for _, component := range item.Components {
		if err := writeType(component.Type); err != nil {
			return err
		}
		if hashed {
			if component.Hash == nil {
				return ErrContainerHashRequired
			}
			w.Int32(*component.Hash)
			continue
		}
		if component.Hash != nil {
			return ErrContainerItem
		}
		r := wire.NewReader(component.Data)
		if err := consumeComponent(v.Reg, branches[component.Type], r); err != nil || r.Remaining() != 0 {
			return ErrContainerItem
		}
		w.Write(component.Data)
	}
	if hashed {
		w.VarInt(int32(removed))
	}
	for _, name := range item.RemovedComponents {
		if err := writeType(name); err != nil {
			return err
		}
	}
	return nil
}
