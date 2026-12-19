package session

import (
	"testing"
)

// TestConfigurationSkippedPre765 765 前版本无 configuration 阶段：
// TraverseConfiguration 必须零操作直通（版本本身特性非缺陷——
// 回归锁定防误加"兼容逻辑"反而卡死老版本登录）。
func TestConfigurationSkippedPre765(t *testing.T) {
	for _, proto := range []int32{763, 764} {
		// nil conn 调用——若未短路必然 panic/错误，
		// 零操作语义下根本不触碰连接即返回
		if err := TraverseConfiguration(nil, nil, proto, nil); err != nil {
			t.Errorf("协议 %d 应直通跳过，实得错误: %v", proto, err)
		}
	}
}
