package version

import (
	"slices"
	"testing"

	"github.com/wcpe/mcproto/data"
)

func TestLookupReleaseBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int32
		java int
	}{
		{"1.7.3", 4, 8}, {"754", 754, 8}, {"1.17", 755, 16}, {"1.18.1", 757, 17},
		{"1.20.4", 765, 17}, {"1.20.5", 766, 21}, {"1.21.11", 774, 21}, {"26.1.2", 775, 25}, {"779", 779, 25},
	} {
		got, ok := LookupRelease(tc.name)
		if !ok || got.Protocol != tc.id || got.JavaMajor != tc.java || got.Status != data.VersionStable {
			t.Fatalf("版本 %s 对照错误 %+v", tc.name, got)
		}
		caps, ok := Describe(tc.id)
		if !ok || caps.GameVersion != got.GameVersion || caps.ServerJavaMajor != got.JavaMajor || !slices.Equal(caps.GameAliases, got.Aliases) {
			t.Fatalf("协议 %d 能力与来源不符", tc.id)
		}
	}
	if _, ok := LookupRelease("46"); ok {
		t.Fatal("错误接受协议空洞")
	}
	a, _ := LookupRelease("1.7.2")
	a.Aliases[0] = "other"
	c, _ := Describe(4)
	c.GameAliases[0] = "other"
	b, _ := LookupRelease("1.7.2")
	if !slices.Contains(b.Aliases, "1.7.3") || slices.Contains(b.Aliases, "other") {
		t.Fatal("外部修改污染版本别名")
	}
}
