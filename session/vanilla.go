package session

import (
	"fmt"

	"github.com/wcpe/mcproto/profile"
)

// 原版客户端操作面：play 态 serverbound 包族的语义封装。
// 字段按各版本 schema 的并集发送——解释器只写当前版本存在的字段，额外键被忽略；
// 版本专属包经 SendPlayIfSupported 明确拒绝而不是静默丢弃。

// SendPlayIfSupported 在当前协议存在该 serverbound 包时发送，否则返回明确错误。
func (v *VersionedConn) SendPlayIfSupported(name string, values map[string]any) error {
	if _, ok := v.Reg.PacketID("play", "toServer", name); !ok {
		return fmt.Errorf("%w: 协议 %d 无 serverbound 包 %s", profile.ErrUnsupported, v.Protocol, name)
	}
	return v.SendPlay(name, values)
}

// ===== 自动应答与客户端状态 =====

// ConfirmTeleport 仅确认传送序号。26.3 起须改用带绝对姿态的 ConfirmPosition。
// 必须使用服务端下发的 teleportId；伪造 id 会被原版服务器按非法移动断开。
func (v *VersionedConn) ConfirmTeleport(id int32) error {
	if profile.For(v.Protocol).TeleportPose {
		return fmt.Errorf("协议 %d 确认传送需要绝对姿态，请使用 ConfirmPosition", v.Protocol)
	}
	return v.sendTeleportConfirm(id, nil)
}

// KeepAlive 应答服务端保活；Run 循环已自动处理，此方法供自定义读循环使用。
// 必须原样回传服务端 challenge；主动发送不存在的 id 会被原版服务器按超时断开。
func (v *VersionedConn) KeepAlive(id int64) error {
	return v.SendPlay("keep_alive", map[string]any{"keepAliveId": id})
}

// Pong 应答服务端 ping。
func (v *VersionedConn) Pong(id int64) error {
	return v.SendPlayIfSupported("pong", map[string]any{"id": id})
}

// ChunkBatchReceived 报告本 tick 可接收的区块数，释放服务端流控窗口。
func (v *VersionedConn) ChunkBatchReceived(chunksPerTick float32) error {
	return v.SendPlayIfSupported("chunk_batch_received", map[string]any{"chunksPerTick": chunksPerTick})
}

// TickEnd 标记本客户端 tick 结束（768+）。
func (v *VersionedConn) TickEnd() error {
	return v.SendPlayIfSupported("tick_end", nil)
}

// PlayerLoaded 上报玩家已加载完成（769+）。
func (v *VersionedConn) PlayerLoaded() error {
	return v.SendPlayIfSupported("player_loaded", nil)
}

// CookieResponse 回应 play 态 cookie_request（766+）；value 为 nil 表示无 cookie。
func (v *VersionedConn) CookieResponse(key string, value []byte) error {
	var payload any
	if value != nil {
		payload = value
	}
	return v.SendPlayIfSupported("cookie_response", map[string]any{"key": key, "value": payload})
}

// MessageAcknowledgement 确认已处理的签名聊天消息数量。
func (v *VersionedConn) MessageAcknowledgement(count int32) error {
	if v.Protocol == 760 {
		return fmt.Errorf("%w: 协议 760 需要带签名历史的确认，无法只发计数", profile.ErrUnsupported)
	}
	return v.SendPlay("message_acknowledgement", map[string]any{"count": int64(count)})
}

// ChatSessionUpdate 上报聊天签名会话公钥（publicKey/signature 形态随版本）。
func (v *VersionedConn) ChatSessionUpdate(sessionUUID [16]byte, expireTime int64, publicKey, signature any) error {
	return v.SendPlay("chat_session_update", map[string]any{
		"sessionUUID": sessionUUID, "expireTime": expireTime,
		"publicKey": publicKey, "signature": signature,
	})
}

// ClientSettings 是原版客户端设置。ParticleStatus 仅 774+ 存在。
type ClientSettings struct {
	Locale              string
	ViewDistance        int8
	ChatFlags           int32
	ChatColors          bool
	SkinParts           uint8
	MainHand            int32
	EnableTextFiltering bool
	EnableServerListing bool
	ParticleStatus      int32
}

// SendClientSettings 上报客户端设置（语言/视距/聊天/皮肤部件/主手等）。
func (v *VersionedConn) SendClientSettings(s ClientSettings) error {
	return v.SendPlay("settings", map[string]any{
		"locale": s.Locale, "viewDistance": s.ViewDistance,
		"chatFlags": int64(s.ChatFlags), "chatColors": s.ChatColors,
		"skinParts": int64(s.SkinParts), "mainHand": int64(s.MainHand),
		"showCape": s.SkinParts&1 != 0, "disableTextFiltering": !s.EnableTextFiltering,
		"enableTextFiltering": s.EnableTextFiltering, "enableServerListing": s.EnableServerListing,
		"particleStatus": int64(s.ParticleStatus),
	})
}

// SendAbilities 上报玩家能力位（0x01 无敌、0x02 飞行、0x04 允许飞行、0x08 创造）。
func (v *VersionedConn) SendAbilities(flags int8) error {
	return v.SendPlay("abilities", map[string]any{"flags": flags, "flyingSpeed": float32(.05), "walkingSpeed": float32(.1)})
}

// TabComplete 请求命令/参数补全。
func (v *VersionedConn) TabComplete(transactionID int32, text string) error {
	return v.SendPlay("tab_complete", map[string]any{"transactionId": int64(transactionID), "text": text})
}

// RequestStats 请求服务端统计（client_command request_stats）。
func (v *VersionedConn) RequestStats() error {
	return v.ClientCommand("request_stats")
}

// ===== 实体与物品交互 =====

// DropItem 丢出手中单个物品（Q）。
func (v *VersionedConn) DropItem() error {
	return v.Dig(DigDropItem, 0, 0, 0, 0, 0)
}

// DropStack 丢出手中整组物品（Ctrl+Q）。
func (v *VersionedConn) DropStack() error {
	return v.Dig(DigDropStack, 0, 0, 0, 0, 0)
}

// ReleaseUseItem 结束持续使用（松开右键：进食/拉弓/举盾）。
func (v *VersionedConn) ReleaseUseItem() error {
	return v.Dig(DigUseItem, 0, 0, 0, 0, 0)
}

// SwapHands 主副手交换（F）。
func (v *VersionedConn) SwapHands() error {
	return v.Dig(DigSwapItemInHand, 0, 0, 0, 0, 0)
}

// PickItem 选取快捷栏物品（中键，763 形态）。
func (v *VersionedConn) PickItem(slot int32) error {
	return v.SendPlayIfSupported("pick_item", map[string]any{"slot": int64(slot)})
}

// PickItemFromBlock 从方块选取物品（769+ 中键形态）。
func (v *VersionedConn) PickItemFromBlock(x, y, z int32, includeData bool) error {
	return v.SendPlayIfSupported("pick_item_from_block", map[string]any{
		"position": PosValue(x, y, z), "includeData": includeData,
	})
}

// PickItemFromEntity 从实体选取物品（769+ 中键形态）。
func (v *VersionedConn) PickItemFromEntity(entityID int32, includeData bool) error {
	return v.SendPlayIfSupported("pick_item_from_entity", map[string]any{
		"entityId": int64(entityID), "includeData": includeData,
	})
}

// Spectate 旁观指定玩家（旁观者模式）。
func (v *VersionedConn) Spectate(target [16]byte) error {
	return v.SendPlay("spectate", map[string]any{"target": target})
}

// ===== 实体动作 =====

// SetSneaking 潜行开关。771+ 已从 entity_action 移除，调用方应改用 PlayerInput。
func (v *VersionedConn) SetSneaking(entityID int32, on bool) error {
	action := "start_sneaking"
	if !on {
		action = "stop_sneaking"
	}
	return v.EntityAction(entityID, action)
}

// LeaveBed 起床。
func (v *VersionedConn) LeaveBed(entityID int32) error {
	return v.EntityAction(entityID, "stop_sleeping")
}

// StartRidingJump 骑乘跳跃蓄力开始。
func (v *VersionedConn) StartRidingJump(entityID int32) error {
	return v.EntityAction(entityID, "start_riding_jump")
}

// StopRidingJump 骑乘跳跃蓄力结束。
func (v *VersionedConn) StopRidingJump(entityID int32) error {
	return v.EntityAction(entityID, "stop_riding_jump")
}

// OpenMountInventory 打开坐骑物品栏（马/驴等）。
func (v *VersionedConn) OpenMountInventory(entityID int32) error {
	return v.EntityAction(entityID, "open_inventory")
}

// StartElytraFly 展开鞘翅滑翔。
func (v *VersionedConn) StartElytraFly(entityID int32) error {
	return v.EntityAction(entityID, "start_fall_flying")
}

// ===== 配方与容器扩展 =====

// RecipeBook 切换配方书开关与筛选。
func (v *VersionedConn) RecipeBook(bookID int32, open, filter bool) error {
	return v.SendPlay("recipe_book", map[string]any{
		"bookId": int64(bookID), "bookOpen": open, "filterActive": filter,
	})
}

// DisplayedRecipe 在配方书界面展示指定配方。
// 763-767 传 string 标识符，768+ 传 int64 配方索引；类型不符直接拒绝。
func (v *VersionedConn) DisplayedRecipe(recipe any) error {
	if profile.NumericRecipe(v.Protocol) {
		index, ok := int64Of(recipe)
		if !ok {
			return fmt.Errorf("协议 %d 的 displayed_recipe 需要 int64 配方索引，得到 %T", v.Protocol, recipe)
		}
		return v.SendPlay("displayed_recipe", map[string]any{"recipeId": index})
	}
	name, ok := recipe.(string)
	if !ok {
		return fmt.Errorf("协议 %d 的 displayed_recipe 需要 string 配方标识符，得到 %T", v.Protocol, recipe)
	}
	return v.SendPlay("displayed_recipe", map[string]any{"recipeId": name})
}

// int64Of 接受常见整数形态，供跨版本数值参数归一。
func int64Of(v any) (int64, bool) {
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
	}
	return 0, false
}

// SetSlotState 设置槽位状态（765+，服务端同步的槽位锁存）。
func (v *VersionedConn) SetSlotState(slotID int32, windowID uint8, state bool) error {
	return v.SendPlayIfSupported("set_slot_state", map[string]any{
		"slot_id": int64(slotID), "window_id": int64(windowID), "state": state,
	})
}

// SelectBundleItem 选择收纳袋内物品（768+）。
func (v *VersionedConn) SelectBundleItem(slotID, selectedIndex int32) error {
	return v.SendPlayIfSupported("select_bundle_item", map[string]any{
		"slotId": int64(slotID), "selectedItemIndex": int64(selectedIndex),
	})
}

// ===== 界面与书签 =====

// AdvancementTab 打开/关闭进度标签页；action 0=打开（需 tabID），1=关闭。
func (v *VersionedConn) AdvancementTab(action int32, tabID *string) error {
	values := map[string]any{"action": int64(action)}
	if tabID != nil {
		values["tabId"] = *tabID
	}
	return v.SendPlay("advancement_tab", values)
}

// NameItem 铁砧重命名。
func (v *VersionedConn) NameItem(name string) error {
	return v.SendPlay("name_item", map[string]any{"name": name})
}

// EditBook 编辑成书/书与笔：hand 0=主手，pages 为页文本，title 仅成书有效。
func (v *VersionedConn) EditBook(hand int32, pages []string, title *string) error {
	pageItems := make([]any, len(pages))
	for i, page := range pages {
		pageItems[i] = page
	}
	var titleValue any
	if title != nil {
		titleValue = *title
	}
	if v.Protocol >= 393 && v.Protocol < 756 {
		if hand != 0 && (v.Protocol == 393 || hand != 1) {
			return fmt.Errorf("%w: 协议 %d 不支持该书本手位", profile.ErrUnsupported, v.Protocol)
		}
		// 旧版使用带有 pages/title 的书与笔物品栈，编号按各版 pc/items.json 锁定。
		bookID := int32(687)
		switch {
		case v.Protocol >= 755:
			bookID = 942
		case v.Protocol >= 751:
			bookID = 825
		case v.Protocol >= 735:
			bookID = 824
		case v.Protocol >= 573:
			bookID = 758
		case v.Protocol >= 477:
			bookID = 757
		case v.Protocol >= 404:
			bookID = 692
		}
		tag := map[string]any{"pages": pageItems}
		if title != nil {
			tag["title"] = *title
		}
		return v.SendPlay("edit_book", map[string]any{"new_book": ItemSlot(bookID, 1, tag), "signing": title != nil, "hand": hand})
	}
	return v.SendPlay("edit_book", map[string]any{
		"hand": int64(hand), "pages": pageItems, "title": titleValue,
	})
}

// UpdateSign 提交告示牌文本（正反面由 front 指定）。
func (v *VersionedConn) UpdateSign(x, y, z int32, front bool, lines [4]string) error {
	if !front && v.Protocol < 763 {
		return fmt.Errorf("%w: 协议 %d 无告示牌背面", profile.ErrUnsupported, v.Protocol)
	}
	var side int32
	if front {
		side = 1
	}
	return v.SendPlay("update_sign", map[string]any{
		"signTextSlot": side,
		"location":     PosValue(x, y, z), "isFrontText": front,
		"text1": lines[0], "text2": lines[1], "text3": lines[2], "text4": lines[3],
	})
}

// SetBeaconEffect 选择信标增益（nil 表示清除该槽）。
func (v *VersionedConn) SetBeaconEffect(primary, secondary *int32) error {
	var primaryValue, secondaryValue any
	if v.Protocol < 759 {
		primaryValue, secondaryValue = int32(-1), int32(-1)
	}
	if primary != nil {
		primaryValue = int64(*primary)
	}
	if secondary != nil {
		secondaryValue = int64(*secondary)
	}
	return v.SendPlay("set_beacon_effect", map[string]any{
		"primary_effect": primaryValue, "secondary_effect": secondaryValue,
	})
}

// ResourcePackReceive 资源包应答（0 成功加载、1 拒绝、2 接受、3 下载失败）。
// 765+ 必须带资源包 UUID。
func (v *VersionedConn) ResourcePackReceive(uuid [16]byte, result int32) error {
	return v.SendPlay("resource_pack_receive", map[string]any{
		"uuid": uuid, "result": int64(result),
	})
}

// GenerateStructure 触发结构方块的生成。
func (v *VersionedConn) GenerateStructure(x, y, z int32, levels int32, keepJigsaws bool) error {
	return v.SendPlay("generate_structure", map[string]any{
		"location": PosValue(x, y, z), "levels": int64(levels), "keepJigsaws": keepJigsaws,
	})
}

// ===== 管理与创造工具 =====

// QueryBlockNBT 查询方块 NBT（答复走 clientbound nbt_query_response）。
func (v *VersionedConn) QueryBlockNBT(transactionID int32, x, y, z int32) error {
	return v.SendPlay("query_block_nbt", map[string]any{
		"transactionId": int64(transactionID), "location": PosValue(x, y, z),
	})
}

// QueryEntityNBT 查询实体 NBT。
func (v *VersionedConn) QueryEntityNBT(transactionID, entityID int32) error {
	return v.SendPlay("query_entity_nbt", map[string]any{
		"transactionId": int64(transactionID), "entityId": int64(entityID),
	})
}

// SetDifficulty 设置难度（peaceful/easy/normal/hard）。
func (v *VersionedConn) SetDifficulty(difficulty string) error {
	return v.SendPlay("set_difficulty", map[string]any{"newDifficulty": difficulty})
}

// LockDifficulty 锁定/解锁难度。
func (v *VersionedConn) LockDifficulty(locked bool) error {
	return v.SendPlay("lock_difficulty", map[string]any{"locked": locked})
}

// UpdateCommandBlock 提交命令方块编辑。
func (v *VersionedConn) UpdateCommandBlock(x, y, z int32, command string, mode int32, flags uint8) error {
	return v.SendPlay("update_command_block", map[string]any{
		"location": PosValue(x, y, z), "command": command, "mode": int64(mode), "flags": int64(flags),
	})
}

// UpdateCommandBlockMinecart 提交命令方块矿车编辑。
func (v *VersionedConn) UpdateCommandBlockMinecart(entityID int32, command string, trackOutput bool) error {
	return v.SendPlay("update_command_block_minecart", map[string]any{
		"entityId": int64(entityID), "command": command, "track_output": trackOutput,
	})
}

// UpdateJigsawBlock 提交拼图方块编辑；优先级字段仅 774+ 存在。
func (v *VersionedConn) UpdateJigsawBlock(
	x, y, z int32,
	name, target, pool, finalState, jointType string,
	selectionPriority, placementPriority int32,
) error {
	return v.SendPlay("update_jigsaw_block", map[string]any{
		"location": PosValue(x, y, z), "name": name, "target": target, "pool": pool,
		"attachmentType": name, "targetPool": pool,
		"finalState": finalState, "jointType": jointType,
		"selection_priority": int64(selectionPriority), "placement_priority": int64(placementPriority),
	})
}

// StructureBlockUpdate 是结构方块编辑参数。
type StructureBlockUpdate struct {
	X, Y, Z                   int32
	Action, Mode              int32
	Name                      string
	OffsetX, OffsetY, OffsetZ int8
	SizeX, SizeY, SizeZ       int8
	Mirror, Rotation          int32
	Metadata                  string
	Integrity                 float32
	Seed                      int32
	Flags                     uint8
}

// UpdateStructureBlock 提交结构方块编辑。
func (v *VersionedConn) UpdateStructureBlock(u StructureBlockUpdate) error {
	return v.SendPlay("update_structure_block", map[string]any{
		"location": PosValue(u.X, u.Y, u.Z), "action": int64(u.Action), "mode": int64(u.Mode),
		"name":     u.Name,
		"offset_x": u.OffsetX, "offset_y": u.OffsetY, "offset_z": u.OffsetZ,
		"size_x": u.SizeX, "size_y": u.SizeY, "size_z": u.SizeZ,
		"mirror": int64(u.Mirror), "rotation": int64(u.Rotation),
		"metadata": u.Metadata, "integrity": u.Integrity, "seed": int64(u.Seed),
		"flags": int64(u.Flags),
	})
}

// ChangeGameMode 切换自身游戏模式（771+，需相应权限）。
func (v *VersionedConn) ChangeGameMode(mode string) error {
	return v.SendPlayIfSupported("change_gamemode", map[string]any{"mode": mode})
}

// SetTestBlock 设置测试方块（770+，开发工具）。
func (v *VersionedConn) SetTestBlock(x, y, z int32, mode int32, message string) error {
	return v.SendPlayIfSupported("set_test_block", map[string]any{
		"position": PosValue(x, y, z), "mode": int64(mode), "message": message,
	})
}

// DebugSubscription 订阅调试数据（773+）。
func (v *VersionedConn) DebugSubscription(subscriptions []int32) error {
	items := make([]any, len(subscriptions))
	for i, s := range subscriptions {
		items[i] = int64(s)
	}
	return v.SendPlayIfSupported("debug_subscription_request", map[string]any{"subscriptions": items})
}

// CustomClickAction 发送对话框自定义点击动作（771+）。
func (v *VersionedConn) CustomClickAction(id string, nbt any) error {
	return v.SendPlayIfSupported("custom_click_action", map[string]any{"id": id, "nbt": nbt})
}
