package session

import (
	"errors"
	"strconv"
	"testing"
)

func TestRotationCorrection(t *testing.T) {
	for _, w := range worldVersions[5:] {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			v, peer := w.enter(t)
			first, err := v.ReadPayload(make([]byte, 1024))
			if err != nil || len(first) != 2 {
				t.Fatalf("未取得首批游戏帧: %v", err)
			}
			if _, _, err := v.HandleFrame(first[0]); err != nil {
				t.Fatal(err)
			}

			// 固定包号和浮点数 30、-15。773 起每个相对位紧随对应角度。
			id := byte(0x43)
			if w.protocol >= 770 {
				id = 0x42
			}
			absolute := []byte{id, 0x41, 0xf0, 0, 0, 0xc1, 0x70, 0, 0}
			if w.protocol >= 773 {
				absolute = []byte{0x47, 0x41, 0xf0, 0, 0, 0, 0xc1, 0x70, 0, 0, 0}
			}
			if name, used, err := v.HandleFrame(absolute); name != "player_rotation" || used || err != nil {
				t.Fatalf("未挂回调时应保留原始分派: %s %v %v", name, used, err)
			}
			before := PlayerPose{X: -4, Y: 64, Z: 8, Yaw: -45, Pitch: -80, DX: 1, DY: 2, DZ: 3}
			var received []RotationCorrection
			v.OnRotation = func(c RotationCorrection) error {
				received = append(received, c)
				return nil
			}
			for _, bad := range [][]byte{
				absolute[:len(absolute)-1], append(absolute, 0), append([]byte{absolute[0], 0x7f, 0x80}, absolute[3:]...),
			} {
				if _, _, err := v.HandleFrame(bad); err == nil || len(received) != 0 {
					t.Fatal("视角校正损坏时不得调用回调")
				}
			}
			check := func(frame []byte, yaw, pitch float32) {
				t.Helper()
				received = nil
				name, used, err := v.HandleFrame(frame)
				if err != nil || !used || name != "player_rotation" || len(received) != 1 {
					t.Fatalf("视角分派失败: %s %v %v", name, used, err)
				}
				want := before
				want.Yaw, want.Pitch = yaw, pitch
				if got := received[0].Resolve(before); got != want {
					t.Fatalf("校正视角后 %+v，期望 %+v", got, want)
				}
			}
			check(absolute, 30, -15)
			if w.protocol >= 773 {
				check([]byte{0x47, 0x41, 0xf0, 0, 0, 1, 0xc1, 0x70, 0, 0, 0}, -15, -15)
				check([]byte{0x47, 0x41, 0xf0, 0, 0, 0, 0xc1, 0x70, 0, 0, 1}, 30, -90)
				check([]byte{0x47, 0x41, 0xf0, 0, 0, 1, 0xc1, 0x70, 0, 0, 1}, -15, -90)
			}
			rejected := errors.New("拒绝校正视角")
			v.OnRotation = func(RotationCorrection) error { return rejected }
			if _, _, err := v.HandleFrame(absolute); !errors.Is(err, rejected) {
				t.Fatalf("未传递回调错误: %v", err)
			}

			// 只有接下来的位置包有编号，只有它可以消费登录信号和触发确认。
			if v.PendingWorldChange() != WorldChangeLogin {
				t.Fatal("视角校正提前消费了登录信号")
			}
			if _, _, err := v.HandleFrame(first[1]); err != nil || v.PendingWorldChange() != WorldChangeNone {
				t.Fatalf("位置校正没有消耗登录信号: %v", err)
			}
			peer.expect([]byte{0, 0xac, 2})
			w.expectMovementEnd(t, v, peer)
		})
	}
}
