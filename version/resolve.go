package version

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/wcpe/mcproto/data"
)

// ReleaseInfo 记录正式版名称、共享协议的补丁版本和原版验收所用的 Java 主版本。
// Status 代表当前清单的准入状态。查询成功不表示可以用该协议连接。
type ReleaseInfo struct {
	Protocol    int32
	GameVersion string
	Aliases     []string
	JavaMajor   int
	Status      data.VersionStatus
}

// 仅在初始化时解析受版本控制的来源锁。别名和 Java 版本只有这一份来源，
// 支持范围仍由清单决定。缺少来源或名称冲突时禁止悄悄指向其他版本。
var releaseIndex, releaseNumbers = releaseLookup()

func releaseLookup() (map[int32]ReleaseInfo, map[string]int32) {
	var src struct {
		Protocols map[int32]struct {
			GameVersion string
			Aliases     []string
			Java        int
		}
	}
	body, err := data.Protos.ReadFile("sources.json")
	if err != nil || json.Unmarshal(body, &src) != nil {
		panic("无法读取内嵌版本来源")
	}
	index, numbers := map[int32]ReleaseInfo{}, map[string]int32{}
	for _, spec := range data.VersionManifest() {
		p := spec.Protocol
		source, exists := src.Protocols[p]
		if spec.Status != data.VersionMissing && (!exists || source.GameVersion != spec.GameVersion || source.Java <= 0) {
			panic("内嵌版本来源与协议清单不符")
		}
		index[p] = ReleaseInfo{Protocol: p, GameVersion: spec.GameVersion, Aliases: source.Aliases, JavaMajor: source.Java, Status: spec.Status}
		for _, name := range append([]string{spec.GameVersion, strconv.Itoa(int(p))}, source.Aliases...) {
			if _, dup := numbers[name]; dup || name == "" {
				panic("重复或空的协议名称")
			}
			numbers[name] = p
		}
	}
	return index, numbers
}

// LookupRelease 可用于诊断尚未开放的版本。修改返回的别名不影响后续查询。
func LookupRelease(name string) (ReleaseInfo, bool) {
	id, ok := releaseNumbers[strings.TrimSpace(name)]
	if !ok {
		return ReleaseInfo{}, false
	}
	info := releaseIndex[id]
	info.Aliases = slices.Clone(info.Aliases)
	return info, true
}

func releases(includePending bool) map[string]int32 {
	out := make(map[string]int32, len(releaseIndex))
	for p, spec := range releaseIndex {
		if spec.Status != data.VersionStable && !(includePending && spec.Status == data.VersionPending) {
			continue
		}
		out[spec.GameVersion] = p
		for _, name := range spec.Aliases {
			out[name] = p
		}
	}
	return out
}

// ImportedReleases 返回正式版名到协议号的副本，供验收工具逐补丁版本启动服务端。
// 其中包含待验证协议，普通调用方应使用 Resolve。
func ImportedReleases() map[string]int32 { return releases(true) }

// Releases 返回默认可用的正式版名到协议号的副本。补丁版本不会被合并成主版本。
func Releases() map[string]int32 { return releases(false) }

// Resolve 精确匹配游戏版本或协议号。未知或尚未开放的版本不参与握手。
func Resolve(name string) (int32, bool) {
	p, ok := releaseNumbers[strings.TrimSpace(name)]
	if !ok || !Supported(p) {
		return 0, false
	}
	return p, true
}
