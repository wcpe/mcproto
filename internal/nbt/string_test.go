package nbt

import (
	"errors"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

// 直接构造 TAG_String 的 DataOutput.writeUTF 字节，覆盖混合文本与不完整的代理项。
func TestReadTaggedJavaStrings(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"\x08\x00\x04A中", "A中"},
		{"\x08\x00\x04\xf0\x9f\x98\x80", "😀"},
		{"\x08\x00\x0cA\xc0\x80中\xed\xa0\xbd\xed\xb8\x80", "A\x00中😀"},
	} {
		r := wire.NewReader([]byte(tc.raw))
		if got := ReadTagged(r, false); got != tc.want || r.Err() != nil || r.Remaining() != 0 {
			t.Errorf("字符串解析错误 %q %v", got, r.Err())
		}
	}
	for _, raw := range []string{"\x08\x00\x03\xed\xa0\xbd", "\x08\x00\x03\xed\xb8\x80", "\x08\x00\x02\xc0\x81"} {
		r := wire.NewReader([]byte(raw))
		_ = ReadTagged(r, false)
		if !errors.Is(r.Err(), ErrInvalidTag) {
			t.Fatal("畸形字符串未拒绝")
		}
	}
}
