package main

import (
	"strings"
	"testing"

	"github.com/wcpe/mcproto/version"
)

// TestDiffPacketsFacts 差分事实断言：763→774 已知漂移锚点。
func TestDiffPacketsFacts(t *testing.T) {
	reg := version.NewRegistry()
	rFrom, err := reg.Load(763)
	if err != nil {
		t.Fatalf("装载 763 失败: %v", err)
	}
	rTo, err := reg.Load(774)
	if err != nil {
		t.Fatalf("装载 774 失败: %v", err)
	}
	diff := diffPackets(rFrom, rTo, "play", "toServer")
	joined := strings.Join(diff, "\n")
	// 锚点事实：steer_vehicle 消失（被 player_input 替代）
	if !strings.Contains(joined, "removed:steer_vehicle") {
		t.Errorf("缺 steer_vehicle 移除差异: %s", joined)
	}
	if !strings.Contains(joined, "added:player_input") {
		t.Errorf("缺 player_input 新增差异")
	}
	// 同版本自比应为零差异
	self := diffPackets(rFrom, rFrom, "play", "toServer")
	if len(self) != 0 {
		t.Errorf("自比应零差异: %v", self)
	}
}
