package data

import "testing"

// TestPlayerTypeIDKnownVersions 全 12 版本玩家实体 id 齐备且为正值
func TestPlayerTypeIDKnownVersions(t *testing.T) {
	for proto := int32(763); proto <= 774; proto++ {
		if PlayerTypeID(proto) <= 0 {
			t.Errorf("协议 %d 玩家类型 id 缺失: %d", proto, PlayerTypeID(proto))
		}
	}
	if PlayerTypeID(999) != -1 {
		t.Error("未知版本应返回 -1")
	}
}
