package wire

import (
	"bytes"
	"errors"
	"sort"
)

const (
	// RegisterChannel 与 UnregisterChannel 的正文均为 NUL 分隔的频道名。
	RegisterChannel   = "minecraft:register"
	UnregisterChannel = "minecraft:unregister"
)

// ErrChannelLimit 限制单个阶段单向维护的频道集合，避免分批公告导致无界增长。
var ErrChannelLimit = errors.New("频道集合超过容量")

// EncodeChannels 对本地列表按首次出现的顺序去重。先校验单项，避免嵌入的 NUL 注入新频道。
func EncodeChannels(names []string) []byte {
	return encodeChannels(names, ValidChannel)
}

// EncodeLegacyChannels 编码早期 REGISTER 公告。
func EncodeLegacyChannels(names []string) []byte {
	return encodeChannels(names, ValidLegacyChannel)
}

func encodeChannels(names []string, valid func(string) bool) []byte {
	seen := make(map[string]struct{}, len(names))
	var b []byte
	for _, name := range names {
		if !valid(name) {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		b = append(b, name...)
		b = append(b, 0)
	}
	if len(b) == 0 {
		return []byte{0}
	}
	return b
}

// ParseChannels 解码独立的公告，不依赖会话中已有的频道。
func ParseChannels(data []byte) []string {
	names, _, _ := scanChannels(data, nil, false, ValidChannel)
	return names
}

// ChannelSet 由外层会话串行更新，零值可用。同一阶段的注册与注销只影响指定名称。
type ChannelSet struct {
	names map[string]struct{}
	bytes int
}

// Changes 只收集本批增量，同时报告非法名称。整批通过后才能发送或提交。
func (s *ChannelSet) Changes(data []byte, register bool) ([]string, bool, error) {
	return scanChannels(data, s, register, ValidChannel)
}

// LegacyChanges 与 Changes 共用容量限制和去重规则，仅替换旧式频道名校验。
func (s *ChannelSet) LegacyChanges(data []byte, register bool) ([]string, bool, error) {
	return scanChannels(data, s, register, ValidLegacyChannel)
}

// 空段与尾分隔不产生频道。会话只保留真正需要增删的名称，超出预算即停止，
// 避免在确认容量前为一整帧的所有名称建立临时列表。
func scanChannels(data []byte, s *ChannelSet, register bool, valid func(string) bool) (names []string, invalid bool, err error) {
	seen := make(map[string]struct{})
	addedBytes := 0
	for len(data) > 0 {
		var raw []byte
		raw, data, _ = bytes.Cut(data, []byte{0})
		if len(raw) == 0 {
			continue
		}
		if !valid(string(raw)) {
			invalid = true
			continue
		}
		if _, ok := seen[string(raw)]; ok {
			continue
		}
		if s != nil {
			if _, present := s.names[string(raw)]; present == register {
				continue
			}
			if register {
				addedBytes += len(raw)
				if len(s.names)+len(names) >= 8192 || s.bytes+addedBytes > 1<<20 {
					return nil, invalid, ErrChannelLimit
				}
			}
		}
		// 快照跨帧存活，应独立于读缓冲。
		name := string(raw)
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names, invalid, nil
}

// Apply 提交已由 Changes 校验的增量。上行必须在成功入队后调用。
func (s *ChannelSet) Apply(changed []string, register bool) {
	if register && len(changed) != 0 && s.names == nil {
		s.names = make(map[string]struct{}, len(changed))
	}
	for _, name := range changed {
		if register {
			s.names[name] = struct{}{}
			s.bytes += len(name)
		} else {
			delete(s.names, name)
			s.bytes -= len(name)
		}
	}
}

// Snapshot 返回排序后的独立快照，不允许调用方修改内部集合。
func (s *ChannelSet) Snapshot() []string {
	names := make([]string, 0, len(s.names))
	for name := range s.names {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
