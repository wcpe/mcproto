package session

import (
	"testing"

	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
)

func TestReadReasonTextNbtPath(t *testing.T) {
	// 765+ NBT 文本组件：text + extra 嵌套拼接
	w := wire.NewWriterCap(64)
	nbt.WriteNetworkRoot(w, map[string]any{
		"text": "服务器维护中",
		"extra": []any{
			map[string]any{"text": "，请稍后再试"},
		},
	})
	r := wire.NewReader(w.Bytes())
	got := readReasonText(765, r)
	if got != "服务器维护中，请稍后再试" {
		t.Errorf("NBT 文本提取错误: %q", got)
	}
}

func TestReadReasonTextLegacyJsonPath(t *testing.T) {
	// 765 前 varint 字符串原样
	w := wire.NewWriterCap(64)
	w.String(`{"text":"bye"}`)
	r := wire.NewReader(w.Bytes())
	got := readReasonText(763, r)
	if got != `{"text":"bye"}` {
		t.Errorf("legacy 字符串路径错误: %q", got)
	}
}

func TestReadReasonTextTranslateFallback(t *testing.T) {
	// translate 形组件无 text 时回退 translate 键防空白
	w := wire.NewWriterCap(64)
	nbt.WriteNetworkRoot(w, map[string]any{"translate": "multiplayer.disconnect.kicked"})
	r := wire.NewReader(w.Bytes())
	got := readReasonText(770, r)
	if got != "multiplayer.disconnect.kicked" {
		t.Errorf("translate 兜底错误: %q", got)
	}
}
