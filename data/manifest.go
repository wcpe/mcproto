package data

import "github.com/wcpe/mcproto/profile"

// VersionStatus 表示协议数据在本仓库中的发布状态。
type VersionStatus uint8

const (
	// VersionMissing 表示目标协议已登记，但当前没有完整 Java schema 数据。
	VersionMissing VersionStatus = iota
	// VersionPending 表示 schema 已导入但还不能进入稳定支持集合。
	VersionPending
	// VersionStable 表示通过当前发布门的协议。
	VersionStable
)

// VersionSpec 是协议 manifest 的单条记录。
// 同协议补丁版本共享一条 schema，别名由 version 包维护。
type VersionSpec struct {
	Protocol             int32
	GameVersion          string
	Status               VersionStatus
	SchemaSourceProtocol int32
}

// Features 返回当前记录的原版线格式。使用前仍需判断 Status。
func (s VersionSpec) Features() profile.Features { return profile.For(s.Protocol) }

// versionManifest 是数据文件和发布状态的唯一清单。
// 新增协议须通过协议数据、会话、实体、动作和真实服务端验收后才能转为稳定。
var versionManifest = []VersionSpec{
	{Protocol: 4, GameVersion: "1.7.2", Status: VersionStable},
	{Protocol: 5, GameVersion: "1.7.10", Status: VersionStable},
	{Protocol: 47, GameVersion: "1.8.9", Status: VersionStable},
	{Protocol: 107, GameVersion: "1.9", Status: VersionStable},
	{Protocol: 108, GameVersion: "1.9.1", Status: VersionStable},
	{Protocol: 109, GameVersion: "1.9.2", Status: VersionStable},
	{Protocol: 110, GameVersion: "1.9.4", Status: VersionStable},
	{Protocol: 210, GameVersion: "1.10.2", Status: VersionStable},
	{Protocol: 315, GameVersion: "1.11", Status: VersionStable},
	{Protocol: 316, GameVersion: "1.11.2", Status: VersionStable, SchemaSourceProtocol: 315},
	{Protocol: 335, GameVersion: "1.12", Status: VersionStable},
	{Protocol: 338, GameVersion: "1.12.1", Status: VersionStable},
	{Protocol: 340, GameVersion: "1.12.2", Status: VersionStable},
	{Protocol: 393, GameVersion: "1.13", Status: VersionStable},
	{Protocol: 401, GameVersion: "1.13.1", Status: VersionStable},
	{Protocol: 404, GameVersion: "1.13.2", Status: VersionStable},
	{Protocol: 477, GameVersion: "1.14", Status: VersionStable},
	{Protocol: 480, GameVersion: "1.14.1", Status: VersionStable},
	// 1.14.2 原版服务端的状态注册表和 151 个注册项对应的包类均与 1.14.1 相同。
	{Protocol: 485, GameVersion: "1.14.2", Status: VersionStable, SchemaSourceProtocol: 480},
	{Protocol: 490, GameVersion: "1.14.3", Status: VersionStable},
	{Protocol: 498, GameVersion: "1.14.4", Status: VersionStable},
	{Protocol: 573, GameVersion: "1.15", Status: VersionStable},
	{Protocol: 575, GameVersion: "1.15.1", Status: VersionStable},
	{Protocol: 578, GameVersion: "1.15.2", Status: VersionStable},
	{Protocol: 735, GameVersion: "1.16", Status: VersionStable},
	{Protocol: 736, GameVersion: "1.16.1", Status: VersionStable},
	{Protocol: 751, GameVersion: "1.16.2", Status: VersionStable},
	{Protocol: 753, GameVersion: "1.16.3", Status: VersionStable, SchemaSourceProtocol: 751},
	{Protocol: 754, GameVersion: "1.16.5", Status: VersionStable, SchemaSourceProtocol: 751},
	{Protocol: 755, GameVersion: "1.17", Status: VersionStable},
	{Protocol: 756, GameVersion: "1.17.1", Status: VersionStable},
	{Protocol: 757, GameVersion: "1.18", Status: VersionStable},
	{Protocol: 758, GameVersion: "1.18.2", Status: VersionStable},
	{Protocol: 759, GameVersion: "1.19", Status: VersionStable},
	{Protocol: 760, GameVersion: "1.19.2", Status: VersionStable},
	{Protocol: 761, GameVersion: "1.19.3", Status: VersionStable},
	{Protocol: 762, GameVersion: "1.19.4", Status: VersionStable},
	{Protocol: 763, GameVersion: "1.20.1", Status: VersionStable},
	{Protocol: 764, GameVersion: "1.20.2", Status: VersionStable},
	{Protocol: 765, GameVersion: "1.20.4", Status: VersionStable},
	{Protocol: 766, GameVersion: "1.20.6", Status: VersionStable},
	{Protocol: 767, GameVersion: "1.21.1", Status: VersionStable},
	{Protocol: 768, GameVersion: "1.21.3", Status: VersionStable},
	{Protocol: 769, GameVersion: "1.21.4", Status: VersionStable},
	{Protocol: 770, GameVersion: "1.21.5", Status: VersionStable},
	{Protocol: 771, GameVersion: "1.21.6", Status: VersionStable},
	{Protocol: 772, GameVersion: "1.21.8", Status: VersionStable},
	{Protocol: 773, GameVersion: "1.21.10", Status: VersionStable},
	{Protocol: 774, GameVersion: "1.21.11", Status: VersionStable},
	{Protocol: 775, GameVersion: "26.1", Status: VersionStable},
	{Protocol: 776, GameVersion: "26.2", Status: VersionStable},
	{Protocol: 777, GameVersion: "26.3", Status: VersionStable},
	{Protocol: 778, GameVersion: "26.4", Status: VersionStable},
	// 26.4.1 保留 26.4 的包表，但上行游戏规则按注册表编号传输。
	{Protocol: 779, GameVersion: "26.4.1", Status: VersionStable, SchemaSourceProtocol: 778},
}

// VersionManifest 返回 manifest 的副本，避免调用方修改发布清单。
func VersionManifest() []VersionSpec {
	return append([]VersionSpec(nil), versionManifest...)
}

// IsImported 判断 manifest 是否已有协议 schema。
// pending 协议不进入 Versions，但可以由兼容性 harness 显式装载。
func IsImported(protocol int32) bool {
	_, ok := imported[protocol]
	return ok
}

var imported = func() map[int32]struct{} {
	out := make(map[int32]struct{}, len(versionManifest))
	for _, spec := range versionManifest {
		if spec.Status != VersionMissing {
			out[spec.Protocol] = struct{}{}
		}
	}
	return out
}()

// ImportedVersionManifest 返回已有 schema 的 stable 与 pending 记录。
func ImportedVersionManifest() []VersionSpec {
	out := make([]VersionSpec, 0, len(versionManifest))
	for _, spec := range versionManifest {
		if spec.Status != VersionMissing {
			out = append(out, spec)
		}
	}
	return out
}

// MissingVersions 是已登记但缺少完整 Java schema 的协议号集合。
var MissingVersions = protocolsByStatus(VersionMissing)

// MissingGameVersion 是缺失协议号到目标游戏版本名的映射。
var MissingGameVersion = gameVersionsByStatus(VersionMissing)

func protocolsByStatus(status VersionStatus) []int32 {
	protocols := make([]int32, 0, len(versionManifest))
	for _, spec := range versionManifest {
		if spec.Status == status {
			protocols = append(protocols, spec.Protocol)
		}
	}
	return protocols
}

func gameVersionsByStatus(status VersionStatus) map[int32]string {
	versions := make(map[int32]string)
	for _, spec := range versionManifest {
		if spec.Status == status {
			versions[spec.Protocol] = spec.GameVersion
		}
	}
	return versions
}
