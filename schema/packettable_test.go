package schema

import (
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
)

// 包 id 表提取验证：763 已知锚点逐字节对照（wiki.vg 事实源）
// + 全版本提取无残缺。
func TestPacketTableAnchor763(t *testing.T) {
	raw, _ := data.Protos.ReadFile("protos/763.json")
	reg, err := LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	// wiki.vg 1.20.1 锚点
	anchors := []struct {
		state, dir, name string
		id               int32
	}{
		{"play", "toClient", "keep_alive", 0x23},
		{"play", "toServer", "keep_alive", 0x12},
		{"login", "toClient", "disconnect", 0x00},
		{"login", "toClient", "success", 0x02},
		{"login", "toClient", "compress", 0x03},
	}
	for _, a := range anchors {
		got, ok := reg.PacketID(a.state, a.dir, a.name)
		if !ok {
			t.Errorf("%s.%s.%s 未找到", a.state, a.dir, a.name)
			continue
		}
		if got != a.id {
			t.Errorf("%s.%s.%s id %#x, 期望 %#x", a.state, a.dir, a.name, got, a.id)
		}
	}
	// 反查验证
	if n, ok := reg.PacketName("play", "toClient", 0x23); !ok || n != "keep_alive" {
		t.Errorf("反查 0x23 = %q", n)
	}
}

func TestPacketTableAllVersions(t *testing.T) {
	for _, proto := range data.Versions {
		raw, _ := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		reg, err := LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败", proto)
		}
		cb := reg.PacketIDs("play", "toClient")
		sb := reg.PacketIDs("play", "toServer")
		if len(cb) < 50 {
			t.Errorf("%d clientbound 包仅 %d 个", proto, len(cb))
		}
		if len(sb) < 20 {
			t.Errorf("%d serverbound 包仅 %d 个", proto, len(sb))
		}
		for _, state := range []string{"handshake", "status", "login", "configuration", "play"} {
			for _, dir := range []string{"toClient", "toServer"} {
				for id, name := range reg.PacketIDs(state, dir) {
					if back, ok := reg.PacketID(state, dir, name); !ok || back != id {
						t.Fatalf("%d %s/%s/%s 反查错误", proto, state, dir, name)
					}
					if ty, ok := reg.PacketType(state, dir, name); !ok || ty == Native("native") {
						t.Fatalf("%d %s/%s/%s 缺少包体", proto, state, dir, name)
					}
				}
			}
		}
		t.Logf("%d(%s) play cb=%d sb=%d", proto, data.GameVersion[proto], len(cb), len(sb))
	}
}

func BenchmarkPacketIndex(b *testing.B) {
	buf, err := data.Protos.ReadFile("protos/779.json")
	if err != nil {
		b.Fatal(err)
	}
	reg, err := LoadFile(buf)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := reg.PacketID("play", "toClient", "entity_metadata"); !ok {
			b.Fatal("编号丢失")
		}
		if _, ok := reg.PacketType("play", "toClient", "entity_metadata"); !ok {
			b.Fatal("类型丢失")
		}
	}
}
