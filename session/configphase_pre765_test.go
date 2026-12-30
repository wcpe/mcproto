package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

// TestConfigurationSkippedPre764 764 前版本无 configuration 阶段：
// TraverseConfiguration 必须零操作直通（1.20.1 及以前登录后直进 play——
// 版本本身特性非缺陷，回归锁定防误加"兼容逻辑"反而卡死老版本登录）。
// 注意 764（1.20.2）即引入 configuration 阶段，不得纳入直通范围。
func TestConfigurationSkippedPre764(t *testing.T) {
	for _, proto := range []int32{763} {
		// nil conn 调用——若未短路必然 panic/错误，
		// 零操作语义下根本不触碰连接即返回
		if err := TraverseConfiguration(nil, nil, proto, nil); err != nil {
			t.Errorf("协议 %d 应直通跳过，实得错误: %v", proto, err)
		}
	}
}

// TestConfigurationEngagesAt764 764 起必须进入穿越循环——服务端注入
// finish_configuration 后客户端应答确认且函数返回，证明未被误直通。
// 1.20.2 真机死等事故回归锁定（门控曾错写 765 致 764 登录死锁）。
func TestConfigurationEngagesAt764(t *testing.T) {
	for _, proto := range []int32{764, 765} {
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatalf("装载 %d 失败: %v", proto, err)
		}
		server, client := net.Pipe()
		c := NewConn(client, 16)
		t.Cleanup(func() { c.Close() })
		enterTestPhase(t, c, server, proto, false)
		finishID, ok := reg.PacketID("configuration", "toClient", "finish_configuration")
		if !ok {
			t.Fatalf("协议 %d 无 configuration finish_configuration 包映射", proto)
		}
		// 服务端后台：短暂延迟后注入 finish_configuration，读线程吸收客户端回声
		go func() {
			buf := make([]byte, 1024)
			server.SetReadDeadline(time.Now().Add(2 * time.Second))
			go func() {
				for {
					if _, err := server.Read(buf); err != nil {
						return
					}
				}
			}()
			time.Sleep(50 * time.Millisecond)
			fw := wire.NewWriterCap(8)
			fw.VarInt(finishID)
			server.Write(frameBytes(fw.Bytes()))
		}()
		done := make(chan error, 1)
		go func() { done <- TraverseConfiguration(c, reg, proto, nil) }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("协议 %d 穿越应成功: %v", proto, err)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("协议 %d 穿越超时——被误直通或未应答 finish", proto)
		}
		server.Close()
	}
}
