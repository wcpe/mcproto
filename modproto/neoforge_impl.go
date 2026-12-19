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
func BuildNeoForgeClientAnnouncement(profile SimProfile) []byte {
	comps := make([]NeoForgeQueryComponent, 0, len(profile.Channels))
	for _, ch := range profile.Channels {
		comps = append(comps, NeoForgeQueryComponent{
			ID: ch, Version: "1", Flow: -1, Optional: true,
		})
	}
	// ConnectionProtocol 枚举声明序：HANDSHAKING(0) PLAY(1) STATUS(2) LOGIN(3) CONFIGURATION(4)
	if len(comps) == 0 {
		return EncodeNeoForgeRegisterQuery(nil)
	}
	return EncodeNeoForgeRegisterQuery(map[int32][]NeoForgeQueryComponent{
		1: comps, // play
		4: comps, // configuration
	})
}
