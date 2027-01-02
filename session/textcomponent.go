package session

import (
	"strings"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
)

// 文本组件解码：1.20.3（协议 765）起 disconnect/kick 等原因字段
// 从 JSON 字符串改为网络形 NBT 文本组件——按字符串读会得到乱码。
// 版本感知解码：765+ 读 NBT 提取文本，之前读 JSON 串原样返回。

// readReasonText 按协议版本从包体读断开原因文本。
// 765+ 消费剩余全部字节作 NBT；765 前读 varint 字符串。
func readReasonText(protocol int32, r *wire.Reader) string {
	if profile.For(protocol).NBTChat {
		raw := r.Rest()
		typed := wire.NewReader(raw)
		v := nbt.ReadTagged(typed, false)
		if typed.Err() == nil && typed.Remaining() == 0 {
			switch value := v.(type) {
			case string:
				return value
			case map[string]any:
				return flattenTextComponent(value)
			}
		}
		// 兼容旧代理和既有测试桩直接传入的 compound 内容，须完整消费才认可。
		legacy := wire.NewReader(raw)
		body := nbt.ReadNetworkRoot(legacy)
		if legacy.Err() != nil || legacy.Remaining() != 0 {
			return ""
		}
		return flattenTextComponent(body)
	}
	return r.String(262144)
}

// flattenTextComponent 提取 NBT 文本组件的纯文本：text 字段递归拼接 extra 列表。
// 聊天组件的显示样式（颜色/字体）对诊断无意义，只取文字。
func flattenTextComponent(v map[string]any) string {
	var sb strings.Builder
	writeComponentText(&sb, v)
	return sb.String()
}

func writeComponentText(sb *strings.Builder, v map[string]any) {
	if t, ok := v["text"].(string); ok {
		sb.WriteString(t)
	}
	// translate 形组件兜底：无 text 时给出 translate 键防空白
	if sb.Len() == 0 {
		if tr, ok := v["translate"].(string); ok {
			sb.WriteString(tr)
		}
	}
	if extra, ok := v["extra"].([]any); ok {
		for _, e := range extra {
			if m, ok := e.(map[string]any); ok {
				writeComponentText(sb, m)
			}
		}
	}
}
