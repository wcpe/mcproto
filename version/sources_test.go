package version

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
)

// 版本别名、运行时和摘要由独立来源锁定。Git 的 CRLF 转换不影响校验。
func TestReleaseSources(t *testing.T) {
	raw, err := os.ReadFile("../data/sources.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		License      string
		Repositories map[string]string
		Protocols    map[int32]struct {
			GameVersion, Source, Path, SHA256, UpstreamSHA256, Entities, EntitiesSHA256, PacketsSHA256, ServerSHA1 string
			AliasServerSHA1                                                                                        map[string]string
			Aliases                                                                                                []string
			Java                                                                                                   int
		}
	}
	if err = json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	if lock.License != "MIT" || len(lock.Protocols) != len(data.ImportedVersionManifest()) {
		t.Fatal("来源清单不完整")
	}
	check := func(p int32, s string, size int) {
		t.Helper()
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != size {
			t.Fatalf("%d 来源摘要长度不符", p)
		}
	}
	seen := make(map[string]int32)
	for _, spec := range data.ImportedVersionManifest() {
		p := spec.Protocol
		s := lock.Protocols[p]
		repo, commit, ok := strings.Cut(lock.Repositories[s.Source], "@")
		if !ok || !strings.HasSuffix(repo, "/minecraft-data") || !strings.HasPrefix(s.Path, "data/pc/") || s.GameVersion != spec.GameVersion || s.Entities == "" {
			t.Fatalf("%d 版本或来源不符", p)
		}
		check(p, commit, 20)
		check(p, s.EntitiesSHA256, 32)
		if s.UpstreamSHA256 != "" {
			check(p, s.UpstreamSHA256, 32)
		}
		if p >= 775 {
			check(p, s.PacketsSHA256, 32)
		}
		check(p, s.ServerSHA1, 20)
		for _, name := range s.Aliases {
			check(p, s.AliasServerSHA1[name], 20)
		}
		wantJava := 8
		switch {
		case p >= 775:
			wantJava = 25
		case p >= 766:
			wantJava = 21
		case p >= 757:
			wantJava = 17
		case p >= 755:
			wantJava = 16
		}
		if s.Java != wantJava {
			t.Errorf("%d Java %d，期望 %d", p, s.Java, wantJava)
		}
		proto, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", p))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(proto, []byte("\r\n"), []byte("\n")))) != s.SHA256 {
			t.Fatalf("%d 与来源锁定摘要不一致", p)
		}
		for _, version := range append(s.Aliases, s.GameVersion) {
			got, ok := Resolve(version)
			if seen[version] != 0 || !ok || got != p {
				t.Errorf("正式版 %s 重复或协议不符，得到 %d，期望 %d", version, got, p)
			}
			seen[version] = p
		}
	}
	if len(seen) != len(ImportedReleases()) {
		t.Error("存在未锁定的补丁版本")
	}
}
