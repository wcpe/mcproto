package nbt

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

func TestTaggedItemListValidation(t *testing.T) {
	cyclic := map[string]any{}
	cyclic["cycle"] = cyclic
	for _, bad := range []any{
		[]any{int32(1), "mixed"},
		map[string]any{"unsupported": struct{}{}},
		map[string]any{"nested": []any{[]any{int16(1), int8(2)}}},
		map[string]any{"long": strings.Repeat("a", 65536)},
		cyclic,
	} {
		w := wire.NewWriter()
		w.Byte(42)
		if err := WriteTagged(w, bad, true); !errors.Is(err, ErrInvalidTag) || !bytes.Equal(w.Bytes(), []byte{42}) {
			t.Fatalf("无效标签不应产生部分输出: %v", err)
		}
	}
	w := wire.NewWriter()
	if err := WriteTagged(w, []any{int8(1), int8(-2)}, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.Bytes(), []byte{9, 1, 0, 0, 0, 2, 1, 0xfe}) {
		t.Fatal("同类型列表的编码不符")
	}
}

func TestTaggedItemJavaStrings(t *testing.T) {
	// Java DataOutput.writeUTF 的独立参考字节。标签名和文本值都按编码后的长度写入。
	const text = "A\x00中😀"
	const encoded = "\x00\x0cA\xc0\x80中\xed\xa0\xbd\xed\xb8\x80"
	w := wire.NewWriter()
	if err := WriteTagged(w, map[string]any{text: text}, true); err != nil {
		t.Fatal(err)
	}
	want := "\x0a\x00\x00\x08" + encoded + encoded + "\x00"
	if !bytes.Equal(w.Bytes(), []byte(want)) {
		t.Errorf("标签名或文本与 Java 编码不符: %x", w.Bytes())
	}
	// 65535 个编码字节仍可表示，超过一个字节也不能截断长度后写出。
	limit := strings.Repeat("😀", 10922) + "中"
	w.Reset()
	if err := WriteTagged(w, limit, false); err != nil || w.Len() != 65538 || !bytes.Equal(w.Bytes()[:3], []byte{8, 255, 255}) {
		t.Errorf("合法的最长字符串被拒绝或长度错误: %v", err)
	}
	for _, bad := range []any{limit + "a", map[string]any{limit + "a": int8(1)}} {
		w.Reset()
		if err := WriteTagged(w, bad, false); !errors.Is(err, ErrInvalidTag) || w.Len() != 0 {
			t.Error("超出 Java UTF 字节上限的标签不应部分写入")
		}
	}
}
