package session

import (
	"fmt"
	"net"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

// TestActionsMatrixAllProtocols 对全部稳定协议 的每个主动作包执行真实
// 连接发送 + schema 回读，锁定动作层字段形态与版本差异。
func TestActionsMatrixAllProtocols(t *testing.T) {
	type actionCase struct {
		label  string
		packet string
		send   func(*VersionedConn) error
	}
	for _, proto := range data.Versions {
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatalf("装载协议 %d 失败: %v", proto, err)
		}
		recipe := any("minecraft:torch")
		if proto >= 768 || proto < 393 {
			recipe = int64(42)
		}
		cases := []actionCase{
			{"chat", "chat_message", func(v *VersionedConn) error { return v.Chat("hello") }},
			{"command", "chat_command", func(v *VersionedConn) error { return v.Command("say hi") }},
			{"attack", "use_entity", func(v *VersionedConn) error { return v.Attack(7, false) }},
			{"interact", "use_entity", func(v *VersionedConn) error { return v.Interact(7, 0, false) }},
			{"interact_at", "use_entity", func(v *VersionedConn) error {
				return v.InteractAt(7, 0.25, 1.5, 0.75, 0, false)
			}},
			{"dig", "block_dig", func(v *VersionedConn) error {
				return v.Dig(DigStart, 1, 2, 3, 1, 4)
			}},
			{"swing", "arm_animation", func(v *VersionedConn) error { return v.SwingArm(0) }},
			{"entity_action", "entity_action", func(v *VersionedConn) error {
				return v.EntityAction(7, "start_sprinting")
			}},
			{"use_item", "use_item", func(v *VersionedConn) error { return v.UseItem(0, 1) }},
			{"use_item_facing", "use_item", func(v *VersionedConn) error {
				return v.UseItemFacing(0, 1, 12.5, -3.5)
			}},
			{"vehicle_move", "vehicle_move", func(v *VersionedConn) error {
				return v.VehicleMove(1.5, 64, -2.5, 90, 15)
			}},
			{"steer_boat", "steer_boat", func(v *VersionedConn) error { return v.SteerBoat(true, false) }},
			{"set_flying", "flying", func(v *VersionedConn) error { return v.SetFlying(true) }},
			{"custom_payload", "custom_payload", func(v *VersionedConn) error {
				return v.SendCustomPayload("minecraft:brand", []byte("mcbot"))
			}},
			{"client_command", "client_command", func(v *VersionedConn) error {
				return v.ClientCommand("request_stats")
			}},
			{"respawn", "client_command", func(v *VersionedConn) error { return v.Respawn() }},
			{"place_block", "block_place", func(v *VersionedConn) error {
				return v.PlaceBlock(0, 1, 2, 3, 1, 0.5, 0.5, 0.5, false, 5)
			}},
			{"window_click", "window_click", func(v *VersionedConn) error {
				return v.WindowClick(1, 2, 3, 0, ClickNormal, []ChangedSlot{
					{Location: 4, Item: ItemSlot(1, 2, nil)},
				}, EmptySlot())
			}},
			{"set_held_item", "held_item_slot", func(v *VersionedConn) error { return v.SetHeldItem(4) }},
			{"set_creative_slot", "set_creative_slot", func(v *VersionedConn) error {
				return v.SetCreativeSlot(36, ItemSlot(1, 64, nil))
			}},
			{"close_window", "close_window", func(v *VersionedConn) error { return v.CloseWindow(1) }},
			{"craft_recipe", "craft_recipe_request", func(v *VersionedConn) error {
				return v.CraftRecipe(1, recipe, false)
			}},
			{"select_trade", "select_trade", func(v *VersionedConn) error { return v.SelectTrade(2) }},
			{"enchant_item", "enchant_item", func(v *VersionedConn) error { return v.EnchantItem(1, 1) }},
		}
		if proto <= 767 {
			cases = append(cases, actionCase{"steer_vehicle", "steer_vehicle", func(v *VersionedConn) error {
				return v.SteerVehicle(0.5, 1, 1)
			}})
		}
		if proto >= 768 {
			cases = append(cases, actionCase{"player_input", "player_input", func(v *VersionedConn) error {
				return v.PlayerInput(0x45)
			}})
		}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%d_%s", proto, tc.label), func(t *testing.T) {
				packet := tc.packet
				switch {
				case proto < 759 && (tc.label == "chat" || tc.label == "command"):
					packet = "chat"
				case proto >= 775 && tc.label == "attack":
					packet = "attack"
				case proto >= 777 && tc.label == "swing":
					packet = "punch"
				case proto < 107 && packet == "use_item":
					packet = "block_place"
				}
				if _, ok := reg.PacketID("play", "toServer", packet); !ok || proto <= 5 && tc.label == "interact_at" {
					vc := NewVersionedConn(nil, reg, proto)
					if err := tc.send(vc); err == nil {
						t.Fatalf("%d 不支持 %s 却未拒绝", proto, tc.label)
					}
					return
				}
				roundTripOutboundPlayReg(t, reg, proto, packet, tc.send)
			})
		}
	}
}

func TestVehicleMoveGroundAllProtocols(t *testing.T) {
	for _, proto := range data.Versions {
		if proto < 107 {
			continue
		}
		back := roundTripOutboundPlay(t, proto, "vehicle_move", func(vc *VersionedConn) error {
			return vc.VehicleMoveWithGround(1.5, 64, -2.5, 90, 15, true)
		})
		ground, hasGround := back["onGround"]
		if proto >= 769 {
			if !hasGround || ground != true {
				t.Errorf("%d vehicle_move.onGround=%#v，期望 true", proto, ground)
			}
		} else if hasGround {
			t.Errorf("%d 旧协议不应出现 onGround: %#v", proto, ground)
		}
	}
}

func TestEntityActionProtocolSemantics(t *testing.T) {
	for _, proto := range data.Versions {
		back := roundTripOutboundPlay(t, proto, "entity_action", func(vc *VersionedConn) error {
			return vc.EntityAction(7, "start_sprinting")
		})
		if proto == 4 && back["actionId"] == int8(4) {
			continue
		}
		if back["actionId"] != "start_sprinting" {
			t.Errorf("%d start_sprinting 回读为 %#v", proto, back["actionId"])
		}
	}
	for _, proto := range data.Versions {
		if proto > 770 {
			continue
		}
		back := roundTripOutboundPlay(t, proto, "entity_action", func(vc *VersionedConn) error {
			return vc.EntityAction(7, "start_sneaking")
		})
		if proto == 4 && back["actionId"] == int8(1) {
			continue
		}
		if back["actionId"] != "start_sneaking" {
			t.Errorf("%d start_sneaking 回读为 %#v", proto, back["actionId"])
		}
	}
	for _, proto := range data.Versions {
		if proto < 771 {
			continue
		}
		clientNet, serverNet := net.Pipe()
		client := NewConn(clientNet, 8)
		server := NewConn(serverNet, 8)
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatalf("装载协议 %d 失败: %v", proto, err)
		}
		vc := NewVersionedConn(client, reg, proto)
		err = vc.EntityAction(7, "start_sneaking")
		client.Close()
		server.Close()
		if err == nil {
			t.Errorf("%d 不存在的 start_sneaking 应返回错误", proto)
		}
	}
}
