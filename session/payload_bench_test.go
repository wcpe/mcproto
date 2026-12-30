package session

import (
	"net"
	"testing"
)

// 使用同一登录入口建立状态，计时只覆盖常规业务帧分派和上行包号查找。
func BenchmarkPayload(b *testing.B) {
	reg := loadBenchReg(b, 763)
	client, server := net.Pipe()
	c := NewConn(client, 8)
	defer c.Close()
	defer server.Close()
	go writeLoginSuccess(server, 763, "Probe", [16]byte{})
	if _, err := PerformHandshakeAndLogin(c, LoginRequest{ProtocolVersion: 763, Username: "Probe", Address: "localhost"}); err != nil {
		b.Fatal(err)
	}
	v := NewVersionedConn(c, reg, 763)
	v.OnCustomPayload = func(ch string, data []byte) bool { return ch == "test:sync" && len(data) == 256 }
	frame := append([]byte("\x17\x09test:sync"), make([]byte, 256)...)
	b.Run("receive", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, used, err := v.HandleFrame(frame); !used || err != nil {
				b.Fatal("未派发业务消息")
			}
		}
	})
	b.Run("lookup", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if id, ok := reg.PacketID("play", "toServer", "custom_payload"); !ok || id != 0x0d {
				b.Fatal("上行包号错误")
			}
		}
	})
}
