package data

import "testing"

// TestPlayerTypeIDKnownVersions 检查注册表与独立玩家生成包的边界
func TestPlayerTypeIDKnownVersions(t *testing.T) {
	for _, proto := range Versions {
		if proto < 393 {
			if PlayerTypeID(proto) != -1 {
				t.Errorf("%d 不应伪造玩家编号", proto)
			}
			continue
		}
		if PlayerTypeID(proto) <= 0 {
			t.Errorf("协议 %d 玩家类型 id 缺失: %d", proto, PlayerTypeID(proto))
		}
	}
	for p, want := range map[int32]int32{393: 92, 477: 100, 754: 106, 755: 111, 763: 122, 774: 155, 775: 155, 776: 156, 777: 159, 778: 161, 779: 161} {
		if got := PlayerTypeID(p); got != want {
			t.Errorf("%d 玩家编号为 %d，期望 %d", p, got, want)
		}
	}
	if PlayerTypeID(999) != -1 {
		t.Error("未知版本应返回 -1")
	}
}
