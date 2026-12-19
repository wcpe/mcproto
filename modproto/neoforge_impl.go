package modproto

import (
	"github.com/wcpe/mcproto/internal/wire"
)

// NeoForge configuration 协商实现（1.20.2+ 现代形态）。
// 真机字节实证（neoforge-21.1.268 服务器抓包）：
// 1. 服务器发 minecraft:unregister/register（NUL 分隔通道表）宣告内建通道
// 2. 服务器发 neoforge:register 查询（ModdedNetworkQueryPayload：
//    map<protocol ordinal, set<component{id,version,flow?,optional}>>，
//    varint 计数编码；无 mod 服务器实测为空表 0x00）
// 3. 客户端回自身 neoforge:register 宣告 + minecraft:register 通道表 + brand
// 4. 服务器回 neoforge:network（NetworkPayloadSetup 协商结果）完成
// 不回查询=vanilla 客户端，服务器按兼容路径放行（实证 nf0 joined）。

// EncodeNeoForgeRegisterQuery 编码 neoforge:register 负载。
// entries: protocol ordinal -> 组件表。空表=单一 0x00（与实证字节一致）。
func EncodeNeoForgeRegisterQuery(entries map[int32][]NeoForgeQueryComponent) []byte {
	w := wire.NewWriterCap(64)
	w.VarInt(int32(len(entries)))
	for proto, comps := range entries {
		w.VarInt(proto)
		w.VarInt(int32(len(comps)))
		for _, c := range comps {
			w.String(c.ID)
			w.String(c.Version)
			// flow optional：byte 有值标记+枚举 varint（0=clientbound 1=serverbound）
			if c.Flow >= 0 {
				w.Bool(true)
				w.VarInt(c.Flow)
			} else {
				w.Bool(false)
			}
			w.Bool(c.Optional)
		}
	}
	return w.Bytes()
}

// NeoForgeQueryComponent 查询组件。
type NeoForgeQueryComponent struct {
	ID       string
	Version  string
	Flow     int32 // -1=双向（optional empty）
	Optional bool
}

// BuildNeoForgeClientAnnouncement 按画像构造客户端 neoforge:register 宣告。
// mod 通道按 configuration(2) 与 play(4) 双协议域宣告——语义：我们声称
// 这些通道在两阶段都可收发。版本统一 "1"（mod 协议版本由 mod 自定）。
// neoforge 内建协商通道（NetworkInitialization 权威清单，版本全 "1" 全 optional）：
// 客户端必须宣告这些通道——服务器注册为 optional，客户端缺失会被静默丢弃，
// 但服务器协商后无条件发 extensible_enum_data 等配置载荷，
// 通道不在协商结果里即 UnsupportedOperationException 断连（真机实证）。
// 通道精确流向表（NetworkInitialization 注册方法权威提取）：
// flow 必须精确匹配——双向宣告（空 flow）对定向注册组件即
// negotiation.failure.flow.client.missing 断连（真机实证）。
// PacketFlow 枚举序（1.21.1 srg jar 字节码权威）：SERVERBOUND(0) CLIENTBOUND(1)。
type neoForgeChannelSpec struct {
	id    string
	flow  int32 // 0=serverbound 1=clientbound -1=双向
	proto int32 // 1=play 4=configuration，5=两者皆注册
}

var neoForgeChannelSpecs = []neoForgeChannelSpec{
	{"neoforge:config_file", 1, 5},                    // commonToClient 双向阶段注册
	{"neoforge:frozen_registry_sync_start", 1, 4},
	{"neoforge:frozen_registry", 1, 4},
	{"neoforge:frozen_registry_sync_completed", -1, 4}, // configurationBidirectional
	{"neoforge:known_registry_data_maps", 1, 4},
	{"neoforge:extensible_enum_data", 1, 4},
	{"neoforge:feature_flags", 1, 4},
	{"neoforge:known_registry_data_maps_reply", 0, 4},
	{"neoforge:extensible_enum_ack", 0, 4},
	{"neoforge:feature_flags_ack", 0, 4},
	{"neoforge:advanced_add_entity", 1, 1},
	{"neoforge:advanced_open_screen", 1, 1},
	{"neoforge:auxiliary_light_data", 1, 1},
	{"neoforge:registry_data_map_sync", 1, 1}, // playToClient（非 configuration！）
	{"neoforge:advanced_container_set_data", 1, 1},
	{"neoforge:recipe_content", 1, 1},
	{"neoforge:sync_attachments", 1, 1},
}


func BuildNeoForgeClientAnnouncement(profile SimProfile) []byte {
	// ConnectionProtocol 枚举声明序：HANDSHAKING(0) PLAY(1) STATUS(2) LOGIN(3) CONFIGURATION(4)
	play := []NeoForgeQueryComponent{}
	cfg := []NeoForgeQueryComponent{}
	for _, spec := range neoForgeChannelSpecs {
		comp := NeoForgeQueryComponent{ID: spec.id, Version: "1", Flow: spec.flow, Optional: true}
		if spec.proto == 1 || spec.proto == 5 {
			play = append(play, comp)
		}
		if spec.proto == 4 || spec.proto == 5 {
			cfg = append(cfg, comp)
		}
	}
	// 画像自定义通道：无流向信息按双向公开注册（mod 自定义通道惯例）
	for _, ch := range profile.Channels {
		comp := NeoForgeQueryComponent{ID: ch, Version: "1", Flow: -1, Optional: true}
		play = append(play, comp)
		cfg = append(cfg, comp)
	}
	return EncodeNeoForgeRegisterQuery(map[int32][]NeoForgeQueryComponent{
		1: play,
		4: cfg,
	})
}
