package version

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/profile"
)

func TestCapabilitiesMatchWire(t *testing.T) {
	reg := NewRegistry()
	for _, p := range data.Versions {
		c, ok := Describe(p)
		if !ok || c.Protocol != p || c.GameVersion != data.GameVersion[p] {
			t.Fatalf("%d 清单与能力不一致", p)
		}
		r, err := reg.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		f := c.Layout
		for _, tc := range []struct {
			state, dir, name string
			present          bool
		}{
			{"configuration", "toClient", "finish_configuration", f.Configuration},
			{"configuration", "toClient", "select_known_packs", f.KnownPacks},
			{"login", "toClient", "compress", f.Compression},
			{"login", "toClient", "cookie_request", profile.LoginCookie(p)},
			{"login", "toServer", "cookie_response", profile.LoginCookie(p)},
			{"play", "toServer", "craft_recipe_request", profile.CraftRequest(p)},
			{"login", "toClient", "apply_options", f.LoginOptions},
			{"play", "toClient", "named_entity_spawn", f.NamedPlayer},
			{"play", "toClient", "spawn_entity_living", f.LivingSpawn},
			{"play", "toServer", "teleport_confirm", f.TeleportID},
			{"play", "toServer", "transaction", f.Transaction},
			{"play", "toServer", "chat_command", f.ChatCommand},
			{"play", "toServer", "attack", f.AttackPacket},
			{"play", "toServer", "punch", f.Punch},
		} {
			if _, ok := r.PacketID(tc.state, tc.dir, tc.name); ok != tc.present {
				t.Errorf("%d %s/%s/%s 实际存在=%t", p, tc.state, tc.dir, tc.name, ok)
			}
		}
		for action, pkt := range map[string]string{"attack": "use_entity", "swing": "arm_animation", "chat": "chat_message", "command": "chat_command", "use_item": "use_item"} {
			name := f.ActionPacket(action, pkt)
			if _, ok := r.PacketID("play", "toServer", name); !ok {
				t.Errorf("%d %s 缺少 %s", p, action, name)
			}
		}
		if c.WithServer("mod_negotiation", true) != Unverified || c.WithServer("mod_negotiation", false) != ServerUnavailable || c.WithServer("unknown", true) != Unsupported {
			t.Error("错误合并服务端能力")
		}
		delete(c.Features, "login")
		if fresh, _ := Describe(p); fresh.Features["login"] != SupportedFeature {
			t.Fatal("共享了可变能力表")
		}
	}
	for _, p := range []int32{3, 6, 46, 7766, 780} {
		if _, ok := Describe(p); ok {
			t.Errorf("未收录协议 %d 获准", p)
		}
	}
}
