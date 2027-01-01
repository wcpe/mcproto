package session

import (
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

func TestJoinPoseBaseline(t *testing.T) {
	for _, protocol := range []int32{777, 778, 779} {
		t.Run(fmt.Sprint(protocol), func(t *testing.T) {
			v, peer := compatibilityPair(t, protocol)
			enterTestPhase(t, v.Conn, peer.nc, protocol, true)
			join := initialWorldPacket(protocol)
			position := byte(0x4a)
			if protocol == 777 {
				position = 0x49
			}
			pose := PlayerPose{X: 0.5, Y: -58, Z: 6.5, Yaw: 45, Pitch: -10}
			correct := func(id byte) {
				raw := append(appendPose([]byte{position, id}, pose, true), 0, 0, 0, 0)
				if _, handled, err := v.HandleFrame(raw); err != nil || !handled {
					t.Fatalf("处理位置失败 %v", err)
				}
			}
			for i := byte(1); i <= 3; i++ {
				// 第二轮强制压缩两帧，第三轮在启用压缩的连接上走小包路径。
				threshold := []int{-1, 1, 256}[i-1]
				v.SetCompression(threshold)
				peer.SetCompression(threshold)
				if _, _, err := v.HandleFrame(join); err != nil || v.PendingWorldChange() != WorldChangeLogin {
					t.Fatalf("未识别进入世界 %v", err)
				}
				if i > 1 {
					v.OnCorrection = func(c PositionCorrection) error {
						if i == 3 && v.PendingWorldChange() == WorldChangeLogin {
							if err := v.SendMovement(PlayerPose{}, false, false, false, false); err != nil {
								return err
							}
						}
						return v.ConfirmPosition(c.ID, c.PlayerPose)
					}
				}
				if _, _, err := v.HandleFrame([]byte{position, 1}); err == nil {
					t.Fatal("接受了不完整的校正")
				}
				correct(i)
				correct(i + 10)
				// 首次确认之前恰好一个不含坐标和视角的状态包。后续普通校正只确认一次。
				expectFrames(t, peer, []byte{0x21, 0}, appendPose([]byte{0, i}, pose, false), appendPose([]byte{0, i + 10}, pose, false))
			}
		})
	}
}

func initialWorldPacket(protocol int32) []byte {
	// 原版 26.3 与 26.4 的进入世界包。26.4 起去掉种子与调试位，前一游戏模式改用可空编号。
	join := []byte{0x33, 0, 0, 0, 9, 0, 1}
	if protocol == 777 {
		join[0] = 0x32
	}
	join = append(join, "\x13minecraft:overworld"...)
	join = append(join, 5, 3, 3, 0, 1, 0, 0)
	join = append(join, "\x13minecraft:overworld"...)
	if protocol == 777 {
		join = append(join, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 0, 1, 0, 0, 63)
	} else {
		join = append(join, 0, 0, 1, 0, 0, 63)
	}
	join = append(join, 0, 0)

	return join
}

func TestJoinPoseQueueRetry(t *testing.T) {
	reg, err := version.NewRegistry().Load(779)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	writing := make(chan int, 16)
	v := NewVersionedConn(NewConn(movementBarrier{a, writing}, 2), reg, 779)
	t.Cleanup(func() { b.Close(); v.Close() })
	peer := newPayloadPeer(t, b)
	enterTestPhase(t, v.Conn, b, 779, true)
	for len(writing) > 0 {
		<-writing
	}
	if _, _, err := v.HandleFrame(initialWorldPacket(779)); err != nil {
		t.Fatal(err)
	}
	if err := v.KeepAlive(1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writing:
	case <-time.After(3 * time.Second):
		t.Fatal("保活帧未进入阻塞写")
	}
	for _, id := range []int64{2, 3} {
		if err := v.KeepAlive(id); err != nil {
			t.Fatal(err)
		}
	}
	pose := PlayerPose{Y: -58}
	packet := append(appendPose([]byte{0x4a, 1}, pose, true), 0, 0, 0, 0)
	if _, _, err := v.HandleFrame(packet); !errors.Is(err, ErrQueueFull) || v.PendingWorldChange() != WorldChangeLogin {
		t.Fatalf("满队列不得消费进入世界信号 %v", err)
	}
	peer.expect([]byte{0x1c, 0, 0, 0, 0, 0, 0, 0, 1})
	select {
	case <-writing:
	case <-time.After(3 * time.Second):
		t.Fatal("第二个保活帧未出队")
	}
	if _, _, err := v.HandleFrame(packet); err != nil || v.PendingWorldChange() != WorldChangeNone {
		t.Fatalf("重试失败 %v", err)
	}
	peer.expect([]byte{0x1c, 0, 0, 0, 0, 0, 0, 0, 2})
	peer.expect([]byte{0x1c, 0, 0, 0, 0, 0, 0, 0, 3})
	peer.expect([]byte{0x21, 0})
	peer.expect(appendPose([]byte{0, 1}, pose, false))
}
