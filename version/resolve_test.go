package version

import (
	"strconv"
	"testing"

	"github.com/wcpe/mcproto/data"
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
		"": 0, "1.22": 0, "775": 775, "780": 0, "3": 0, "1.7.1": 0, "26.4.2": 0, "1.9.1-pre2": 0, "4294968059": 0,
	} {
		if p, ok := Resolve(v); ok != (want != 0) || p != want {
			t.Errorf("%q=%d,%v", v, p, ok)
		}
	}
}

func TestImportedReleasesSeparateFromStable(t *testing.T) {
	releases := ImportedReleases()
	stable := Releases()
	if len(stable) != 86 || len(releases) != len(stable) {
		t.Fatalf("普通入口只有 %d 个正式版本", len(stable))
	}
	for name, p := range releases {
		if stable[name] != p {
			t.Errorf("%s 未进入默认清单", name)
		}
	}
	want := map[string]int32{
		"1.7.2": 4, "1.7.3": 4, "1.7.5": 4, "1.7.6": 5, "1.8": 47, "1.8.8": 47,
		"1.9.3": 110, "1.10.1": 210, "1.11.1": 316, "1.14.2": 485, "1.16.4": 754,
		"1.18.1": 757, "1.19.1": 760, "1.20": 763, "1.21.11": 774, "26.1.2": 775, "26.4.1": 779,
	}
	for name, p := range want {
		if releases[name] != p {
			t.Errorf("%s 协议应为 %d", name, p)
		}
	}
	reg := NewRegistry()
	if len(releases) != 86 || len(data.ImportedVersionManifest()) != 54 || len(data.MissingVersions) != 0 {
		t.Fatalf("验收清单不完整：版本 %d，协议 %d，缺失 %v", len(releases), len(data.ImportedVersionManifest()), data.MissingVersions)
	}
	for _, s := range data.ImportedVersionManifest() {
		if releases[s.GameVersion] != s.Protocol {
			t.Errorf("缺少主版本 %s", s.GameVersion)
		}
		if _, err := reg.LoadImported(s.Protocol); err != nil {
			t.Fatal(err)
		}
		if _, err := reg.Load(s.Protocol); (err == nil) != (s.Status == data.VersionStable) {
			t.Fatalf("验收缓存改变协议 %d 的准入", s.Protocol)
		}
	}
	for name, p := range releases {
		if got, ok := Resolve(name); !ok || got != p || !Supported(p) {
			t.Fatalf("别名 %s 未通过稳定准入", name)
		}
	}
	delete(releases, "1.14.2")
	if ImportedReleases()["1.14.2"] != 485 {
		t.Fatal("调用方可改写验收清单")
	}
}
