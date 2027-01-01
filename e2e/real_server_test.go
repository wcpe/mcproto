// Package e2e 使用环境变量指定的原版离线服务端验证真实协议交互。
// 不提供 MCPROTO_E2E_ADDR 时不会发起连接。
package e2e

import (
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/version"
)

func TestRealServerLoginAndKeepalive(t *testing.T) {
	addr := os.Getenv("MCPROTO_E2E_ADDR")
	if addr == "" {
		t.Skip("未设置真服地址")
	}
	user := os.Getenv("MCPROTO_E2E_USERNAME")
	if user == "" {
		user = "ProtoProbe"
	}
	game := os.Getenv("MCPROTO_E2E_VERSION")
	if game == "" {
		game = "1.20.1"
	}
	p, ok := version.Resolve(game)
	if !ok {
		t.Fatal("未知正式版")
	}
	host, number, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal("地址格式错误")
	}
	port, err := strconv.ParseUint(number, 10, 16)
	if err != nil || port == 0 {
		t.Fatal("端口无效")
	}
	r, err := version.NewRegistry().Load(p)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := session.LoginIDsFromRegistry(r, p)
	if err != nil {
		t.Fatal(err)
	}
	c, err := session.Dial(addr, 5*time.Second, 64)
	if err != nil {
		t.Fatal("无法连接目标服务端")
	}
	defer c.Close()
	if err = c.SetReadDeadline(time.Now().Add(25 * time.Second)); err != nil {
		t.Fatal(err)
	}
	req := session.LoginRequest{ProtocolVersion: p, Address: host, Port: uint16(port), Username: user, PacketIDs: &ids}
	if _, err = session.PerformHandshakeAndLogin(c, req); err != nil {
		t.Fatalf("协议 %d 登录失败", p)
	}
	v := session.NewVersionedConn(c, r, p)
	caps, _ := version.Describe(p)
	if caps.Layout.Configuration {
		if err = v.SendClientInformation(3); err != nil {
			t.Fatal(err)
		}
		if err = session.TraverseConfiguration(c, r, p, nil); err != nil {
			t.Fatalf("协议 %d 配置失败", p)
		}
	}
	if err = c.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	var pose session.PlayerPose
	spawned := false
	v.OnCorrection = func(c session.PositionCorrection) error {
		pose = c.Resolve(pose, p)
		if err := v.ConfirmPosition(c.ID, pose); err != nil {
			return err
		}
		if !spawned {
			if _, ok := r.PacketID("play", "toServer", "player_loaded"); ok {
				if err := v.PlayerLoaded(); err != nil {
					return err
				}
			}
			spawned = true
		}
		return nil
	}
	// 保留计时窗口内到达的全部帧，包括登录与配置切换时回吐的首批 play 数据。
	deadline := time.Now().Add(30 * time.Second)
	if err = c.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65536)
	heartbeats := 0
	for time.Now().Before(deadline) {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() && !time.Now().Before(deadline) {
				break
			}
			t.Fatalf("协议 %d 读循环提前结束", p)
		}
		for _, frame := range frames {
			name, used, err := v.HandleFrame(frame)
			if err != nil {
				t.Fatalf("协议 %d 的 %s 分派失败", p, name)
			}
			if name == "login" && !caps.Layout.Configuration {
				if err = v.SendClientInformation(3); err != nil {
					t.Fatal(err)
				}
			}
			if name == "keep_alive" && used {
				heartbeats++
			}
		}
	}
	if !spawned || heartbeats == 0 || c.Closed() {
		t.Fatalf("协议 %d 未确认出生、保活或连接状态", p)
	}
	t.Logf("协议 %d 已确认出生，30 秒内应答 %d 次心跳", p, heartbeats)
}
