package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

// TestPlayerInputEncode774 player_input 包（bitflags 负载）774 编码实测。
func TestPlayerInputEncode774(t *testing.T) {
	reg, err := version.NewRegistry().Load(774)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 64)
	vc := NewVersionedConn(c, reg, 774)

	done := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 4096)
		server.SetReadDeadline(time.Now().Add(time.Second))
		got := []byte{}
		for {
			n, err := server.Read(buf)
			if err != nil {
				break
			}
			got = append(got, buf[:n]...)
		}
		done <- got
	}()
	// forward+jump = bit0+bit4 = 0x11
	if err := vc.PlayerInput(0x11); err != nil {
		t.Fatalf("PlayerInput 编码失败: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	server.Close()
	got := <-done
	// 末字节应是掩码 0x11
	if len(got) == 0 || got[len(got)-1] != 0x11 {
		t.Errorf("bitflags 掩码编码错误: %x", got)
	}
}
