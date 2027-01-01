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

func TestSameTableDifferentRuleField(t *testing.T) {
	reg := version.NewRegistry()
	a, err := reg.Load(778)
	if err != nil {
		t.Fatal(err)
	}
	b, err := reg.Load(779)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffPackets(a, b, "play", "toServer")) != 0 {
		t.Fatal("26.4.1 不应更改上行包表")
	}
	diff := diffFields(a, b, "play", "toServer")
	if len(diff) != 1 || !strings.Contains(diff[0], "set_game_rule") || !strings.Contains(diff[0], "id=varint") {
		t.Fatalf("26.4.1 的规则编号变化未被单独识别 %v", diff)
	}
	if len(diffFields(a, a, "play", "toServer")) != 0 || len(diffTypes(b, b)) != 0 {
		t.Fatal("相同 schema 出现伪差异")
	}
}
