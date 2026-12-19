// Package e2e 真机端到端测试：连真实服务端验证协议栈。
// 默认跳过——需要环境变量注入目标，任何机器可复测：
//
//	MCPROTO_E2E_ADDR=127.0.0.1:25565 MCPROTO_E2E_USERNAME=ProbeBot go test ./e2e/
//
// 服务器要求：离线模式（online-mode=false），1.20.1(763)。
package e2e

import (
	"os"
	"testing"
	"time"

	"github.com/wcpe/mcproto/session"
)

func target(t *testing.T) (string, string) {
	t.Helper()
	addr := os.Getenv("MCPROTO_E2E_ADDR")
	user := os.Getenv("MCPROTO_E2E_USERNAME")
	if addr == "" {
		t.Skip("未注入 MCPROTO_E2E_ADDR，跳过真机测试")
	}
	if user == "" {
		user = "ProtoProbe"
	}
	return addr, user
}

func TestRealServerLoginAndKeepalive(t *testing.T) {
	addr, user := target(t)
	c, err := session.Dial(addr, 5*time.Second, 64)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	defer c.Close()

	res, err := session.PerformHandshakeAndLogin(c, session.LoginRequest{
		ProtocolVersion: 763,
		Address:         "localhost",
		Port:            25565,
		Username:        user,
	})
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	t.Logf("登录成功: %s uuid=%x", res.Username, res.UUID[:4])

	// 在线保持验证：play 读循环 30 秒，统计 keepalive 应答与传送确认
	h := session.NewPlayHandler(c, session.IDs763())
	teleported := make(chan struct{}, 1)
	h.OnTeleport = func(x, y, z float64, id int32) {
		t.Logf("服务器传送: (%.1f, %.1f, %.1f) id=%d", x, y, z, id)
		select {
		case teleported <- struct{}{}:
		default:
		}
	}
	readErr := make(chan error, 1)
	go func() { readErr <- h.ReadLoop() }()

	// 在线 30 秒：服务器 keepalive 周期内连接不应断开
	timeout := time.After(30 * time.Second)
	select {
	case err := <-readErr:
		t.Fatalf("在线保持失败，读循环提前退出: %v", err)
	case <-timeout:
		t.Log("30 秒在线保持成功")
	}
	select {
	case <-teleported:
		t.Log("传送确认流程已验证")
	default:
		t.Log("警告：未收到传送包（取决于服务器行为，不判失败）")
	}
}
