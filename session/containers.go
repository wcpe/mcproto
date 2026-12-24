package session

import "fmt"

// 容器与物品操作：窗口点击、快捷栏切换、方块放置、创造模式物品设置。
// slot 编码形态由 schema 数据驱动（present bool + 条件 itemId/itemCount/nbtData）。

// EmptySlot 空槽位值形态。
// 763-765 以 present=false 表示空槽；766-769 的 Slot 以 itemCount=0 作为
// switch 判别并在真分支才写 itemId，故同时给出 itemCount=0；770+ 的
// Option<HashedSlot> 由调用方按 nil 写 option=false。
func EmptySlot() map[string]any {
	return map[string]any{"present": false, "itemCount": int64(0)}
}

// ItemSlot 物品槽位值形态（nbtData nil 为无 nbt）。
func ItemSlot(itemID int32, count int8, nbt any) map[string]any {
	return map[string]any{
		"present":   true,
		"itemId":    int64(itemID),
		"itemCount": int64(count),
		"nbtData":   nbt,
	}
}

// PlaceBlock 方块放置/方块交互（use_item_on：主手对 location 方向 direction 点击）。
func (v *VersionedConn) PlaceBlock(hand int32, x, y, z int32, direction int32, cursorX, cursorY, cursorZ float32, insideBlock bool, sequence int32) error {
	return v.SendPlay("block_place", map[string]any{
		"hand":        int64(hand),
		"location":    PosValue(x, y, z),
		"direction":   int64(direction),
		"cursorX":     cursorX,
		"cursorY":     cursorY,
		"cursorZ":     cursorZ,
		"insideBlock": insideBlock,
		// worldBorderHit 为 768+ 新增字段；旧版本 schema 无此字段时编码器忽略多余键。
		"worldBorderHit": false,
		"sequence":       int64(sequence),
	})
}

// ClickMode 容器点击模式。
type ClickMode int32

const (
	ClickNormal      ClickMode = 0 // 普通点击/拖拽结束
	ClickShift       ClickMode = 1 // shift 点击
	ClickHotbar      ClickMode = 2 // 热键栏交换
	ClickMiddle      ClickMode = 3 // 中键（创造克隆）
	ClickThrow       ClickMode = 4 // 丢出
	ClickDrag        ClickMode = 5 // 拖拽
	ClickDoubleClick ClickMode = 6 // 双击聚拢
)

// ChangedSlot 窗口点击后的槽位变更回声。
type ChangedSlot struct {
	Location int16
	Item     map[string]any // EmptySlot/ItemSlot 形态
}

// WindowClick 容器窗口点击。
// changedSlots 通常回声服务器同步状态（压测可传空）；cursorItem 为鼠标持有物。
func (v *VersionedConn) WindowClick(windowID uint8, stateID int32, slot int16, mouseButton int8, mode ClickMode, changedSlots []ChangedSlot, cursorItem map[string]any) error {
	arr := make([]any, len(changedSlots))
	for i, cs := range changedSlots {
		item := any(cs.Item)
		if v.Protocol >= 770 && emptyWindowSlot(cs.Item) {
			item = nil
		}
		arr[i] = map[string]any{
			"location": int64(cs.Location),
			"item":     item,
		}
	}
	cursor := any(cursorItem)
	if v.Protocol >= 770 && emptyWindowSlot(cursorItem) {
		cursor = nil
	}
	return v.SendPlay("window_click", map[string]any{
		"windowId":     int64(windowID),
		"stateId":      int64(stateID),
		"slot":         int64(slot),
		"mouseButton":  int64(mouseButton),
		"mode":         int64(mode),
		"changedSlots": arr,
		"cursorItem":   cursor,
	})
}

// emptyWindowSlot 判断槽位形态是否为空。770+ 的 window_click 使用
// Option<HashedSlot>，空槽必须写 option=false；旧版本仍传 EmptySlot()。
func emptyWindowSlot(item map[string]any) bool {
	if item == nil {
		return true
	}
	if present, ok := item["present"].(bool); ok && !present {
		return true
	}
	if count, ok := item["itemCount"]; ok {
		if n, ok := slotCount(count); ok {
			return n <= 0
		}
	}
	return false
}

func slotCount(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}

// SetHeldItem 切换主手快捷栏槽位（0-8）。
func (v *VersionedConn) SetHeldItem(slot int16) error {
	return v.SendPlay("held_item_slot", map[string]any{"slotId": int64(slot)})
}

// SetCreativeSlot 创造模式设置物品到槽位（含鼠标 -1）。
func (v *VersionedConn) SetCreativeSlot(slot int16, item map[string]any) error {
	return v.SendPlay("set_creative_slot", map[string]any{
		"slot": int64(slot),
		"item": item,
	})
}

// CloseWindow 关闭容器窗口。
func (v *VersionedConn) CloseWindow(windowID uint8) error {
	return v.SendPlay("close_window", map[string]any{"windowId": int64(windowID)})
}

// CraftRecipe 合成请求（recipe book 路径——自动化合成的 vanilla 标准方式）。
// recipe 版本分歧显著：763 为 string 标识符，768+ 为 varint 配方索引——
// 双键齐发由编码器按 schema 取舍，调用方须传版本对应类型（string 或 int64）。
func (v *VersionedConn) CraftRecipe(windowID uint8, recipe any, makeAll bool) error {
	values := map[string]any{
		"windowId": int64(windowID),
		"makeAll":  makeAll,
	}
	switch r := recipe.(type) {
	case string:
		values["recipe"] = r
	case int64:
		values["recipeId"] = r
	case int32:
		values["recipeId"] = int64(r)
	default:
		return fmt.Errorf("recipe 类型 %T 不支持——763 用 string 标识符、768+ 用 int64 索引", recipe)
	}
	return v.SendPlay("craft_recipe_request", values)
}

// SelectTrade 村民交易选择（ merchant 窗口开启后选定交易索引）。
func (v *VersionedConn) SelectTrade(index int32) error {
	return v.SendPlay("select_trade", map[string]any{"slot": int64(index)})
}

// EnchantItem 附魔台附魔选择（button 0-2 对应三档附魔选项）。
// schema 历史命名 enchant_item 即 container button click。
func (v *VersionedConn) EnchantItem(windowID uint8, button int8) error {
	return v.SendPlay("enchant_item", map[string]any{
		"windowId":    int64(windowID),
		"enchantment": int64(button),
	})
}
