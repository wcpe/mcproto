package session

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

// 对端只用标准库与固定的包号、字段顺序，不经会话的 schema 和生成编解码器。
func (w worldWire) positionFrame(id uint32, flags uint32, raw PlayerPose) []byte {
	b := []byte{w.position}
	if w.protocol >= 768 {
		b = binary.AppendUvarint(b, uint64(id))
		return binary.BigEndian.AppendUint32(appendPose(b, raw, true), flags)
	}
	b = append(appendPose(b, raw, false), byte(flags))
	return binary.AppendUvarint(b, uint64(id))
}

// 用后续保活帧确定前面的出站队列已读完，同时排除多余的确认。
func (w worldWire) expectMovementEnd(t *testing.T, v *VersionedConn, peer *payloadPeer) {
	t.Helper()
	if _, _, err := v.HandleFrame([]byte{w.keepIn, 1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{w.keepOut, 1, 2, 3, 4, 5, 6, 7, 8})
}

func TestMovementPacketShapes(t *testing.T) {
	for _, w := range worldVersions {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			v, peer := payloadPair(t, w.protocol)
			pose := PlayerPose{X: -12.5, Y: 65.25, Z: -31.5, Yaw: 135, Pitch: -20}
			// 三个浮点坐标与两个视角的独立大端样本。四种包的包号在各版本中连续。
			const xyz = "\xc0\x29\x00\x00\x00\x00\x00\x00\x40\x50\x50\x00\x00\x00\x00\x00\xc0\x3f\x80\x00\x00\x00\x00\x00"
			const angles = "\x43\x07\x00\x00\xc1\xa0\x00\x00"
			for _, tc := range []struct {
				position, look bool
				id             byte
				body           string
			}{
				{true, false, w.movement - 1, xyz},
				{true, true, w.movement, xyz + angles},
				{false, true, w.movement + 1, angles},
				{false, false, w.movement + 2, ""},
			} {
				for flags := byte(0); flags < 4; flags++ {
					if err := v.SendMovement(pose, tc.position, tc.look, flags&1 != 0, flags&2 != 0); err != nil {
						t.Fatal(err)
					}
					want := flags
					if w.protocol < 768 {
						want &= 1
					}
					peer.expect(append(append([]byte{tc.id}, tc.body...), want))
				}
			}
			w.expectMovementEnd(t, v, peer)
		})
	}
}

func TestMovementFlagsAndInvalidCorrections(t *testing.T) {
	for _, w := range worldVersions {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			v, peer := payloadPair(t, w.protocol)
			var received []PositionCorrection
			v.OnCorrection = func(c PositionCorrection) error {
				received = append(received, c)
				return nil
			}
			// 旧版的 i8 必须保留原始八位，不能符号扩展。新版保留完整的三十二位。
			mask := uint32(0x81)
			if w.protocol >= 768 {
				mask = 0x80000001
			}
			f := w.positionFrame(1, mask, PlayerPose{X: -1})
			if _, _, err := v.HandleFrame(f); err != nil || len(received) != 1 || received[0].Flags != mask {
				t.Errorf("标志位期望 %#x，收到 %+v，错误 %v", mask, received, err)
			}
			invalid := [][]byte{
				f[:len(f)-1], append(f, 0),
				w.positionFrame(2, 0, PlayerPose{X: math.NaN()}),
				w.positionFrame(3, 0, PlayerPose{Pitch: float32(math.Inf(1))}),
			}
			if w.protocol >= 768 {
				invalid = append(invalid, w.positionFrame(4, 0, PlayerPose{DZ: math.Inf(-1)}))
			}
			for _, frame := range invalid {
				if _, _, err := v.HandleFrame(frame); err == nil || len(received) != 1 {
					t.Fatal("损坏的校正触发了回调或没有报错")
				}
			}
			v.OnCorrection = nil
			if _, _, err := v.HandleFrame(invalid[2]); err == nil {
				t.Fatal("自动确认路径接受了无效坐标")
			}
			if err := v.ConfirmPosition(2, PlayerPose{Z: math.Inf(-1)}); err == nil {
				t.Fatal("不应先行确认无法回报的位置")
			}
			if err := v.SendMovement(PlayerPose{Yaw: float32(math.NaN())}, false, true, false, false); err == nil {
				t.Fatal("上行视角无效")
			}
			// 不上报的分量不应阻止发送仅地面状态的帧。
			if err := v.SendMovement(PlayerPose{Y: math.NaN()}, false, false, true, false); err != nil {
				t.Fatal(err)
			}
			peer.expect([]byte{w.movement + 2, 1})
			w.expectMovementEnd(t, v, peer)
		})
	}
}

func TestMovementRejectsRegistryMismatch(t *testing.T) {
	v, peer := payloadPair(t, 767)
	other, err := version.NewRegistry().Load(763)
	if err != nil {
		t.Fatal(err)
	}
	mixed := NewVersionedConn(v.Conn, other, 767)
	for _, err := range []error{
		mixed.ConfirmPosition(9, PlayerPose{}),
		mixed.ConfirmTeleport(9),
		mixed.SendMovement(PlayerPose{}, true, false, true, false),
		mixed.SendPlay("flying", map[string]any{"onGround": true}),
	} {
		if !errors.Is(err, ErrPayloadProtocol) {
			t.Fatalf("错误版本的注册表仍可确认或发送移动包: %v", err)
		}
	}
	worldVersions[4].expectMovementEnd(t, v, peer)
}

func TestMovementLegacyCallback(t *testing.T) {
	w := worldVersions[0]
	v, peer := payloadPair(t, w.protocol)
	h := NewPlayHandler(v.Conn, IDs763())
	calls := 0
	h.OnTeleport = func(x, y, z float64, id int32) {
		calls++
		if x != -0.75 || y != 70 || z != 0 || id != 300 {
			t.Fatal("旧回调没有保留原始相对量或编号")
		}
	}
	if _, err := h.HandleFrame(w.positionFrame(7, 0, PlayerPose{Pitch: float32(math.NaN())})); err == nil {
		t.Fatal("旧接口接受了无效视角")
	}
	if _, err := h.HandleFrame(w.positionFrame(300, 1, PlayerPose{X: -0.75, Y: 70})); err != nil || calls != 1 {
		t.Fatalf("旧接口回调 %d 次: %v", calls, err)
	}
	peer.expect([]byte{0, 0xac, 2})
	w.expectMovementEnd(t, v, peer)
}

func TestMovementSeparateCompressionFrames(t *testing.T) {
	v, peer := payloadPair(t, 767)
	v.SetCompression(8)
	pose := PlayerPose{X: -2, Y: 69, Z: -1, Yaw: -45, Pitch: 5}
	if err := v.ConfirmPosition(300, pose); err != nil {
		t.Fatal(err)
	}
	// 确认帧只有三字节，无压缩。姿态帧单独携带解压后的长度与 zlib 流。
	peer.expect([]byte{0, 0, 0xac, 2})
	compressed := peer.read()
	if compressed[0] != 34 {
		t.Fatalf("姿态帧原始长度 %d", compressed[0])
	}
	r, err := zlib.NewReader(bytes.NewReader(compressed[1:]))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	frame, err := io.ReadAll(io.LimitReader(r, 35))
	if err != nil || !bytes.Equal(frame, append(appendPose([]byte{0x1b}, pose, false), 0)) {
		t.Fatalf("压缩后姿态回报错误: %v", err)
	}
}

// 让首个保活包阻塞在管道上，稳定地为下一次校正只留下一个排队位置。
type movementBarrier struct {
	net.Conn
	writing chan int
}

func (b movementBarrier) Write(buf []byte) (int, error) {
	select {
	case b.writing <- len(buf):
	default:
	}
	return b.Conn.Write(buf)
}

func blockedMovementWriter(t *testing.T, depth int) (*VersionedConn, *payloadPeer, <-chan int) {
	t.Helper()
	reg, err := version.NewRegistry().Load(767)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	writing := make(chan int, 4)
	v := NewVersionedConn(NewConn(movementBarrier{a, writing}, depth), reg, 767)
	t.Cleanup(func() { _ = b.Close(); _ = v.Close() })
	peer := newPayloadPeer(t, b)
	if err := v.KeepAlive(1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writing:
	case <-time.After(3 * time.Second):
		t.Fatal("未开始写出保活帧")
	}
	return v, peer, writing
}

func TestMovementConfirmationQueueBoundary(t *testing.T) {
	v, peer, _ := blockedMovementWriter(t, 1)
	pose := PlayerPose{X: -2, Y: 70, Z: -4, Yaw: 37, Pitch: -10}
	if err := v.ConfirmPosition(300, pose); err != nil {
		t.Fatalf("只剩一个队列位置时仍需成对入队: %v", err)
	}
	if err := v.ConfirmPosition(7, pose); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("满队列应拒绝整次校正: %v", err)
	}
	peer.expect([]byte{0x18, 0, 0, 0, 0, 0, 0, 0, 1})
	peer.expect([]byte{0, 0xac, 2})
	peer.expect(append(appendPose([]byte{0x1b}, pose, false), 0))
	worldVersions[4].expectMovementEnd(t, v, peer)
}

func TestMovementConfirmationBatchBoundary(t *testing.T) {
	v, peer, writing := blockedMovementWriter(t, 256)
	for i := 0; i < 255; i++ {
		if err := v.SendMovement(PlayerPose{}, false, false, true, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.ConfirmPosition(0, PlayerPose{Y: 64}); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x18, 0, 0, 0, 0, 0, 0, 0, 1})
	for i := 0; i < 255; i++ {
		peer.expect([]byte{0x1d, 1})
	}
	peer.expect([]byte{0, 0})
	peer.expect(append(appendPose([]byte{0x1b}, PlayerPose{Y: 64}, false), 0))
	// 每个地面包连长度共三字节。上限为 256 帧的批次不能拆开后一对。
	for _, want := range []int{255 * 3, 3 + 35} {
		select {
		case n := <-writing:
			if n != want {
				t.Fatalf("写批次长度 %d，期望 %d", n, want)
			}
		default:
			t.Fatal("缺少写批次")
		}
	}
}

func TestMovementConsecutiveCorrections(t *testing.T) {
	for _, w := range worldVersions {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			v, peer := w.enter(t)
			first, err := v.ReadPayload(make([]byte, 1024))
			if err != nil || len(first) != 2 {
				t.Fatalf("未取得首批游戏帧: %v", err)
			}
			for _, frame := range first {
				if _, _, err := v.HandleFrame(frame); err != nil {
					t.Fatal(err)
				}
			}
			peer.expect([]byte{0, 0xac, 2})

			// 负坐标起步，第二包替换高度，其余分量相对。第三包仅高度和俯仰相对。
			// 编号由对端指定，依次跨三字节、单字节和双字节，不能靠本地自增。
			a := PlayerPose{X: -12.5, Y: 65.25, Z: -31.5, Yaw: 135, Pitch: -20}
			b := PlayerPose{X: -0.75, Y: 70, Z: 4.25, Yaw: 37.5, Pitch: -5}
			c := PlayerPose{X: 2, Y: -1.25, Z: -6, Yaw: -45, Pitch: 30}
			want := []PlayerPose{
				a,
				{X: -13.25, Y: 70, Z: -27.25, Yaw: 172.5, Pitch: -25},
				{X: 2, Y: 68.75, Z: -6, Yaw: -45, Pitch: 5},
			}
			var stream []byte
			for _, f := range [][]byte{
				w.positionFrame(16384, 0, a),
				w.positionFrame(7, 0x1d, b),
				w.positionFrame(300, 0x12, c),
			} {
				stream = binary.AppendUvarint(stream, uint64(len(f)))
				stream = append(stream, f...)
			}
			sent := make(chan error, 1)
			go func() { _, err := peer.Write(stream); sent <- err }()
			frames, err := v.ReadPayload(make([]byte, 1024))
			if err != nil || len(frames) != 3 {
				t.Fatalf("同批校正收到 %d 帧: %v", len(frames), err)
			}
			if err := <-sent; err != nil {
				t.Fatal(err)
			}
			var pose PlayerPose
			calls := 0
			v.OnCorrection = func(c PositionCorrection) error {
				if signal := v.PendingWorldChange(); signal != WorldChangeNone {
					t.Fatalf("普通校正产生世界切换信号 %v", signal)
				}
				calls++
				pose = c.Resolve(pose, w.protocol)
				return v.ConfirmPosition(c.ID, pose)
			}
			for i, frame := range frames {
				if name, used, err := v.HandleFrame(frame); err != nil || name != "position" || !used {
					t.Fatalf("第 %d 帧 %s 消费异常: %v", i, name, err)
				}
				if calls != i+1 || pose != want[i] {
					t.Fatalf("第 %d 帧校正后 %+v，期望 %+v", i, pose, want[i])
				}
			}
			for i, ack := range [][]byte{{0, 0x80, 0x80, 1}, {0, 7}, {0, 0xac, 2}} {
				peer.expect(ack)
				peer.expect(append(appendPose([]byte{w.movement}, want[i], false), 0))
			}
			w.expectMovementEnd(t, v, peer)
		})
	}
}

func TestMovementReconnect(t *testing.T) {
	for _, w := range []worldWire{worldVersions[0], worldVersions[4], worldVersions[11]} {
		t.Run(strconv.Itoa(int(w.protocol)), func(t *testing.T) {
			old, peer := payloadPair(t, w.protocol)
			enterTestPhase(t, old.Conn, peer.Conn, w.protocol, true)
			if _, _, err := old.HandleFrame(w.correction(7)); err != nil {
				t.Fatal(err)
			}
			peer.expect([]byte{0, 7})
			if _, _, err := old.HandleFrame(w.worldPacket(false)); err != nil || old.PendingWorldChange() != WorldChangeRespawn {
				t.Fatalf("未记录断线前的重生信号: %v", err)
			}
			if err := peer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := old.ReadPayload(make([]byte, 64)); err == nil || old.PendingWorldChange() != WorldChangeNone {
				t.Fatal("断线未清除待配对的重生信号")
			}
			raw := PlayerPose{X: -3, Y: 70, Z: -4, Yaw: 5, Pitch: 7}
			frame := w.positionFrame(7, 0x1f, raw)
			old.OnCorrection = func(PositionCorrection) error {
				t.Fatal("断线后仍触发校正")
				return nil
			}
			if _, _, err := old.HandleFrame(frame); !errors.Is(err, ErrConnClosed) {
				t.Fatalf("旧连接仍可接收校正: %v", err)
			}
			if err := old.ConfirmPosition(7, raw); !errors.Is(err, ErrConnClosed) {
				t.Fatalf("旧连接仍可确认: %v", err)
			}
			fresh, next := payloadPair(t, w.protocol)
			enterTestPhase(t, fresh.Conn, next.Conn, w.protocol, true)
			fresh.OnCorrection = func(c PositionCorrection) error {
				if fresh.PendingWorldChange() != WorldChangeNone {
					t.Fatal("新连接继承了旧连接的世界信号")
				}
				return fresh.ConfirmPosition(c.ID, c.Resolve(PlayerPose{}, w.protocol))
			}
			if _, _, err := fresh.HandleFrame(frame); err != nil {
				t.Fatal(err)
			}
			next.expect([]byte{0, 7})
			next.expect(append(appendPose([]byte{w.movement}, raw, false), 0))
			w.expectMovementEnd(t, fresh, next)
		})
	}
}
