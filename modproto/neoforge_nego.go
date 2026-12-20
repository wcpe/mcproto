package modproto

import (
	"strings"
)

// NeoForgeNegotiator configuration 阶段协商状态机（1.21.x 实证格式）。
// 协商链（neoforge-21.1.268 真机抓包+官方源码交叉验证）：
// 1. 客户端首先 minecraft:register 宣告支持的通道集（含 neoforge 内建+mod 通道）
// 2. 服务器 neoforge:register 查询 → 回客户端宣告（BuildNeoForgeClientAnnouncement）
// 3. 服务器各协商任务下发 → 对应 reply/ack 通道回空表/空体：
//    neoforge:known_registry_data_maps → known_registry_data_maps_reply（空 map）
//    neoforge:feature_flags → feature_flags_ack（空）
//    neoforge:extensible_enum → extensible_enum_ack（空）
// 4. neoforge:network（NetworkPayloadSetup）到达=协商结果，消费即完成
type NeoForgeNegotiator struct {
	profile   SimProfile
	registered bool
}

// NewNeoForgeNegotiator 建协商器。
func NewNeoForgeNegotiator(profile SimProfile) *NeoForgeNegotiator {
	return &NeoForgeNegotiator{profile: profile}
}

// NeoForge 内建协商通道集（真机 minecraft:register 抓包实证）。
var neoForgeBuiltinChannels = []string{
	"minecraft:register", "minecraft:unregister",
	"neoforge:register", "neoforge:network", "neoforge:modded_network_setup_failed",
	"c:version", "c:register",
	"neoforge:feature_flags_ack", "neoforge:known_registry_data_maps_reply",
	"neoforge:extensible_enum_ack", "neoforge:frozen_registry_sync_completed",
}

// InitialRegistration 客户端首发包：minecraft:register 通道表。
// 协商链的起点由客户端主动——服务器据此判定 modded 能力与任务分派。
func (n *NeoForgeNegotiator) InitialRegistration() (channel string, data []byte) {
	channels := append([]string{}, neoForgeBuiltinChannels...)
	channels = append(channels, n.profile.Channels...)
	return "minecraft:register", ChannelRegistration(channels)
}

// NeoForgeResponse 一条协商应答。
type NeoForgeResponse struct {
	Channel string
	Data    []byte
}

// HandlePayload 处理一条 configuration 入向负载。
// 返回应答列表——空为无需应答。
func (n *NeoForgeNegotiator) HandlePayload(channel string, data []byte) []NeoForgeResponse {
	out := []NeoForgeResponse{}
	mk := func(ch string, d []byte) {
		out = append(out, NeoForgeResponse{Channel: ch, Data: d})
	}
	switch channel {
	case "neoforge:register":
		// 查询→客户端宣告：镜像服务端组件版本（协商版本匹配硬性要求——
		// 硬编码版本号随 NeoForge 版本漂移必腐，实测 20.4.253 incompatible）。
		cfgQ, playQ, err := DecodeNeoForgeRegisterQuery(data)
		if err != nil {
			mk("neoforge:register", BuildNeoForgeClientAnnouncement(n.profile))
			break
		}
		mk("neoforge:register", MirrorNeoForgeAnnouncement(cfgQ, playQ, n.profile))
	case "neoforge:known_registry_data_maps":
		// 空表应答=客户端无缓存，服务器全量同步（map count 0）
		mk("neoforge:known_registry_data_maps_reply", []byte{0})
	case "neoforge:feature_flags":
		// ack 为 unit codec——零字节负载（官方源码 StreamCodec.unit 权威）
		mk("neoforge:feature_flags_ack", []byte{})
	case "neoforge:extensible_enum_data":
		mk("neoforge:extensible_enum_ack", []byte{})
	case "neoforge:frozen_registry_sync_completed":
		// 注册表同步端到端回声：服务器发 completed 收尾，
		// 客户端回同名空负载完成 SyncRegistries 任务（unit codec 零字节）
		mk("neoforge:frozen_registry_sync_completed", []byte{})
	case "neoforge:network", "neoforge:frozen_registry_sync_start",
		"neoforge:frozen_registry", "neoforge:config_file",
		"neoforge:registry_data_map_sync", "neoforge:modded_network_setup_failed":
		// 协商结果/同步数据/配置文件：消费不答
	case "minecraft:register", "minecraft:unregister", "minecraft:brand":
		// 服务器宣告：消费
	default:
		// mod 自有通道流量：消费（协商阶段不主动应答）
		_ = strings.TrimSpace(channel)
	}
	return out
}
