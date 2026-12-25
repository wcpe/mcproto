package testkit

import (
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"
)

// 固定线上包号，不通过被测客户端的 schema 反向构造期望值。
func TestMockServerConfigurationHandshake(t *testing.T) {
	for _, tc := range []struct {
		protocol int32
		finish   byte
		payload  byte
	}{
		{764, 2, 1}, {765, 2, 1}, {766, 3, 2}, {767, 3, 2}, {774, 3, 2},
	} {
		t.Run(fmt.Sprint(tc.protocol), func(t *testing.T) {
			server, client := net.Pipe()
			defer server.Close()
			defer client.Close()
			_ = client.SetDeadline(time.Now().Add(3 * time.Second))
			var observed [][]byte
			mock := &MockServer{OnConfigurationFrame: func(_ net.Conn, frame []byte) {
				observed = append(observed, frame)
			}}
			done := make(chan bool, 1)
			go func() { done <- mock.traverseConfiguration(server, tc.protocol) }()
			writeFrame(client, []byte{3}) // 登录确认，不是配置确认。
			finish, err := readFrame(client)
			if err != nil || !bytes.Equal(finish, []byte{tc.finish}) {
				t.Fatalf("配置完成包错误: %x, %v", finish, err)
			}
			payload := append([]byte{tc.payload, 18}, "minecraft:register"...)
			payload = append(payload, "test:sync\x00"...)
			writeFrame(client, payload)
			writeFrame(client, finish)
			select {
			case ok := <-done:
				if !ok || len(observed) != 2 || !bytes.Equal(observed[0], payload) || !bytes.Equal(observed[1], finish) {
					t.Fatalf("登录确认误入配置阶段或漏读注册包: %x", observed)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("等待配置确认超时")
			}
		})
	}
}

func TestMockServerRejectsMissingLoginAcknowledgement(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	done := make(chan bool, 1)
	go func() { done <- (&MockServer{}).traverseConfiguration(server, 767) }()
	writeFrame(client, []byte{0, 1})
	select {
	case ok := <-done:
		if ok {
			t.Fatal("缺少登录确认仍进入 play")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未拒绝错序包")
	}
}
