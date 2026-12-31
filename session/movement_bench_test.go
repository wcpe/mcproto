package session

import (
	"strconv"
	"testing"
)

// 在同一协程中读空队列，隔离协议编码和入队开销，排除网络与写协程调度。
func BenchmarkMovementOutput(b *testing.B) {
	for _, protocol := range []int32{763, 767, 774} {
		reg := loadBenchReg(b, protocol)
		v := NewVersionedConn(&Conn{queue: make(chan writeItem, 2), done: make(chan struct{})}, reg, protocol)
		pose := PlayerPose{X: -13.25, Y: 70, Z: -27.25, Yaw: 172.5, Pitch: -25}
		b.Run(strconv.Itoa(int(protocol)), func(b *testing.B) {
			b.Run("move", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if err := v.SendMovement(pose, true, true, true, false); err != nil {
						b.Fatal(err)
					}
					<-v.queue
				}
			})
			b.Run("confirm", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if err := v.ConfirmPosition(300, pose); err != nil {
						b.Fatal(err)
					}
					for len(v.queue) > 0 {
						<-v.queue
					}
				}
			})
		})
	}
}
