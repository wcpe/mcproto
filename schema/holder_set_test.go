package schema

import (
	"bytes"
	"slices"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

// 工具组件中的方块集合来自 ByteBufCodecs.holderSet。0 后面是标签名，1 是空列表。
func TestHolderSetWire(t *testing.T) {
	reg := regWith(t, map[string]string{"IDSet": `["registryEntryHolderSet",{"base":{"name":"name","type":"string"},"otherwise":{"name":"ids","type":"varint"}}]`})
	ty, _ := reg.Lookup("IDSet")
	for _, tc := range []struct {
		body  []byte
		value map[string]any
	}{
		{[]byte{0, 3, 'a', ':', 'b'}, map[string]any{"name": "a:b"}},
		{[]byte{1}, map[string]any{"ids": []any{}}},
		{[]byte{3, 0, 0xac, 2}, map[string]any{"ids": []any{int32(0), int32(300)}}},
	} {
		r := wire.NewReader(append(bytes.Clone(tc.body), 0x56))
		raw, err := Read(reg, ty, r, nil)
		got, ok := raw.(map[string]any)
		wantIDs, _ := tc.value["ids"].([]any)
		ids, isList := got["ids"].([]any)
		if err != nil || !ok || got["name"] != tc.value["name"] || isList != (wantIDs != nil) || !slices.Equal(ids, wantIDs) || r.Remaining() != 1 || r.Byte() != 0x56 {
			t.Errorf("集合内容或边界不符，样本 %x", tc.body)
		}
		w := wire.NewWriter()
		if err := Write(reg, ty, tc.value, w, nil); err != nil || !bytes.Equal(w.Bytes(), tc.body) {
			t.Errorf("集合编码 %x，期望 %x，错误 %v", w.Bytes(), tc.body, err)
		}
	}
	for _, bad := range [][]byte{{0, 0}, {0, 2, 'a'}, {3, 1}, {0xff, 0xff, 0xff, 0xff, 7}, {0xff, 0xff, 0xff, 0xff, 15}} {
		if _, err := Read(reg, ty, wire.NewReader(bad), nil); err == nil {
			t.Errorf("接受了无效集合 %x", bad)
		}
	}
	for _, bad := range []map[string]any{{}, {"name": ""}, {"ids": []any{int32(-1)}}, {"name": "a:b", "ids": []any{}}} {
		if err := Write(reg, ty, bad, wire.NewWriter(), nil); err == nil {
			t.Error("接受了无效的注册表集合")
		}
	}
}
