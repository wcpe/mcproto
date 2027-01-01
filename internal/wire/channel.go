package wire

import (
	"strings"
	"unicode/utf8"
)

// MaxChannelBytes 是协议字符串允许的最大字符数。显式命名空间的通道只含 ASCII。
const MaxChannelBytes = 32767

// ValidChannel 检查插件消息通道，要求非空的命名空间和路径。路径额外允许斜杠。
// 不修剪、不补命名空间，避免将非法输入悄悄投递到另一通道。
func ValidChannel(channel string) bool {
	if len(channel) > MaxChannelBytes {
		return false
	}
	colon := strings.IndexByte(channel, ':')
	if colon <= 0 || colon == len(channel)-1 {
		return false
	}
	for i := 0; i < len(channel); i++ {
		c := channel[i]
		if i == colon || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || i > colon && c == '/' {
			continue
		}
		return false
	}
	return true
}

// ValidLegacyChannel 检查 1.13 之前的频道名。旧式名称允许大写和竖线，限 20 个 UTF-16 码元。
func ValidLegacyChannel(channel string) bool {
	if channel == "" || len(channel) > 60 || !utf8.ValidString(channel) {
		return false
	}
	units := 0
	for _, r := range channel {
		if r < 32 || r == 127 {
			return false
		}
		units++
		if r > 0xffff {
			units++
		}
	}
	return units <= 20
}
