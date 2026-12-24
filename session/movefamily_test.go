package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

// TestMovementFamilyRoundtrip763 移动全族包 763 字节级往返：
// 发出后从对端读回字节，逐包断言 id 正确、非空、编码无错。
func TestMovementFamilyRoundtrip763(t *testing.T) {
	reg, err := version.NewRegistry().Load(763)
	if err != nil {
		t.Fatalf("装载失败: %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	c := NewConn(client, 64)
	vc := NewVersionedConn(c, reg, 763)

	readDone := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 8192)
		server.SetReadDeadline(time.Now().Add(2 * time.Second))
		got := []byte{}
		for {
			n, err := server.Read(buf)
			if err != nil {
				break
			}
			got = append(got, buf[:n]...)
		}
		readDone <- got
	}()

	ops := []struct {
		name string
		fn   func() error
	}{
		{"vehicle_move", func() error { return vc.VehicleMove(1.5, 64.0, -2.5, 90.0, 0.0) }},
		{"steer_vehicle", func() error { return vc.SteerVehicle(0.5, 1.0, 1) }},
		{"steer_boat", func() error { return vc.SteerBoat(true, false) }},
		{"flying", func() error { return vc.SetFlying(true) }},
	}
	for _, op := range ops {
		if err := op.fn(); err != nil {
			t.Errorf("%s 发送失败: %v", op.name, err)
		}
	}
	// 等字节流出再关
	time.Sleep(200 * time.Millisecond)
	server.Close()
	got := <-readDone
	if len(got) < 10 {
		t.Fatalf("流出字节过少: %d", len(got))
	}
	// 四包 id 全部应出现在流中（763 均 < 0x40 单字节）
	for _, op := range ops {
		id, ok := reg.PacketID("play", "toServer", op.name)
		if !ok {
			t.Errorf("%s 在 763 包表缺失", op.name)
			continue
		}
		found := false
		for _, b := range got {
			if b == byte(id) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s (id=%d) 编码字节未出现在流中", op.name, id)
		}
	}
}

// TestMovementFamilyShapeXVer 跨版本形态探测：移动全族在 763/770/774 包表存在性。
func TestMovementFamilyShapeXVer(t *testing.T) {
	for _, proto := range []int32{763, 767, 768, 774} {
		reg, err := version.NewRegistry().Load(proto)
		if err != nil {
			t.Fatalf("装载 %d 失败: %v", proto, err)
		}
		// vehicle_move/steer_boat/flying 全版本恒在；
		// steer_vehicle 是旧形态（763-767），player_input 从 768 起引入——
		// 版本漂移事实本身被断言固定，防回归成「以为都有」。
		for _, name := range []string{"vehicle_move", "steer_boat", "flying"} {
			if _, ok := reg.PacketID("play", "toServer", name); !ok {
				t.Errorf("协议 %d 缺 %s", proto, name)
			}
		}
		_, hasSteer := reg.PacketID("play", "toServer", "steer_vehicle")
		_, hasInput := reg.PacketID("play", "toServer", "player_input")
		if proto < 768 && !hasSteer {
			t.Errorf("%d 应有 steer_vehicle", proto)
		}
		if proto >= 768 && hasSteer {
			t.Errorf("%d 不应再有 steer_vehicle", proto)
		}
		if proto >= 768 && !hasInput {
			t.Errorf("%d 应有 player_input", proto)
		}
		if proto < 768 && hasInput {
			t.Errorf("%d 不应提前出现 player_input", proto)
		}
	}
}
