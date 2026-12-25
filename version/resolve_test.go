package version

import (
	"github.com/wcpe/mcproto/data"
	"strconv"
	"testing"
)

func TestResolveExactVersions(t *testing.T) {
	for protocol, name := range data.GameVersion {
		for _, v := range []string{name, strconv.Itoa(int(protocol))} {
			if got, ok := Resolve(v); !ok || got != protocol {
				t.Errorf("%s 映射为 %d", v, got)
			}
		}
	}
	for v, want := range map[string]int32{
		"1.20": 763, "1.20.1": 763, "1.20.2": 764, "1.20.3": 765, "1.20.5": 766,
		"1.21": 767, "1.21.1": 767, "1.21.2": 768, "1.21.3": 768,
		"1.21.7": 772, "1.21.9": 773, "1.21.11": 774,
		"": 0, "1.22": 0, "775": 0, "4294968059": 0,
	} {
		if p, ok := Resolve(v); ok != (want != 0) || p != want {
			t.Errorf("%q=%d,%v", v, p, ok)
		}
	}
}
