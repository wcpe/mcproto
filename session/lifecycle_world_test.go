package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"testing"
)

// 固定的客户端与服务端字节，不在运行时用待测注册表推导期望。763 和 767 对照
// 真实服务端，其余版本验证包号与相邻版本的布局分界，不代表真服兼容结论。
type worldWire struct {
	protocol                int32
	join, respawn, position byte
	clientCommand, movement byte
	start, ack, finish      byte
	keepIn, keepOut         byte
}

var worldVersions = []worldWire{
	{763, 0x28, 0x41, 0x3c, 0x07, 0x15, 0, 0, 0, 0x23, 0x12},
	{764, 0x29, 0x43, 0x3e, 0x08, 0x17, 0x65, 0x0b, 2, 0x24, 0x14},
	{765, 0x29, 0x45, 0x3e, 0x08, 0x18, 0x67, 0x0b, 2, 0x24, 0x15},
	{766, 0x2b, 0x47, 0x40, 0x09, 0x1b, 0x69, 0x0c, 3, 0x26, 0x18},
	{767, 0x2b, 0x47, 0x40, 0x09, 0x1b, 0x69, 0x0c, 3, 0x26, 0x18},
	{768, 0x2c, 0x4c, 0x42, 0x0a, 0x1d, 0x70, 0x0e, 3, 0x27, 0x1a},
	{769, 0x2c, 0x4c, 0x42, 0x0a, 0x1d, 0x70, 0x0e, 3, 0x27, 0x1a},
	{770, 0x2b, 0x4b, 0x41, 0x0a, 0x1d, 0x6f, 0x0e, 3, 0x26, 0x1a},
	{771, 0x2b, 0x4b, 0x41, 0x0b, 0x1e, 0x6f, 0x0f, 3, 0x26, 0x1b},
	{772, 0x2b, 0x4b, 0x41, 0x0b, 0x1e, 0x6f, 0x0f, 3, 0x26, 0x1b},
	{773, 0x30, 0x50, 0x46, 0x0b, 0x1e, 0x74, 0x0f, 3, 0x2b, 0x1b},
	{774, 0x30, 0x50, 0x46, 0x0b, 0x1e, 0x74, 0x0f, 3, 0x2b, 0x1b},
}

func (w worldWire) worldPacket(join bool) []byte {
	const world = "\x13minecraft:overworld"
	b := []byte{w.respawn}
	if join {
		b = []byte{w.join, 0, 0, 0, 17, 0}
		if w.protocol == 763 {
			b = append(b, 0, 0xff)
		}
		b = append(b, 1)
		b = append(b, world...)
		if w.protocol == 763 {
			b = append(b, 10, 0, 0, 0) // 空的具名 NBT 根
		} else {
			b = append(b, 20, 8, 6, 0, 1, 0)
		}
	}
	if w.protocol < 766 {
		b = append(b, world...)
	} else {
		b = append(b, 0)
	}
	b = append(b, world...)
	b = append(b, make([]byte, 8)...)
	if w.protocol == 763 && join {
		b = append(b, 20, 8, 6, 0, 1)
	} else {
		b = append(b, 0, 0xff)
	}
	b = append(b, 0, 0)
	if w.protocol == 763 && !join {
		b = append(b, 1)
	}
	b = append(b, 0, 0) // 无死亡地点，传送门冷却为零
	if w.protocol >= 768 {
		b = append(b, 63)
	}
	if !join && w.protocol >= 764 {
		b = append(b, 1)
	}
	if join && w.protocol >= 766 {
		b = append(b, 0)
	}
	return b
}

func (w worldWire) correction(id uint64) []byte {
	pose := PlayerPose{X: 3.5, Y: 73, Z: -4, Yaw: 18, Pitch: 7}
	if w.protocol >= 768 {
		b := binary.AppendUvarint([]byte{w.position}, id)
		return append(appendPose(b, pose, true), 0, 0, 0, 0)
	}
	b := append(appendPose([]byte{w.position}, pose, false), 0)
	return binary.AppendUvarint(b, id)
}

func (w worldWire) settings() []byte {
	id := byte(0)
	if w.protocol == 763 {
		id = 8
	}
	b := append([]byte{id}, "\x05en_us\x04\x00\x01\x7f\x01\x00\x01"...)
	if w.protocol >= 768 {
		b = append(b, 0)
	}
	return b
}

func (w worldWire) enter(t *testing.T) (*VersionedConn, *payloadPeer) {
	t.Helper()
	v, p := payloadPair(t, w.protocol)
	start := p.login(v.Conn, LoginRequest{ProtocolVersion: w.protocol})
	// 一次写入登录成功、配置结束（如有）和首批游戏包，读循环必须保留阶段边界。
	success := append([]byte{2}, make([]byte, 16)...)
	success = append(success, "\x05Probe\x00"...)
	if w.protocol == 766 || w.protocol == 767 {
		success = append(success, 0)
	}
	frames := [][]byte{success}
	if w.finish != 0 {
		frames = append(frames, []byte{w.finish})
	}
	frames = append(frames, w.worldPacket(true), w.correction(300))
	p.write(frames...)
	if err := <-start; err != nil {
		t.Fatal(err)
	}
	if v.PendingWorldChange() != WorldChangeNone {
		t.Fatal("登录成功被当作进入世界")
	}
	if w.finish != 0 {
		if v.State() != StateConfiguration {
			t.Fatal("未进入配置")
		}
		p.expect([]byte{3})
		if err := v.SendClientInformation(4); err != nil {
			t.Fatal(err)
		}
		p.expect(w.settings())
	}
	if err := TraverseConfiguration(v.Conn, v.Reg, w.protocol, nil); err != nil {
		t.Fatal(err)
	}
	if w.finish != 0 {
		p.expect([]byte{w.finish})
	}
	if v.State() != StatePlay || v.PendingWorldChange() != WorldChangeNone {
		t.Fatal("进入 play 时提前声明了世界切换")
	}
	return v, p
}

func TestLifecycleWorldSequence(t *testing.T) {
	for _, w := range worldVersions {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			v, p := w.enter(t)
			var signals []WorldChange
			v.OnCorrection = func(c PositionCorrection) error {
				signals = append(signals, v.PendingWorldChange())
				return v.ConfirmPosition(c.ID, c.Resolve(PlayerPose{}, w.protocol))
			}
			dispatch := func(raw []byte, name string, consumed bool) {
				t.Helper()
				if got, used, err := v.HandleFrame(raw); err != nil || got != name || used != consumed {
					t.Fatalf("分派 %s 得到 %s consumed=%v: %v", name, got, used, err)
				}
			}
			check := func(raw []byte, id uint64, change WorldChange) {
				t.Helper()
				if v.PendingWorldChange() != change {
					t.Fatalf("位置 %d 前世界信号不符", id)
				}
				dispatch(raw, "position", true)
				if len(signals) != 1 || signals[0] != change || v.PendingWorldChange() != WorldChangeNone {
					t.Fatal("校正未按序配对且只消费一次")
				}
				signals = nil
				p.expect(binary.AppendUvarint([]byte{0}, id))
				p.expect(append(appendPose([]byte{w.movement}, PlayerPose{X: 3.5, Y: 73, Z: -4, Yaw: 18, Pitch: 7}, false), 0))
			}
			first, err := v.ReadPayload(make([]byte, 2048))
			if err != nil || len(first) != 2 {
				t.Fatalf("登录同批后续游戏包数量 %d: %v", len(first), err)
			}
			dispatch(first[0], "login", false)
			if w.protocol == 763 {
				if err := v.SendClientInformation(4); err != nil {
					t.Fatal(err)
				}
				p.expect(w.settings())
			}
			check(first[1], 300, WorldChangeLogin)
			check(w.correction(301), 301, WorldChangeNone)
			if err := v.Respawn(); err != nil {
				t.Fatal(err)
			}
			p.expect([]byte{w.clientCommand, 0})
			if v.PendingWorldChange() != WorldChangeNone {
				t.Fatal("客户端请求不能替代服务端重生信号")
			}
			dispatch(w.worldPacket(false), "respawn", false)
			check(w.correction(1), 1, WorldChangeRespawn)
			check(w.correction(2), 2, WorldChangeNone)
			// 同一连接代理切换可能先进入过渡维度，连续两个重生包只对应一次位置同步。
			dispatch(w.worldPacket(false), "respawn", false)
			dispatch(w.worldPacket(false), "respawn", false)
			check(w.correction(3), 3, WorldChangeRespawn)
			if w.finish != 0 {
				dispatch(w.worldPacket(false), "respawn", false)
				stream := [][]byte{{w.start}, {w.finish}, w.worldPacket(true), w.correction(4)}
				sent := make(chan error, 1)
				go func() {
					var raw []byte
					for _, frame := range stream {
						raw = binary.AppendUvarint(raw, uint64(len(frame)))
						raw = append(raw, frame...)
					}
					_, err := p.Write(raw)
					sent <- err
				}()
				batch, err := v.ReadPayload(make([]byte, 2048))
				if err != nil || len(batch) != 4 {
					t.Fatalf("同批重新配置读取 %d 帧: %v", len(batch), err)
				}
				if err = <-sent; err != nil {
					t.Fatal(err)
				}
				dispatch(batch[0], "start_configuration", false)
				if v.State() != StateReconfiguring || v.PendingWorldChange() != WorldChangeNone {
					t.Fatal("上轮重生信号穿越重配置")
				}
				if err = v.SendPlay("configuration_acknowledged", nil); err != nil {
					t.Fatal(err)
				}
				p.expect([]byte{w.ack})
				if err = v.SendClientInformation(4); err != nil {
					t.Fatal(err)
				}
				p.expect(w.settings())
				v.PushbackFrames(batch[1:])
				if err = TraverseConfiguration(v.Conn, v.Reg, w.protocol, nil); err != nil {
					t.Fatal(err)
				}
				p.expect([]byte{w.finish})
				batch, err = v.ReadPayload(make([]byte, 2048))
				if err != nil || len(batch) != 2 || !bytes.Equal(batch[0], stream[2]) || !bytes.Equal(batch[1], stream[3]) {
					t.Fatal("重配置之后游戏帧丢失或乱序")
				}
				dispatch(batch[0], "login", false)
				check(batch[1], 4, WorldChangeLogin)
			}
			// 最后用不同的心跳帧封口，不把“短时间内没收到”当作没有多余确认。
			dispatch([]byte{w.keepIn, 0, 0, 0, 0, 0, 0, 1, 2}, "keep_alive", true)
			p.expect([]byte{w.keepOut, 0, 0, 0, 0, 0, 0, 1, 2})
		})
	}
}

func TestLifecycleWorldSignalOnFailure(t *testing.T) {
	for _, w := range []worldWire{worldVersions[0], worldVersions[4]} {
		v, p := w.enter(t)
		frames, err := v.ReadPayload(make([]byte, 1024))
		if err != nil || len(frames) != 2 {
			t.Fatal("未取得首个游戏批次")
		}
		for _, f := range [][]byte{frames[0][:1], frames[0][:len(frames[0])-1], append(bytes.Clone(frames[0]), 1), w.worldPacket(false)[:2]} {
			if _, _, err := v.HandleFrame(f); err == nil || v.PendingWorldChange() != WorldChangeNone {
				t.Fatal("坏包产生了世界切换")
			}
		}
		if _, _, err = v.HandleFrame(frames[0]); err != nil {
			t.Fatal(err)
		}
		if _, _, err = v.HandleFrame(frames[1][:len(frames[1])-1]); err == nil || v.PendingWorldChange() != WorldChangeLogin {
			t.Fatal("截断的校正消耗了信号")
		}
		rejected := errors.New("拒绝本次校正")
		v.OnCorrection = func(PositionCorrection) error { return rejected }
		if _, _, err = v.HandleFrame(frames[1]); !errors.Is(err, rejected) || v.PendingWorldChange() != WorldChangeLogin {
			t.Fatal("回调失败却清除了世界信号")
		}
		v.OnCorrection = nil
		var got WorldChange
		v.OnTeleport = func(x, y, z float64) { got = v.PendingWorldChange() }
		if _, _, err = v.HandleFrame(w.correction(201)); err != nil || got != WorldChangeLogin || v.PendingWorldChange() != WorldChangeNone {
			t.Fatal("旧传送回调没有看到正确的世界信号")
		}
		p.expect([]byte{0, 0xc9, 1})
		if _, _, err = v.HandleFrame(w.worldPacket(false)); err != nil {
			t.Fatal(err)
		}
		_ = v.Close()
		if v.PendingWorldChange() != WorldChangeNone {
			t.Fatal("关闭后未清除切换信号")
		}
	}
}

// 即使处理旧校正时已经进入下一轮，旧回调返回也不能擦掉同名的新信号。
func TestLifecycleLateCorrection(t *testing.T) {
	w := worldVersions[4]
	v, p := w.enter(t)
	first, err := v.ReadPayload(make([]byte, 1024))
	if err != nil || len(first) != 2 {
		t.Fatal("未获得首轮游戏包")
	}
	if _, _, err := v.HandleFrame(first[0]); err != nil {
		t.Fatal(err)
	}
	v.OnCorrection = func(c PositionCorrection) error {
		if err := v.ConfirmPosition(c.ID, c.PlayerPose); err != nil {
			return err
		}
		p.expect([]byte{0, 0xac, 2})
		p.expect(append(appendPose([]byte{0x1b}, PlayerPose{X: 3.5, Y: 73, Z: -4, Yaw: 18, Pitch: 7}, false), 0))
		if _, _, err := v.HandleFrame([]byte{0x69}); err != nil {
			return err
		}
		if err := v.SendPlay("configuration_acknowledged", nil); err != nil {
			return err
		}
		p.expect([]byte{0x0c})
		done := make(chan error, 1)
		go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
		p.write([]byte{3})
		p.expect([]byte{3})
		if err := <-done; err != nil {
			return err
		}
		_, _, err := v.HandleFrame(w.worldPacket(true))
		return err
	}
	if _, _, err := v.HandleFrame(first[1]); err != nil {
		t.Fatal(err)
	}
	if v.PendingWorldChange() != WorldChangeLogin {
		t.Fatal("旧校正回调清除了重配置后的新登录信号")
	}
}
