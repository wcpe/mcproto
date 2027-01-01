package data

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/schema"
)

// 全版本装载验证：每个内嵌 protocol.json 必须零报错装载。
// 这是「接入新版本=录数据」架构承诺的回归锚点。
func TestAllVersionsLoad(t *testing.T) {
	for _, proto := range Versions {
		data, err := Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Errorf("%d(%s) 数据文件缺失: %v", proto, GameVersion[proto], err)
			continue
		}
		reg, err := schema.LoadFile(data)
		if err != nil {
			t.Errorf("%d(%s) 装载失败: %v", proto, GameVersion[proto], err)
			continue
		}
		for _, state := range []string{"login", "play", "status"} {
			for _, dir := range []string{"toClient", "toServer"} {
				if len(reg.PacketIDs(state, dir)) == 0 {
					t.Errorf("%d 缺少 %s/%s 包表", proto, state, dir)
				}
			}
		}
		if len(reg.Names()) < 119 || proto >= 763 && len(reg.Names()) < 200 {
			t.Errorf("%d 类型数 %d 异常偏少", proto, len(reg.Names()))
		}
		t.Logf("%d(%s) 装载 %d 类型", proto, GameVersion[proto], len(reg.Names()))
	}
}

// 对照 minecraft-data 的 pc/1.14.1 原始数据，锚定 485 的基线并容忍 Git 换行转换。
func TestProtocol485Source(t *testing.T) {
	const digest = "df013d78291fd36bd0bb0fcdfc78669540ab2c444fc528ebe993472b79110065"
	for _, p := range []int32{480, 485} {
		raw, err := Protos.ReadFile(fmt.Sprintf("protos/%d.json", p))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))) != digest {
			t.Fatalf("协议 %d 不再匹配已核实的 1.14.1 数据", p)
		}
	}
}

func TestVersionRegistryComplete(t *testing.T) {
	if len(Versions) != 54 || len(PendingVersions) != 0 || len(MissingVersions) != 0 {
		t.Errorf("稳定协议 %d，待验收 %v，缺失 %v", len(Versions), PendingVersions, MissingVersions)
	}
	for i, v := range Versions {
		if i > 0 && Versions[i-1] >= v {
			t.Errorf("协议清单重复或乱序 %d", v)
		}
		if GameVersion[v] == "" {
			t.Errorf("协议号 %d 缺游戏版本映射", v)
		}
	}
}

func TestPendingVersionsLoad(t *testing.T) {
	for _, proto := range PendingVersions {
		raw, err := Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("pending 协议 %d 数据缺失: %v", proto, err)
		}
		if _, err := schema.LoadFile(raw); err != nil {
			t.Fatalf("pending 协议 %d schema 装载失败: %v", proto, err)
		}
	}
}

func TestManifestSchemaSourceMappings(t *testing.T) {
	for _, spec := range VersionManifest() {
		if spec.SchemaSourceProtocol == 0 {
			continue
		}
		if !IsImported(spec.SchemaSourceProtocol) {
			t.Fatalf("协议 %d 的 schema 来源 %d 未导入", spec.Protocol, spec.SchemaSourceProtocol)
		}
		if spec.SchemaSourceProtocol == spec.Protocol {
			t.Fatalf("协议 %d 不应把自身记录为 fallback schema 来源", spec.Protocol)
		}
	}
}
