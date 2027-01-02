package session

import (
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// 原版 ServerboundContainerClickPacket 将变化槽位限制为 128 条。
const maxChangedSlots = 128

// ContainerChange 表示客户端预测点击后 Location 槽位中的物品。
type ContainerChange struct {
	Location int16
	Item     ContainerItem
}

// ContainerClick 是一次点击请求。StateID 来自服务端，ChangedSlots 和 CarriedItem 是本地预测。
type ContainerClick struct {
	WindowID, StateID int32
	// 1.16.5 及以前只发送交易号和点击结果，不提供状态号、变化列表或预测光标。
	TransactionID int16
	ClickedItem   ContainerItem
	Slot          int16
	MouseButton   int8
	Mode          ClickMode
	ChangedSlots  []ContainerChange
	CarriedItem   ContainerItem
}

func (c ContainerClick) validHeader() bool {
	return c.WindowID >= 0 && c.StateID >= 0 && (c.Slot >= -1 || c.Slot == -999) && c.Mode >= ClickNormal && c.Mode <= ClickDoubleClick
}

// DecodeContainerClick 供测试对端严格解码已剥去包号的上行 window_click 包体。
// 770 起只读出组件哈希，不能从点击回声还原组件值。
func (v *VersionedConn) DecodeContainerClick(body []byte) (ContainerClick, error) {
	if v == nil || !payloadRegistry(v.Reg, v.Protocol) {
		return ContainerClick{}, ErrPayloadProtocol
	}
	if _, ok := v.Reg.PacketID("play", "toServer", "window_click"); !ok {
		return ContainerClick{}, ErrPayloadProtocol
	}
	r := wire.NewReader(body)
	var click ContainerClick
	f := profile.For(v.Protocol)
	if f.WideContainerID {
		click.WindowID = r.VarInt()
	} else {
		click.WindowID = int32(r.Byte())
	}
	if f.StateID {
		click.StateID = r.VarInt()
	}
	click.Slot = r.Int16()
	click.MouseButton = int8(r.Byte())
	if f.Transaction {
		click.TransactionID = r.Int16()
	}
	if f.StateID {
		click.Mode = ClickMode(r.VarInt())
	} else {
		click.Mode = ClickMode(int8(r.Byte()))
	}
	if f.Transaction {
		if !click.validHeader() {
			return ContainerClick{}, containerReadError(r, ErrContainerField)
		}
		var err error
		click.ClickedItem, err = v.readContainerItem(r, body)
		if err = containerReadError(r, err); err != nil {
			return ContainerClick{}, err
		}
		return click, nil
	}
	n := r.VarInt()
	if r.Err() != nil || !click.validHeader() || n < 0 || n > maxChangedSlots {
		return ContainerClick{}, containerReadError(r, ErrContainerField)
	}
	seen := make(map[int16]bool, n)
	for i := int32(0); i < n; i++ {
		at := r.Int16()
		if r.Err() != nil || at < 0 || seen[at] {
			return ContainerClick{}, containerReadError(r, ErrContainerField)
		}
		seen[at] = true
		item, err := v.readClickItem(r, body)
		if err != nil || r.Err() != nil {
			return ContainerClick{}, containerReadError(r, err)
		}
		click.ChangedSlots = append(click.ChangedSlots, ContainerChange{Location: at, Item: item})
	}
	cursor, err := v.readClickItem(r, body)
	if err = containerReadError(r, err); err != nil {
		return ContainerClick{}, err
	}
	click.CarriedItem = cursor
	return click, nil
}

// SendContainerClick 编码一次完整点击。返回成功只表示本地入队，不推断物品是否已经转移。
func (v *VersionedConn) SendContainerClick(click ContainerClick) error {
	if !click.validHeader() || len(click.ChangedSlots) > maxChangedSlots {
		return ErrContainerField
	}
	w, err := v.containerHeader("window_click", click.WindowID)
	if err != nil {
		return err
	}
	f := profile.For(v.Protocol)
	if !f.StateID && click.StateID != 0 {
		return ErrContainerField
	}
	if f.Transaction {
		if len(click.ChangedSlots) != 0 || !click.CarriedItem.zero() {
			return ErrContainerField
		}
		w.Int16(click.Slot)
		w.Byte(byte(click.MouseButton))
		w.Int16(click.TransactionID)
		w.Byte(byte(click.Mode))
		if err := v.writeClickItem(w, click.ClickedItem); err != nil {
			return err
		}
		return v.sendAt(v.Protocol, StatePlay, w.Bytes())
	}
	if click.TransactionID != 0 || !click.ClickedItem.zero() {
		return ErrContainerField
	}
	if f.StateID {
		w.VarInt(click.StateID)
	}
	w.Int16(click.Slot)
	w.Byte(byte(click.MouseButton))
	if f.StateID {
		w.VarInt(int32(click.Mode))
	} else {
		w.Byte(byte(click.Mode))
	}
	w.VarInt(int32(len(click.ChangedSlots)))
	seen := make(map[int16]bool, len(click.ChangedSlots))
	for _, change := range click.ChangedSlots {
		if change.Location < 0 || seen[change.Location] {
			return ErrContainerField
		}
		seen[change.Location] = true
		w.Int16(change.Location)
		if err := v.writeClickItem(w, change.Item); err != nil {
			return err
		}
	}
	if err := v.writeClickItem(w, click.CarriedItem); err != nil {
		return err
	}
	return v.sendAt(v.Protocol, StatePlay, w.Bytes())
}

// CloseContainer 发送关闭窗口请求。768 起可以使用完整的 VarInt 编号。
func (v *VersionedConn) CloseContainer(windowID int32) error {
	w, err := v.containerHeader("close_window", windowID)
	if err != nil {
		return err
	}
	return v.sendAt(v.Protocol, StatePlay, w.Bytes())
}

func (v *VersionedConn) containerHeader(name string, id int32) (*wire.Writer, error) {
	if !payloadRegistry(v.Reg, v.Protocol) {
		return nil, ErrPayloadProtocol
	}
	features := profile.For(v.Protocol)
	if id < 0 || !features.WideContainerID && id > 255 {
		return nil, ErrContainerField
	}
	packet, ok := v.Reg.PacketID("play", "toServer", name)
	if !ok {
		return nil, ErrPayloadProtocol
	}
	w := wire.NewWriterCap(32)
	w.VarInt(packet)
	if features.WideContainerID {
		w.VarInt(id)
	} else {
		w.Byte(byte(id))
	}
	return w, nil
}

// 以下转换只用于已发布的 WindowClick 输入。组件计数由实际列表长度生成，
// 避免把调用方复用的服务端字段表改写成另一版本的格式。
func (v *VersionedConn) legacyClickItem(m map[string]any) (ContainerItem, error) {
	var item ContainerItem
	if m == nil || m["present"] == false {
		return item, nil
	}
	features := profile.For(v.Protocol)
	if features.Slots < profile.Present {
		if id, ok := slotNumber(m["blockId"]); ok && id == -1 {
			return item, nil
		}
		if id, ok := slotNumber(m["itemId"]); ok && id == -1 {
			return item, nil
		}
	}
	count, ok := slotNumber(m["itemCount"])
	if !ok {
		return item, ErrContainerItem
	}
	if count == 0 || count < 0 && features.HashedClick {
		return item, nil
	}
	item.Count = count
	item.ItemID, ok = slotNumber(m["itemId"])
	if !ok && features.Slots < profile.FlatID {
		item.ItemID, ok = slotNumber(m["blockId"])
	}
	if raw := m["itemDamage"]; raw != nil {
		damage, valid := slotNumber(raw)
		if !valid || damage < -32768 || damage > 32767 {
			return item, ErrContainerItem
		}
		item.Damage = int16(damage)
	}
	if !ok || item.ItemID < 0 || count < 0 {
		return item, ErrContainerItem
	}
	if value := m["nbtData"]; value != nil {
		item.NBT, ok = value.(map[string]any)
		if !ok {
			return item, ErrContainerItem
		}
	}
	for _, field := range []string{"components", "removeComponents"} {
		if m[field] == nil {
			continue
		}
		list, ok := m[field].([]any)
		if !ok {
			return item, ErrContainerItem
		}
		branches, err := componentBranches(v.Reg)
		if err != nil {
			return item, err
		}
		if len(list) > len(branches) {
			return item, ErrContainerItem
		}
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok {
				return item, ErrContainerItem
			}
			name, ok := entry["type"].(string)
			if !ok {
				id, ok := slotNumber(entry["type"])
				if !ok || id < 0 {
					return item, ErrUnknownSlotComponent
				}
				value, err := schema.Read(v.Reg, schema.Native("SlotComponentType"), wire.NewReader(wire.AppendVarInt(nil, id)), nil)
				if err != nil {
					return item, ErrUnknownSlotComponent
				}
				name, _ = value.(string)
			}
			ty, ok := branches[name]
			if !ok {
				return item, ErrUnknownSlotComponent
			}
			if field == "removeComponents" {
				item.RemovedComponents = append(item.RemovedComponents, name)
				continue
			}
			component := ContainerComponent{Type: name}
			if features.HashedClick {
				hash, ok := slotNumber(entry["hash"])
				if !ok {
					return item, ErrContainerHashRequired
				}
				component.Hash = &hash
			} else {
				data, err := v.legacyComponentData(ty, entry["data"])
				if err != nil {
					return item, err
				}
				component.Data = data
			}
			item.Components = append(item.Components, component)
		}
	}
	return item, nil
}

// 动态入口的 JSON 数值可能是 float64。通用编码器对不匹配的标量允许写默认值，
// 点击预测则要求保留原值，否则即使物品数量相同，物品组件也会与服务端不一致。
func (v *VersionedConn) legacyComponentData(ty schema.Type, data any) ([]byte, error) {
	if data == nil && ty != schema.Native("void") {
		return nil, ErrContainerItem
	}
	scalar := ty
	if mapper, ok := ty.(*schema.Mapper); ok {
		if _, symbolic := data.(string); !symbolic {
			scalar = mapper.Type
		}
	}
	switch scalar {
	case schema.Native("varint"), schema.Native("i32"):
		n, ok := slotNumber(data)
		if !ok {
			return nil, ErrContainerItem
		}
		data = n
	case schema.Native("bool"):
		if _, ok := data.(bool); !ok {
			return nil, ErrContainerItem
		}
	case schema.Native("string"):
		if _, ok := data.(string); !ok {
			return nil, ErrContainerItem
		}
	}
	w := wire.NewWriter()
	if err := schema.Write(v.Reg, ty, data, w, nil); err != nil {
		return nil, ErrContainerItem
	}
	return w.Bytes(), nil
}

func slotNumber(value any) (int32, bool) {
	// 旧入口也用于 JSON 解码得到的数值，不能静默截断小数或溢出。
	switch n := value.(type) {
	case float32:
		return int32(n), float32(int32(n)) == n
	case float64:
		return int32(n), float64(int32(n)) == n
	default:
		return blockInt(value)
	}
}
