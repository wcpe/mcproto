// Package profile 描述 Java 协议的线格式。版本准入由 version 包负责，
// 这里不持有支持清单，也不以一个编号范围推断某个版本已受支持。
package profile

import "errors"

// ErrUnsupported 表示当前协议没有表达该动作的方式。
var ErrUnsupported = errors.New("当前协议不支持此操作")

// Slots 区分空槽判别、物品元数据和组件编码。
type Slots uint8

const (
	CompressedNBT Slots = iota // 旧方块 ID、损伤值及 gzip NBT
	DamageNBT
	FlatID
	Present
	Components
)

// Chunks 描述整列区块的存储和高度编码。
type Chunks uint8

const (
	Deflated Chunks = iota
	LegacySections
	Palette
	PackedHeight
	PaddedHeight
	ExtendedHeight
	TypedHeight
)

// Features 集中描述原版字段差异。布尔值表示线上存在该字段，不等于服务端已授权该操作。
type Features struct {
	HealthKey, HealthFloatType                                                    int
	WideContainerID, PlayerLoaded, UnloadZFirst, PackedVelocity                   bool
	IntEntityID, SplitLivingVelocity, NamedMetadata, FloatTeleportAngles, NBTChat bool

	Slots                                                                                Slots
	Chunks                                                                               Chunks
	Configuration, KnownPacks, LoginOptions, Compression                                 bool
	StringUUID, ProfileProperties, LoginSignature, OptionalUUID, StrictErrors, SessionID bool
	SeparateObjects, FixedPoint, NamedPlayer, LivingSpawn, SteppedMovement               bool
	Stance, TeleportID, TeleportPose, MovementFlags, Offhand                             bool
	ChatCommand, SecureProfile, AnonymousNBT, HashedClick, StateID, Transaction          bool
	AttackPacket, Punch, ChangeDirection, CancelUseItem, ShortPayload                    bool
}

// For 描述已选定协议的字段布局。只用于编解码，不负责接纳请求的协议号。
func For(p int32) Features {
	f := Features{
		WideContainerID: p >= 768, PlayerLoaded: p >= 769, UnloadZFirst: p >= 764, PackedVelocity: p >= 773,
		IntEntityID: p > 0 && p <= 5, SplitLivingVelocity: p == 4, NamedMetadata: p >= 762, FloatTeleportAngles: p >= 768, NBTChat: p >= 765,
		Configuration: p >= 764, KnownPacks: p >= 766, LoginOptions: p >= 778, Compression: p >= 47,
		StringUUID: p < 735, ProfileProperties: p >= 759, LoginSignature: p == 759 || p == 760,
		OptionalUUID: p >= 760 && p < 764, StrictErrors: p == 766 || p == 767, SessionID: p >= 776,
		SeparateObjects: p < 477, FixedPoint: p <= 47, NamedPlayer: p < 764, LivingSpawn: p < 759, SteppedMovement: p >= 777,
		Stance: p <= 5, TeleportID: p >= 107, TeleportPose: p >= 777, MovementFlags: p >= 768, Offhand: p >= 107,
		ChatCommand: p >= 759, SecureProfile: p >= 759, AnonymousNBT: p >= 764, HashedClick: p >= 770, StateID: p >= 756, Transaction: p < 755,
		AttackPacket: p >= 775, Punch: p >= 777, ChangeDirection: p >= 777, CancelUseItem: p >= 778, ShortPayload: p <= 5,
	}
	switch {
	case p >= 766:
		f.Slots = Components
	case p >= 404:
		f.Slots = Present
	case p >= 393:
		f.Slots = FlatID
	case p >= 47:
		f.Slots = DamageNBT
	}
	switch {
	case p >= 770:
		f.Chunks = TypedHeight
	case p >= 757:
		f.Chunks = ExtendedHeight
	case p >= 735:
		f.Chunks = PaddedHeight
	case p >= 477:
		f.Chunks = PackedHeight
	case p >= 107:
		f.Chunks = Palette
	case p >= 47:
		f.Chunks = LegacySections
	}
	f.HealthKey = 9
	switch {
	case p > 0 && p < 210:
		f.HealthKey = 6
	case p >= 210 && p < 477:
		f.HealthKey = 7
	case p >= 477 && p < 755:
		f.HealthKey = 8
	}
	f.HealthFloatType = 3
	if p >= 107 && p <= 760 {
		f.HealthFloatType = 2
	}
	return f
}

// ActionPacket 给出当前版本实现同一动作使用的上行包名。
// 非版本差异项保留调用方声明的名称，最终仍须由对应状态的注册表确认。
func (f Features) ActionPacket(action, packet string) string {
	switch action {
	case "chat", "command":
		if !f.ChatCommand {
			return "chat"
		}
	case "use_item":
		if !f.Offhand {
			return "block_place"
		}
	case "attack":
		if f.AttackPacket {
			return "attack"
		}
	case "swing":
		if f.Punch {
			return "punch"
		}
	}
	return packet
}
