package modproto

import (
	"fmt"
	"sync"

	"github.com/wcpe/mcproto/internal/wire"
)

// Forge FML3（Forge 1.20.1，FMLNETWORK=FML3）握手客户端。
// 格式依据 forge-1.20.1-47.3.0 net.minecraftforge.network 字节码逆向，见设计文档。
//
// 握手序列（login 态，fml:loginwrapper 包裹通道内 fml:handshake 目标通道）：
// server S2CModList → client C2SModListReply →
// server S2CRegistry*N → client C2SAcknowledge*N → 握手完成进 play。
// 包裹负载：ResourceLocation(目标通道) + varint 载荷长度 + 消息体。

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
// 格式（官方源码 LoginWrapper.wrapPacket 权威）：
// writeResourceLocation(目标通道) + writeVarInt(载荷长度) + writeBytes(载荷)。
// 登录序号相关性由外层 vanilla login_plugin 包 messageId 承担，不在包裹内。
type ForgeWrapper struct {
	Channel string // 目标通道（通常 fml:handshake）
	Body    []byte // 消息体
}

// ParseForgeWrapper 解包裹。
func ParseForgeWrapper(data []byte) (ForgeWrapper, error) {
	r := wire.NewReader(data)
	ch := r.String(256)
	if r.Err() != nil {
		return ForgeWrapper{}, fmt.Errorf("wrapper 通道读取失败: %w", r.Err())
	}
	length := r.VarInt()
	if r.Err() != nil {
		return ForgeWrapper{}, fmt.Errorf("wrapper 长度读取失败: %w", r.Err())
	}
	if int(length) != r.Remaining() {
		return ForgeWrapper{}, fmt.Errorf("wrapper 长度 %d 与实际 %d 不符", length, r.Remaining())
	}
	body := r.Rest()
	return ForgeWrapper{Channel: ch, Body: body}, nil
}

// EncodeForgeWrapper 打包裹。
func EncodeForgeWrapper(channel string, body []byte) []byte {
	w := wire.NewWriterCap(len(channel) + len(body) + 16)
	w.String(channel)
	w.VarInt(int32(len(body)))
	w.Write(body)
	return w.Bytes()
}

// ForgeModList S2CModList 解包结果。
type ForgeModList struct {
	Mods               []string
	Channels           map[string]string // 通道 -> 版本
	Registries         []string
	DataPackRegistries []string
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
	// 第四段：数据包注册表（resloc 列表，官方源码 1.20.1 权威格式）
	count = r.VarInt()
	for i := int32(0); i < count; i++ {
		out.DataPackRegistries = append(out.DataPackRegistries, r.String(256))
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
	// 官方格式：registries 为 resloc->hash 键值对（hash 可空串）
	w.VarInt(int32(len(registries)))
	for _, reg := range registries {
		w.String(reg)
		w.String("")
	}
	return w.Bytes()
}

// EncodeForgeAcknowledge 构造 C2SAcknowledge 消息体（空）。
func EncodeForgeAcknowledge() []byte {
	return []byte{}
}

// FML 握手消息鉴别符（SimpleChannel 包 id，官方 NetworkInitialization 权威）。
const (
	forgeMsgS2CModList      = 1
	forgeMsgC2SModListReply = 2
	forgeMsgS2CRegistry     = 3
	forgeMsgS2CConfigData   = 4
	forgeMsgS2CModData      = 5
	forgeMsgC2SAcknowledge  = 99
)

// ForgeHandshakeState FML 握手状态机（client 侧）。
// 每条消息体首 varint 为鉴别符；应答规则：
// S2CModList(1)→C2SModListReply(2)；S2CRegistry(3)/S2CConfigData(4)→C2SAcknowledge(99)；
// S2CModData(5) 无应答；其余服务器单向信息不回。
type ForgeHandshakeState struct {
	profile     SimProfile
	mu          sync.Mutex
	observation HandshakeObservation
}

// NewForgeHandshake 建状态机。
func NewForgeHandshake(profile SimProfile) *ForgeHandshakeState {
	return &ForgeHandshakeState{profile: profile, observation: notAttempted(LoaderForge, "login")}
}

// Observation 返回 Forge 登录握手的当前结果。
func (s *ForgeHandshakeState) Observation() HandshakeObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.observation
}

// MarkCompleted 由调用方在收到服务端确认握手完成的阶段信号后调用。
func (s *ForgeHandshakeState) MarkCompleted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.observation.Status != HandshakeFailed {
		s.observation.Status = HandshakeCompleted
		s.observation.Reason = ""
	}
}

// MarkFailed 记录真实握手失败。
func (s *ForgeHandshakeState) MarkFailed(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observation.Status = HandshakeFailed
	s.observation.Reason = reason
}

// HandleLoginWrapper 处理一条登录包裹，返回应答消息体与是否需要回包。
// 调用方负责用相同 messageId 走 login_plugin_response 回包。
func (s *ForgeHandshakeState) HandleLoginWrapper(w ForgeWrapper) (responseBody []byte, respond bool) {
	if w.Channel != ForgeHandshakeChannel {
		return nil, false
	}
	s.mu.Lock()
	if !s.observation.isTerminal() {
		s.observation.Status = HandshakeInProgress
	}
	s.mu.Unlock()
	if len(w.Body) < 1 {
		s.MarkFailed("空的 Forge 握手消息")
		return nil, false
	}
	r := wire.NewReader(w.Body)
	discrim := int(r.VarInt())
	switch discrim {
	case forgeMsgS2CModList:
		mods := make([]string, 0, len(s.profile.Mods))
		for _, m := range s.profile.Mods {
			mods = append(mods, m.ID)
		}
		// 通道表回显服务端版本（宣称全兼容）+ 补上自有核心通道
		channels := map[string]string{}
		if ml, err := ParseForgeModList(w.Body[r.Offset():]); err == nil {
			for ch, ver := range ml.Channels {
				channels[ch] = ver
			}
		}
		channels[ForgeHandshakeChannel] = "FML3"
		channels[ForgePlayChannel] = "FML3"
		// 应答：鉴别符 2 + modlist reply（mods/通道表/注册表hash表）
		out := wire.NewWriterCap(len(w.Body) + 32)
		out.VarInt(forgeMsgC2SModListReply)
		out.Write(EncodeForgeModListReply(mods, channels, nil))
		return out.Bytes(), true
	case forgeMsgS2CRegistry, forgeMsgS2CConfigData:
		// ack：鉴别符 99 空体
		out := wire.NewWriterCap(2)
		out.VarInt(forgeMsgC2SAcknowledge)
		return out.Bytes(), true
	case forgeMsgS2CModData:
		// 官方 noResponse——消费不回包（respond=false，
		// 否则胶水层会把 nil 体编成空包裹发出，服务器报 empty payload）
		return nil, false
	}
	return nil, false
}

// ForgeChannels 画像应宣告的 minecraft:register 通道集。
func ForgeChannels(profile SimProfile) []string {
	out := []string{ForgeNetVersion, ForgeHandshakeChannel, ForgePlayChannel}
	out = append(out, profile.Channels...)
	return out
}

// ParseForgeModListReply 解 C2SModListReply（客户端应答，三段式：
// mods/通道表/注册表hash表——与 S2C 四段式不对称）。
func ParseForgeModListReply(body []byte) (ForgeModList, error) {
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
		reg := r.String(256)
		r.String(256) // hash 值（压测不关心）
		out.Registries = append(out.Registries, reg)
	}
	if r.Err() != nil {
		return out, fmt.Errorf("modlist reply 解析失败: %w", r.Err())
	}
	return out, nil
}

// ForgePlayHandshakeState play 态 FML3 握手状态。
type ForgePlayHandshakeState struct {
	profile SimProfile
}

// NewForgePlayHandshake 创建 Forge play 阶段握手状态。
func NewForgePlayHandshake(profile SimProfile) *ForgePlayHandshakeState {
	return &ForgePlayHandshakeState{profile: profile}
}

// Handle 消费未包裹的 fml:handshake play 负载并返回客户端应答。
func (s *ForgePlayHandshakeState) Handle(data []byte) ([]byte, bool) {
	r := wire.NewReader(data)
	discrim := int(r.VarInt())
	if r.Err() != nil {
		return nil, false
	}
	switch discrim {
	case forgeMsgS2CModList:
		modList, err := ParseForgeModList(r.Rest())
		if err != nil {
			return nil, false
		}
		mods := make([]string, 0, len(s.profile.Mods))
		for _, mod := range s.profile.Mods {
			mods = append(mods, mod.ID)
		}
		channels := map[string]string{}
		for channel, version := range modList.Channels {
			channels[channel] = version
		}
		channels[ForgeHandshakeChannel] = "FML3"
		channels[ForgePlayChannel] = "FML3"
		out := wire.NewWriterCap(len(data) + 32)
		out.VarInt(forgeMsgC2SModListReply)
		out.Write(EncodeForgeModListReply(mods, channels, nil))
		return out.Bytes(), true
	case forgeMsgS2CRegistry, forgeMsgS2CConfigData:
		out := wire.NewWriterCap(2)
		out.VarInt(forgeMsgC2SAcknowledge)
		return out.Bytes(), true
	case forgeMsgS2CModData, forgeMsgC2SAcknowledge:
		return nil, true
	default:
		return nil, false
	}
}

// HandleForgePlayPayload play 态 fml:handshake 负载处理。
// 返回应答负载和是否识别。nil 应答表示消费但不回包。
func HandleForgePlayPayload(profile SimProfile, data []byte) ([]byte, bool) {
	return NewForgePlayHandshake(profile).Handle(data)
}
