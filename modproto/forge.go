package modproto

import (
	"fmt"

	"github.com/wcpe/mcproto/internal/wire"
)

// Forge FML3（Forge 1.20.1，FMLNETWORK=FML3）握手客户端。
// 格式依据 forge-1.20.1-47.3.0 net.minecraftforge.network 字节码逆向，见设计文档。
//
// 握手序列（login 态，fml:loginwrapper 包裹通道内 fml:handshake 目标通道）：
// server S2CModList → client C2SModListReply →
// server S2CRegistry*N → client C2SAcknowledge*N → 握手完成进 play。
// 包裹负载：ResourceLocation(目标通道) + varint index + 消息体。

const (
	// ForgeLoginWrapper Forge 登录包裹通道。
	ForgeLoginWrapper = "fml:loginwrapper"
	// ForgeHandshakeChannel FML 握手目标通道。
	ForgeHandshakeChannel = "fml:handshake"
	// ForgePlayChannel FML play 态自定义负载通道。
	ForgePlayChannel = "fml:play"
	// ForgeNetVersion 网络版本标记通道。
	ForgeNetVersion = "fml:netversion"
)

// ForgeWrapper 一条 fml:loginwrapper 包裹消息解包。
type ForgeWrapper struct {
	Channel string // 目标通道（通常 fml:handshake）
	Index   int32  // 登录相关序号（回显用）
	Body    []byte // 消息体
}

// ParseForgeWrapper 解包裹：ResourceLocation + varint index + 剩余字节。
func ParseForgeWrapper(data []byte) (ForgeWrapper, error) {
	r := wire.NewReader(data)
	ch := r.String(256)
	if r.Err() != nil {
		return ForgeWrapper{}, fmt.Errorf("wrapper 通道读取失败: %w", r.Err())
	}
	idx := r.VarInt()
	if r.Err() != nil {
		return ForgeWrapper{}, fmt.Errorf("wrapper index 读取失败: %w", r.Err())
	}
	body := r.Rest()
	return ForgeWrapper{Channel: ch, Index: idx, Body: body}, nil
}

// EncodeForgeWrapper 打包裹。
func EncodeForgeWrapper(channel string, index int32, body []byte) []byte {
	w := wire.NewWriterCap(len(channel) + len(body) + 16)
	w.String(channel)
	w.VarInt(index)
	w.Write(body)
	return w.Bytes()
}

// ForgeModList S2CModList 解包结果。
type ForgeModList struct {
	Mods       []string
	Channels   map[string]string // 通道 -> 版本
	Registries []string
}

// ParseForgeModList 解 S2CModList 消息体。
func ParseForgeModList(body []byte) (ForgeModList, error) {
	r := wire.NewReader(body)
	out := ForgeModList{Channels: map[string]string{}}
	count := r.VarInt()
	for i := int32(0); i < count; i++ {
		out.Mods = append(out.Mods, r.String(256))
	}
	count = r.VarInt()
	for i := int32(0); i < count; i++ {
		ch := r.String(256)
		ver := r.String(64)
		out.Channels[ch] = ver
	}
	count = r.VarInt()
	for i := int32(0); i < count; i++ {
		out.Registries = append(out.Registries, r.String(256))
	}
	if r.Err() != nil {
		return out, fmt.Errorf("modlist 解析失败: %w", r.Err())
	}
	return out, nil
}

// EncodeForgeModListReply 构造 C2SModListReply 消息体。
// mods 为 modid 列表；channels 为通道版本表；registries 为注册表名->空串映射键集。
func EncodeForgeModListReply(mods []string, channels map[string]string, registries []string) []byte {
	w := wire.NewWriterCap(128)
	w.VarInt(int32(len(mods)))
	for _, m := range mods {
		w.String(m)
	}
	w.VarInt(int32(len(channels)))
	for ch, ver := range channels {
		w.String(ch)
		w.String(ver)
	}
	w.VarInt(int32(len(registries)))
	for _, reg := range registries {
		w.String(reg)
	}
	return w.Bytes()
}

// EncodeForgeAcknowledge 构造 C2SAcknowledge 消息体（空）。
func EncodeForgeAcknowledge() []byte {
	return []byte{}
}

// ForgeHandshakeState FML 握手状态机（client 侧）。
// 按序应答：收到 modlist 回 reply，收到 registry/config 回 ack。
type ForgeHandshakeState struct {
	profile  SimProfile
	modlist  ForgeModList
	gotList  bool
	ackCount int
}

// NewForgeHandshake 建状态机。
func NewForgeHandshake(profile SimProfile) *ForgeHandshakeState {
	return &ForgeHandshakeState{profile: profile}
}

// HandleLoginWrapper 处理一条登录包裹，返回应答消息体与是否需要回包。
// 调用方负责用相同 index 打包裹走 login_plugin_response。
func (s *ForgeHandshakeState) HandleLoginWrapper(w ForgeWrapper) (responseBody []byte, respond bool) {
	if w.Channel != ForgeHandshakeChannel {
		return nil, false
	}
	if !s.gotList {
		// 第一条视为 S2CModList
		ml, err := ParseForgeModList(w.Body)
		if err == nil {
			s.modlist = ml
		}
		s.gotList = true
		mods := make([]string, 0, len(s.profile.Mods))
		for _, m := range s.profile.Mods {
			mods = append(mods, m.ID)
		}
		// 通道表回显服务端版本（宣称全兼容）
		channels := map[string]string{}
		for ch, ver := range ml.Channels {
			channels[ch] = ver
		}
		channels[ForgeHandshakeChannel] = "FML3"
		channels[ForgePlayChannel] = "FML3"
		regs := ml.Registries
		return EncodeForgeModListReply(mods, channels, regs), true
	}
	// 后续一律 ack（registry/config 数据直接吞——压测不需要真注册表内容）
	s.ackCount++
	return EncodeForgeAcknowledge(), true
}

// ForgeChannels 画像应宣告的 minecraft:register 通道集。
func ForgeChannels(profile SimProfile) []string {
	out := []string{ForgeNetVersion, ForgeHandshakeChannel, ForgePlayChannel}
	out = append(out, profile.Channels...)
	return out
}
