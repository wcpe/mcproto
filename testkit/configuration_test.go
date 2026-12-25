package testkit

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

func TestMockServerConfigurationHandshake(t *testing.T) {
	server, client := netPipe(t)
	defer server.Close()
	defer client.Close()

	serverDone := make(chan bool, 1)
	mock := &MockServer{}
	go func() { serverDone <- mock.traverseConfiguration(server, 764) }()

	finishFrame, err := readFrame(client)
	if err != nil {
		t.Fatalf("读取 finish_configuration 失败: %v", err)
	}
	reg, err := version.NewRegistry().Load(764)
	if err != nil {
		t.Fatalf("装载协议失败: %v", err)
	}
	finishID, ok := reg.PacketID("configuration", "toClient", "finish_configuration")
	if !ok {
		t.Fatal("缺少 finish_configuration clientbound 包")
	}
	got, n := consumeVarint(finishFrame)
	if n <= 0 || int32(got) != finishID {
		t.Fatalf("finish 包 id=%d，期望 %d", got, finishID)
	}

	ackID, ok := reg.PacketID("configuration", "toServer", "finish_configuration")
	if !ok {
		t.Fatal("缺少 finish_configuration serverbound 包")
	}
	writeFrame(client, appendVarint(nil, int(ackID)))

	select {
	case ok := <-serverDone:
		if !ok {
			t.Fatal("mock configuration 穿越失败")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("mock configuration 穿越超时")
	}
}

// netPipe 通过独立 helper 保持测试文件只依赖 testkit 自身的帧读写工具。
func netPipe(t *testing.T) (server, client net.Conn) {
	t.Helper()
	server, client = net.Pipe()
	return server, client
}
