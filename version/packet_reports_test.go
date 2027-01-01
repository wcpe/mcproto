//go:build vanillareports

package version_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

// 官方注册名与沿用的 Java 协议数据名称。这里只对照语义，不包含任何包号。
// 必须用报告中的数字查询运行时包表，不能在测试时用被测包号反向推断名称。
var officialNames = map[string]string{
	"handshake/toServer/intention":                   "set_protocol",
	"status/toServer/status_request":                 "ping_start",
	"status/toServer/ping_request":                   "ping",
	"status/toClient/status_response":                "server_info",
	"status/toClient/pong_response":                  "ping",
	"login/toServer/hello":                           "login_start",
	"login/toServer/key":                             "encryption_begin",
	"login/toServer/custom_query_answer":             "login_plugin_response",
	"login/toClient/login_disconnect":                "disconnect",
	"login/toClient/hello":                           "encryption_begin",
	"login/toClient/login_finished":                  "success",
	"login/toClient/login_compression":               "compress",
	"login/toClient/setup_compression":               "compress",
	"login/toClient/custom_query":                    "login_plugin_request",
	"configuration/toClient/update_enabled_features": "feature_flags",
	"play/toClient/pong_response":                    "ping_response",
	"play/toClient/disconnect":                       "kick_disconnect",
	"play/toClient/change_difficulty":                "difficulty",
	"play/toServer/change_difficulty":                "set_difficulty",
}

var sharedNames = map[string]string{
	"client_information":           "settings",
	"resource_pack":                "resource_pack_receive",
	"resource_pack_pop":            "remove_resource_pack",
	"resource_pack_push":           "add_resource_pack",
	"update_tags":                  "tags",
	"key":                          "encryption_begin",
	"setup_compression":            "compress",
	"add_entity":                   "spawn_entity",
	"animate":                      "animation",
	"award_stats":                  "statistics",
	"block_changed_ack":            "acknowledge_player_digging",
	"block_destruction":            "block_break_animation",
	"block_entity_data":            "tile_entity_data",
	"block_event":                  "block_action",
	"block_update":                 "block_change",
	"boss_event":                   "boss_bar",
	"chunks_biomes":                "chunk_biomes",
	"command_suggestions":          "tab_complete",
	"commands":                     "declare_commands",
	"container_close":              "close_window",
	"container_set_content":        "window_items",
	"container_set_data":           "craft_progress_bar",
	"container_set_slot":           "set_slot",
	"cooldown":                     "set_cooldown",
	"custom_chat_completions":      "chat_suggestions",
	"debug/block_value":            "debug_block_value",
	"debug/chunk_value":            "debug_chunk_value",
	"debug/entity_value":           "debug_entity_value",
	"debug/event":                  "debug_event",
	"delete_chat":                  "hide_message",
	"disguised_chat":               "profileless_chat",
	"entity_event":                 "entity_status",
	"entity_position_sync":         "sync_entity_position",
	"explode":                      "explosion",
	"forget_level_chunk":           "unload_chunk",
	"game_event":                   "game_state_change",
	"mount_screen_open":            "open_horse_window",
	"initialize_border":            "initialize_world_border",
	"level_chunk_with_light":       "map_chunk",
	"level_event":                  "world_event",
	"level_particles":              "world_particles",
	"light_update":                 "update_light",
	"map_item_data":                "map",
	"merchant_offers":              "trade_list",
	"move_entity_pos":              "rel_entity_move",
	"move_entity_pos_rot":          "entity_move_look",
	"move_entity_rot":              "entity_look",
	"move_minecart_along_track":    "move_minecart",
	"move_vehicle":                 "vehicle_move",
	"open_screen":                  "open_window",
	"open_sign_editor":             "open_sign_entity",
	"place_ghost_recipe":           "craft_recipe_response",
	"player_abilities":             "abilities",
	"player_combat_end":            "end_combat_event",
	"player_combat_enter":          "enter_combat_event",
	"player_combat_kill":           "death_combat_event",
	"player_info_remove":           "player_remove",
	"player_info_update":           "player_info",
	"player_look_at":               "face_player",
	"player_position":              "position",
	"remove_entities":              "entity_destroy",
	"remove_mob_effect":            "remove_entity_effect",
	"rotate_head":                  "entity_head_rotation",
	"section_blocks_update":        "multi_block_change",
	"select_advancements_tab":      "select_advancement_tab",
	"set_action_bar_text":          "action_bar",
	"set_border_center":            "world_border_center",
	"set_border_lerp_size":         "world_border_lerp_size",
	"set_border_size":              "world_border_size",
	"set_border_warning_delay":     "world_border_warning_delay",
	"set_border_warning_distance":  "world_border_warning_reach",
	"set_camera":                   "camera",
	"set_chunk_cache_center":       "update_view_position",
	"set_chunk_cache_radius":       "update_view_distance",
	"set_default_spawn_position":   "spawn_position",
	"set_display_objective":        "scoreboard_display_objective",
	"set_entity_data":              "entity_metadata",
	"set_entity_link":              "attach_entity",
	"set_entity_motion":            "entity_velocity",
	"set_equipment":                "entity_equipment",
	"set_experience":               "experience",
	"set_health":                   "update_health",
	"set_held_slot":                "held_item_slot",
	"set_objective":                "scoreboard_objective",
	"set_player_team":              "teams",
	"set_score":                    "scoreboard_score",
	"set_simulation_distance":      "simulation_distance",
	"set_subtitle_text":            "set_title_subtitle",
	"set_time":                     "update_time",
	"set_titles_animation":         "set_title_time",
	"sound_entity":                 "entity_sound_effect",
	"sound":                        "sound_effect",
	"tab_list":                     "playerlist_header",
	"tag_query":                    "nbt_query_response",
	"take_item_entity":             "collect",
	"teleport_entity":              "entity_teleport",
	"ticking_state":                "set_ticking_state",
	"ticking_step":                 "step_tick",
	"update_advancements":          "advancements",
	"update_attributes":            "entity_update_attributes",
	"update_mob_effect":            "entity_effect",
	"update_recipes":               "declare_recipes",
	"projectile_power":             "set_projectile_power",
	"waypoint":                     "tracked_waypoint",
	"accept_teleportation":         "teleport_confirm",
	"block_entity_tag_query":       "query_block_nbt",
	"bundle_item_selected":         "select_bundle_item",
	"change_game_mode":             "change_gamemode",
	"chat_ack":                     "message_acknowledgement",
	"chat":                         "chat_message",
	"client_tick_end":              "tick_end",
	"command_suggestion":           "tab_complete",
	"container_button_click":       "enchant_item",
	"container_click":              "window_click",
	"container_slot_state_changed": "set_slot_state",
	"entity_tag_query":             "query_entity_nbt",
	"interact":                     "use_entity",
	"jigsaw_generate":              "generate_structure",
	"move_player_pos":              "position",
	"move_player_pos_rot":          "position_look",
	"move_player_rot":              "look",
	"move_player_status_only":      "flying",
	"paddle_boat":                  "steer_boat",
	"place_recipe":                 "craft_recipe_request",
	"player_action":                "block_dig",
	"player_command":               "entity_action",
	"recipe_book_change_settings":  "recipe_book",
	"recipe_book_seen_recipe":      "displayed_recipe",
	"rename_item":                  "name_item",
	"seen_advancements":            "advancement_tab",
	"set_beacon":                   "set_beacon_effect",
	"set_carried_item":             "held_item_slot",
	"set_command_block":            "update_command_block",
	"set_command_minecart":         "update_command_block_minecart",
	"set_creative_mode_slot":       "set_creative_slot",
	"set_jigsaw_block":             "update_jigsaw_block",
	"set_structure_block":          "update_structure_block",
	"sign_update":                  "update_sign",
	"swing":                        "arm_animation",
	"teleport_to_entity":           "spectate",
	"use_item_on":                  "block_place",
}

func TestOfficialPacketReports(t *testing.T) {
	root := os.Getenv("MCPROTO_REPORTS")
	if root == "" {
		t.Fatal("请指定原版报告根目录 MCPROTO_REPORTS")
	}
	var lock struct {
		Protocols map[int32]struct{ PacketsSHA256 string }
	}
	dataRaw, err := data.Protos.ReadFile("sources.json")
	if err != nil || json.Unmarshal(dataRaw, &lock) != nil {
		t.Fatal("无来源锁")
	}
	reg := version.NewRegistry()
	total := 0
	for _, spec := range data.ImportedVersionManifest() {
		if spec.Protocol < 775 {
			continue
		}
		t.Run(spec.GameVersion, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(root, spec.GameVersion, "generated", "reports", "packets.json"))
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))) != lock.Protocols[spec.Protocol].PacketsSHA256 {
				t.Fatal("缺少官方报告或摘要不匹配")
			}
			var report map[string]map[string]map[string]struct {
				ID *int32 `json:"protocol_id"`
			}
			if err := json.Unmarshal(raw, &report); err != nil || len(report) != 5 {
				t.Fatal("官方报告不可用")
			}
			r, err := reg.LoadImported(spec.Protocol)
			if err != nil {
				t.Fatal(err)
			}
			for _, state := range []string{"handshake", "status", "login", "configuration", "play"} {
				for side, dir := range map[string]string{"clientbound": "toClient",
					"serverbound": "toServer"} {
					table := report[state][side]
					seen := map[int32]bool{}
					for full, row := range table {
						if row.ID == nil || seen[*row.ID] || !strings.HasPrefix(full, "minecraft:") {
							t.Fatalf("%s %s 包编号不完整或重复", state, dir)
						}
						name := strings.TrimPrefix(full, "minecraft:")
						want := officialNames[state+"/"+dir+"/"+name]
						if want == "" {
							want = sharedNames[name]
						}
						if want == "" {
							want = name
						}
						got, ok := r.PacketName(state, dir, *row.ID)
						if !ok || got != want {
							t.Errorf("%s %s %s 编号 %d，期望 %s 实际 %s", state, dir, name, *row.ID, want, got)
						}
						seen[*row.ID] = true
						total++
					}
					for id, name := range r.PacketIDs(state, dir) {
						// 0xfe 是老式列表探测的兼容入口，不属于现代握手包表。
						if state == "handshake" && dir == "toServer" && id == 254 && name == "legacy_server_list_ping" {
							continue
						}
						if !seen[id] {
							t.Errorf("%s %s 多余包 %s", state, dir, name)
						}
					}
				}
			}
		})
	}
	if total == 0 {
		t.Fatal("没有核对任何原版包表")
	}
	t.Logf("核对 %d 个包号与名称", total)
}
