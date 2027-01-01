package session

import (
	"fmt"
	"net"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

// TestVanillaOperationsMatrix 对原版客户端操作面逐版本执行真实编码 + schema 回读，
// 锁定字段形态与版本区间（不存在的包必须显式报错，而不是悄悄发别的包）。
func TestVanillaOperationsMatrix(t *testing.T) {
	type opCase struct {
		label  string
		packet string
		min    int32
		max    int32
		send   func(*VersionedConn) error
		check  func(*testing.T, map[string]any)
	}
	var proto int32
	uuid := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	cases := []opCase{
		{label: "confirm_teleport", packet: "teleport_confirm", min: 107, max: 776, send: func(v *VersionedConn) error {
			return v.ConfirmTeleport(42)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["teleportId"]) != 42 {
				t.Errorf("teleportId=%v", m["teleportId"])
			}
		}},
		{label: "keep_alive", packet: "keep_alive", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.KeepAlive(123)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["keepAliveId"]) != 123 {
				t.Errorf("keepAliveId=%v", m["keepAliveId"])
			}
		}},
		{label: "pong", packet: "pong", min: 755, max: 779, send: func(v *VersionedConn) error {
			return v.Pong(7)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["id"]) != 7 {
				t.Errorf("pong id=%v", m["id"])
			}
		}},
		{label: "chunk_batch_received", packet: "chunk_batch_received", min: 764, max: 779, send: func(v *VersionedConn) error {
			return v.ChunkBatchReceived(7.5)
		}, check: func(t *testing.T, m map[string]any) {
			if m["chunksPerTick"] != float32(7.5) {
				t.Errorf("chunksPerTick=%v", m["chunksPerTick"])
			}
		}},
		{label: "tick_end", packet: "tick_end", min: 768, max: 779, send: func(v *VersionedConn) error {
			return v.TickEnd()
		}},
		{label: "player_loaded", packet: "player_loaded", min: 769, max: 779, send: func(v *VersionedConn) error {
			return v.PlayerLoaded()
		}},
		{label: "cookie_response", packet: "cookie_response", min: 766, max: 779, send: func(v *VersionedConn) error {
			return v.CookieResponse("test:key", []byte{1, 2, 3})
		}, check: func(t *testing.T, m map[string]any) {
			if m["key"] != "test:key" {
				t.Errorf("cookie key=%v", m["key"])
			}
		}},
		{label: "message_ack", packet: "message_acknowledgement", min: 761, max: 779, send: func(v *VersionedConn) error {
			return v.MessageAcknowledgement(9)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["count"]) != 9 {
				t.Errorf("count=%v", m["count"])
			}
		}},
		{label: "chat_session_update", packet: "chat_session_update", min: 761, max: 779, send: func(v *VersionedConn) error {
			return v.ChatSessionUpdate(uuid, 1_700_000_000_000, nil, nil)
		}},
		{label: "settings", packet: "settings", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.SendClientSettings(ClientSettings{
				Locale: "zh_cn", ViewDistance: 8, ChatFlags: 0, ChatColors: true,
				SkinParts: 0x7f, MainHand: 1, EnableTextFiltering: false,
				EnableServerListing: true, ParticleStatus: 2,
			})
		}, check: func(t *testing.T, m map[string]any) {
			if m["locale"] != "zh_cn" || toI64(m["viewDistance"]) != 8 || proto >= 107 && toI64(m["mainHand"]) != 1 {
				t.Errorf("settings=%v", m)
			}
		}},
		{label: "abilities", packet: "abilities", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.SendAbilities(0x0f)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["flags"]) != 0x0f {
				t.Errorf("flags=%v", m["flags"])
			}
		}},
		{label: "tab_complete", packet: "tab_complete", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.TabComplete(3, "/say")
		}, check: func(t *testing.T, m map[string]any) {
			if proto >= 393 && toI64(m["transactionId"]) != 3 || m["text"] != "/say" {
				t.Errorf("tab_complete=%v", m)
			}
		}},
		{label: "request_stats", packet: "client_command", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.RequestStats()
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 4 && toI64(m["payload"]) == 1 || proto < 107 && m["payload"] == "request_stats" {
				return
			}
			if m["actionId"] != "request_stats" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "drop_item", packet: "block_dig", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.DropItem()
		}, check: func(t *testing.T, m map[string]any) {
			want := int64(4)
			if proto >= 777 {
				want++
			}
			if toI64(m["status"]) != want {
				t.Errorf("status=%v", m["status"])
			}
		}},
		{label: "drop_stack", packet: "block_dig", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.DropStack()
		}, check: func(t *testing.T, m map[string]any) {
			want := int64(3)
			if proto >= 777 {
				want++
			}
			if toI64(m["status"]) != want {
				t.Errorf("status=%v", m["status"])
			}
		}},
		{label: "release_use_item", packet: "block_dig", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.ReleaseUseItem()
		}, check: func(t *testing.T, m map[string]any) {
			want := int64(5)
			if proto >= 777 {
				want++
			}
			if toI64(m["status"]) != want {
				t.Errorf("status=%v", m["status"])
			}
		}},
		{label: "swap_hands", packet: "block_dig", min: 107, max: 779, send: func(v *VersionedConn) error {
			return v.SwapHands()
		}, check: func(t *testing.T, m map[string]any) {
			want := int64(6)
			if proto >= 777 {
				want++
			}
			if proto >= 778 {
				want++
			}
			if toI64(m["status"]) != want {
				t.Errorf("status=%v", m["status"])
			}
		}},
		{label: "pick_item", packet: "pick_item", min: 393, max: 768, send: func(v *VersionedConn) error {
			return v.PickItem(5)
		}},
		{label: "pick_item_from_block", packet: "pick_item_from_block", min: 769, max: 779, send: func(v *VersionedConn) error {
			return v.PickItemFromBlock(1, 2, 3, true)
		}, check: func(t *testing.T, m map[string]any) {
			if m["includeData"] != true {
				t.Errorf("includeData=%v", m["includeData"])
			}
		}},
		{label: "pick_item_from_entity", packet: "pick_item_from_entity", min: 769, max: 779, send: func(v *VersionedConn) error {
			return v.PickItemFromEntity(77, false)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["entityId"]) != 77 {
				t.Errorf("entityId=%v", m["entityId"])
			}
		}},
		{label: "spectate", packet: "spectate", min: 47, max: 779, send: func(v *VersionedConn) error {
			return v.Spectate(uuid)
		}, check: func(t *testing.T, m map[string]any) {
			if m["target"] != uuid {
				t.Errorf("target=%v", m["target"])
			}
		}},
		{label: "sneak_start", packet: "entity_action", min: 4, max: 770, send: func(v *VersionedConn) error {
			return v.SetSneaking(7, true)
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 4 && toI64(m["actionId"]) == 1 {
				return
			}
			if m["actionId"] != "start_sneaking" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "leave_bed", packet: "entity_action", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.LeaveBed(7)
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 4 && toI64(m["actionId"]) == 3 {
				return
			}
			if proto == 776 && m["actionId"] == "leave_bed" {
				return
			}
			if m["actionId"] != "stop_sleeping" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "riding_jump", packet: "entity_action", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.StartRidingJump(7)
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 4 && toI64(m["actionId"]) == 6 {
				return
			}
			if proto == 776 && m["actionId"] == "start_horse_jump" {
				return
			}
			if m["actionId"] != "start_riding_jump" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "open_mount", packet: "entity_action", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.OpenMountInventory(7)
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 4 && toI64(m["actionId"]) == 7 {
				return
			}
			if proto == 776 && m["actionId"] == "open_vehicle_inventory" {
				return
			}
			if m["actionId"] != "open_inventory" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "elytra", packet: "entity_action", min: 107, max: 779, send: func(v *VersionedConn) error {
			return v.StartElytraFly(7)
		}, check: func(t *testing.T, m map[string]any) {
			if proto == 776 && m["actionId"] == "start_elytra_flying" {
				return
			}
			if m["actionId"] != "start_fall_flying" {
				t.Errorf("actionId=%v", m["actionId"])
			}
		}},
		{label: "recipe_book", packet: "recipe_book", min: 751, max: 779, send: func(v *VersionedConn) error {
			return v.RecipeBook(0, true, false)
		}, check: func(t *testing.T, m map[string]any) {
			if m["bookOpen"] != true {
				t.Errorf("bookOpen=%v", m["bookOpen"])
			}
		}},
		{label: "displayed_recipe", packet: "displayed_recipe", min: 751, max: 779, send: func(v *VersionedConn) error {
			if v.Protocol >= 768 {
				return v.DisplayedRecipe(int64(42))
			}
			return v.DisplayedRecipe("minecraft:torch")
		}},
		{label: "slot_state", packet: "set_slot_state", min: 765, max: 779, send: func(v *VersionedConn) error {
			return v.SetSlotState(3, 1, true)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["slot_id"]) != 3 || m["state"] != true {
				t.Errorf("set_slot_state=%v", m)
			}
		}},
		{label: "bundle_item", packet: "select_bundle_item", min: 768, max: 779, send: func(v *VersionedConn) error {
			return v.SelectBundleItem(4, 2)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["slotId"]) != 4 || toI64(m["selectedItemIndex"]) != 2 {
				t.Errorf("bundle=%v", m)
			}
		}},
		{label: "advancement_open", packet: "advancement_tab", min: 335, max: 779, send: func(v *VersionedConn) error {
			tab := "minecraft:story/root"
			return v.AdvancementTab(0, &tab)
		}, check: func(t *testing.T, m map[string]any) {
			if m["tabId"] != "minecraft:story/root" {
				t.Errorf("tabId=%v", m["tabId"])
			}
		}},
		{label: "advancement_close", packet: "advancement_tab", min: 335, max: 779, send: func(v *VersionedConn) error {
			return v.AdvancementTab(1, nil)
		}},
		{label: "name_item", packet: "name_item", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.NameItem("新名字")
		}, check: func(t *testing.T, m map[string]any) {
			if m["name"] != "新名字" {
				t.Errorf("name=%v", m["name"])
			}
		}},
		{label: "edit_book", packet: "edit_book", min: 393, max: 779, send: func(v *VersionedConn) error {
			title := "我的书"
			return v.EditBook(0, []string{"第一页", "第二页"}, &title)
		}, check: func(t *testing.T, m map[string]any) {
			if proto < 756 {
				book, _ := m["new_book"].(map[string]any)
				if m["signing"] != true || toI64(book["itemId"]) <= 0 {
					t.Fatalf("旧版书本错误 %v", m)
				}
				m, _ = book["nbtData"].(map[string]any)
			}
			pages, _ := m["pages"].([]any)
			if len(pages) != 2 || pages[0] != "第一页" {
				t.Errorf("pages=%v", m["pages"])
			}
		}},
		{label: "update_sign", packet: "update_sign", min: 4, max: 779, send: func(v *VersionedConn) error {
			return v.UpdateSign(1, 2, 3, true, [4]string{"a", "b", "c", "d"})
		}, check: func(t *testing.T, m map[string]any) {
			if m["text2"] != "b" || proto >= 763 && proto < 778 && m["isFrontText"] != true || proto >= 778 && toI64(m["signTextSlot"]) != 1 {
				t.Errorf("sign=%v", m)
			}
		}},
		{label: "beacon_effect", packet: "set_beacon_effect", min: 393, max: 779, send: func(v *VersionedConn) error {
			primary := int32(1)
			return v.SetBeaconEffect(&primary, nil)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["primary_effect"]) != 1 || proto >= 759 && m["secondary_effect"] != nil || proto < 759 && toI64(m["secondary_effect"]) != -1 {
				t.Errorf("beacon=%v", m)
			}
		}},
		{label: "resource_pack", packet: "resource_pack_receive", min: 47, max: 779, send: func(v *VersionedConn) error {
			return v.ResourcePackReceive(uuid, 1)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["result"]) != 1 {
				t.Errorf("result=%v", m["result"])
			}
		}},
		{label: "generate_structure", packet: "generate_structure", min: 735, max: 779, send: func(v *VersionedConn) error {
			return v.GenerateStructure(1, 2, 3, 4, true)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["levels"]) != 4 || m["keepJigsaws"] != true {
				t.Errorf("generate=%v", m)
			}
		}},
		{label: "query_block_nbt", packet: "query_block_nbt", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.QueryBlockNBT(11, 1, 2, 3)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["transactionId"]) != 11 {
				t.Errorf("transactionId=%v", m["transactionId"])
			}
		}},
		{label: "query_entity_nbt", packet: "query_entity_nbt", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.QueryEntityNBT(12, 34)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["entityId"]) != 34 {
				t.Errorf("entityId=%v", m["entityId"])
			}
		}},
		{label: "set_difficulty", packet: "set_difficulty", min: 477, max: 779, send: func(v *VersionedConn) error {
			return v.SetDifficulty("normal")
		}, check: func(t *testing.T, m map[string]any) {
			if m["newDifficulty"] != "normal" {
				t.Errorf("newDifficulty=%v", m["newDifficulty"])
			}
		}},
		{label: "lock_difficulty", packet: "lock_difficulty", min: 477, max: 779, send: func(v *VersionedConn) error {
			return v.LockDifficulty(true)
		}, check: func(t *testing.T, m map[string]any) {
			if m["locked"] != true {
				t.Errorf("locked=%v", m["locked"])
			}
		}},
		{label: "command_block", packet: "update_command_block", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.UpdateCommandBlock(1, 2, 3, "say hi", 1, 3)
		}, check: func(t *testing.T, m map[string]any) {
			if m["command"] != "say hi" || toI64(m["mode"]) != 1 {
				t.Errorf("command_block=%v", m)
			}
		}},
		{label: "command_block_minecart", packet: "update_command_block_minecart", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.UpdateCommandBlockMinecart(9, "say cart", true)
		}, check: func(t *testing.T, m map[string]any) {
			if toI64(m["entityId"]) != 9 || m["track_output"] != true {
				t.Errorf("minecart=%v", m)
			}
		}},
		{label: "jigsaw_block", packet: "update_jigsaw_block", min: 477, max: 779, send: func(v *VersionedConn) error {
			return v.UpdateJigsawBlock(1, 2, 3, "minecraft:test", "minecraft:target", "minecraft:pool", "minecraft:stone", "aligned", 0, 0)
		}, check: func(t *testing.T, m map[string]any) {
			if proto < 735 && m["attachmentType"] != "minecraft:test" || proto >= 735 && m["name"] != "minecraft:test" || m["finalState"] != "minecraft:stone" {
				t.Errorf("jigsaw=%v", m)
			}
		}},
		{label: "structure_block", packet: "update_structure_block", min: 393, max: 779, send: func(v *VersionedConn) error {
			return v.UpdateStructureBlock(StructureBlockUpdate{
				X: 1, Y: 2, Z: 3, Action: 0, Mode: 1, Name: "demo",
				SizeX: 4, SizeY: 5, SizeZ: 6, Metadata: "meta", Integrity: 1, Seed: 7,
			})
		}, check: func(t *testing.T, m map[string]any) {
			if m["name"] != "demo" || toI64(m["size_x"]) != 4 {
				t.Errorf("structure=%v", m)
			}
		}},
		{label: "change_gamemode", packet: "change_gamemode", min: 771, max: 779, send: func(v *VersionedConn) error {
			return v.ChangeGameMode("creative")
		}, check: func(t *testing.T, m map[string]any) {
			if m["mode"] != "creative" {
				t.Errorf("mode=%v", m["mode"])
			}
		}},
		{label: "set_test_block", packet: "set_test_block", min: 770, max: 779, send: func(v *VersionedConn) error {
			return v.SetTestBlock(1, 2, 3, 1, "hello")
		}, check: func(t *testing.T, m map[string]any) {
			if m["message"] != "hello" {
				t.Errorf("message=%v", m["message"])
			}
		}},
		{label: "debug_subscription", packet: "debug_subscription_request", min: 773, max: 779, send: func(v *VersionedConn) error {
			return v.DebugSubscription([]int32{0, 1})
		}},
		{label: "custom_click_action", packet: "custom_click_action", min: 771, max: 779, send: func(v *VersionedConn) error {
			return v.CustomClickAction("test:action", nil)
		}, check: func(t *testing.T, m map[string]any) {
			if m["id"] != "test:action" {
				t.Errorf("id=%v", m["id"])
			}
		}},
	}

	for _, proto = range data.Versions {
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range cases {
			if proto < tc.min || proto > tc.max {
				if err := tc.send(NewVersionedConn(nil, reg, proto)); err == nil {
					t.Errorf("%d 应拒绝 %s", proto, tc.label)
				}
				continue
			}
			t.Run(fmt.Sprintf("%d_%s", proto, tc.label), func(t *testing.T) {
				back := roundTripOutboundPlayReg(t, reg, proto, tc.packet, tc.send)
				if tc.check != nil {
					tc.check(t, back)
				}
			})
		}
	}
}

// TestVanillaOperationsUnsupported 版本不存在的包必须显式报错。
func TestVanillaOperationsUnsupported(t *testing.T) {
	cases := []struct {
		label string
		proto int32
		send  func(*VersionedConn) error
	}{
		{"steer_vehicle_768", 768, func(v *VersionedConn) error { return v.SteerVehicle(0, 0, 0) }},
		{"tick_end_763", 763, func(v *VersionedConn) error { return v.TickEnd() }},
		{"player_loaded_768", 768, func(v *VersionedConn) error { return v.PlayerLoaded() }},
		{"cookie_response_763", 763, func(v *VersionedConn) error { return v.CookieResponse("k", nil) }},
		{"pick_item_from_block_763", 763, func(v *VersionedConn) error { return v.PickItemFromBlock(0, 0, 0, false) }},
		{"slot_state_763", 763, func(v *VersionedConn) error { return v.SetSlotState(1, 0, true) }},
		{"bundle_item_763", 763, func(v *VersionedConn) error { return v.SelectBundleItem(1, 0) }},
		{"change_gamemode_763", 763, func(v *VersionedConn) error { return v.ChangeGameMode("creative") }},
		{"debug_subscription_763", 763, func(v *VersionedConn) error { return v.DebugSubscription(nil) }},
		{"custom_click_763", 763, func(v *VersionedConn) error { return v.CustomClickAction("x", nil) }},
		{"sneak_771", 771, func(v *VersionedConn) error { return v.SetSneaking(1, true) }},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			expectOutboundError(t, tc.proto, tc.send)
		})
	}
}

// expectOutboundError 在真实连接上断言发送失败；服务端读循环保证错误前已写出的字节不会阻塞。
func expectOutboundError(t *testing.T, proto int32, send func(*VersionedConn) error) {
	t.Helper()
	clientNet, serverNet := net.Pipe()
	client := NewConn(clientNet, 8)
	server := NewConn(serverNet, 8)
	defer client.Close()
	defer server.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := server.ReadPayload(buf); err != nil {
				return
			}
		}
	}()
	reg, err := version.NewRegistry().Load(proto)
	if err != nil {
		t.Fatalf("装载协议 %d 失败: %v", proto, err)
	}
	if err := send(NewVersionedConn(client, reg, proto)); err == nil {
		t.Fatalf("协议 %d 期望发送失败，实际成功", proto)
	}
}
