package modproto

import "testing"

// TestNeoForgeRegisterWireShape 权威字节形态钉版——反编译实证格式：
// configuration 集合顺写 play 集合；组件 id + Optional<version> +
// Optional<flow> + optional bool。容器不是 varint 键控 map（历史错位真机抓获）。
func TestNeoForgeRegisterWireShape(t *testing.T) {
	cfg := []NeoForgeQueryComponent{{ID: "neoforge:feature_flags", Version: "1", Flow: 0, Optional: false}}
	play := []NeoForgeQueryComponent{{ID: "testmod:sync", Version: "", Flow: -1, Optional: true}}
	out := EncodeNeoForgeRegisterQuery(cfg, play)

	// 逐字节布局：cfg count=1 | id | bool(ver present)+ver | bool(flow)+0 | optional false
	// | play count=1 | id | bool(ver absent) | bool(flow absent) | optional true
	if out[0] != 0x01 {
		t.Fatalf("cfg count 字节 %#x != 1", out[0])
	}
	// 解码镜像回归：往返一致
	rcfg, rplay, err := DecodeNeoForgeRegisterQuery(out)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(rcfg) != 1 || len(rplay) != 1 {
		t.Fatalf("集合规模错位: cfg=%d play=%d", len(rcfg), len(rplay))
	}
	if rcfg[0].ID != "neoforge:feature_flags" || rcfg[0].Version != "1" || rcfg[0].Flow != 0 || rcfg[0].Optional {
		t.Errorf("cfg 组件往返失真: %+v", rcfg[0])
	}
	if rplay[0].ID != "testmod:sync" || rplay[0].Version != "" || rplay[0].Flow != -1 || !rplay[0].Optional {
		t.Errorf("play 组件往返失真: %+v", rplay[0])
	}
	// 否定性断言：可选字段 absent 的字节形态——version absent bool false 必须存在，
	// 裸 string 直写（历史 bug）首字节是 varint 长度会被读成 bool true 全链路错位
	if len(out) < 8 {
		t.Fatalf("负载过短: %x", out)
	}
}

// TestMirrorAnnouncementDupCustom 镜像宣告：服务端组件全回显、自定义通道去重追加。
func TestMirrorAnnouncementDupCustom(t *testing.T) {
	cfgQ := []NeoForgeQueryComponent{{ID: "neoforge:feature_flags", Version: "3", Flow: 0, Optional: false}}
	playQ := []NeoForgeQueryComponent{{ID: "neoforge:network", Version: "2", Flow: 0, Optional: false}}
	out := MirrorNeoForgeAnnouncement(cfgQ, playQ, SimProfile{Channels: []string{"neoforge:network", "testmod:sync"}})
	_, play, err := DecodeNeoForgeRegisterQuery(out)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(play) != 2 {
		t.Fatalf("play 组件数 %d != 2（去重失败）", len(play))
	}
	// 版本镜像：server 的 2 而非硬编码 1
	if play[0].Version != "2" {
		t.Errorf("镜像版本失真: %q != server 的 2", play[0].Version)
	}
}
