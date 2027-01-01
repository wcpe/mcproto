package session

import (
	"bytes"
	"encoding/binary"
	"math"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/version"
)

// 包体用标准库按客户端字段顺序构造，避免把被测解释器当作参照系。
func appendPose(buf []byte, p PlayerPose, velocity bool) []byte {
	vals := [6]float64{p.X, p.Y, p.Z, p.DX, p.DY, p.DZ}
	n := 3
	if velocity {
		n = 6
	}
	for _, x := range vals[:n] {
		buf = binary.BigEndian.AppendUint64(buf, math.Float64bits(x))
	}
	for _, x := range []float32{p.Yaw, p.Pitch} {
		buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(x))
	}
	return buf
}

func wirePair(t *testing.T, protocol int32) (*VersionedConn, *Conn) {
	t.Helper()
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	_ = a.SetDeadline(time.Now().Add(4 * time.Second))
	_ = b.SetDeadline(time.Now().Add(4 * time.Second))
	v := NewVersionedConn(NewConn(a, 64), reg, protocol)
	s := NewConn(b, 64)
	t.Cleanup(func() { _ = v.Close(); _ = s.Close() })
	return v, s
}

func expectFrames(t *testing.T, server *Conn, expected ...[]byte) {
	t.Helper()
	buf := make([]byte, 1024)
	for len(expected) > 0 {
		frames, err := server.ReadPayload(buf)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			if len(expected) == 0 {
				t.Fatalf("额外帧 %x", f)
			}
			if !bytes.Equal(expected[0], f) {
				t.Fatalf("收到 %x，期望 %x", f, expected[0])
			}
			expected = expected[1:]
		}
	}
}

func TestCorrectionAndMovementAllVersions(t *testing.T) {
	for _, protocol := range data.Versions {
		t.Run(strconv.Itoa(int(protocol)), func(t *testing.T) {
			v, s := wirePair(t, protocol)
			raw := PlayerPose{X: 1, Y: 80, Z: -2, Yaw: 30, Pitch: 6}
			old := PlayerPose{X: 5, Y: 1, Z: 4, Yaw: 90, Pitch: 2, DX: 1, DY: 2, DZ: 3}
			expected := PlayerPose{X: 6, Y: 80, Z: 2, Yaw: 120, Pitch: 6, DX: 1, DZ: 3}
			flags := byte(1 | 4 | 8)
			pos, _ := v.Reg.PacketID("play", "toClient", "position")
			input := []byte{byte(pos)}
			id := int32(300)
			if protocol < 107 {
				id = 0
			}
			if protocol >= 768 {
				raw.DX, raw.DY, raw.DZ = 3, 8, 7
				expected.DX, expected.DY, expected.DZ = 3, 10, 7
				input = appendPose(append(input, 0xac, 2), raw, true)
				input = binary.BigEndian.AppendUint32(input, uint32(flags)|64)
			} else if protocol <= 5 {
				// 1.7 的末字节是落地标志，Y 是眼睛高度。
				expected = raw
				raw.Y += float64(float32(1.62))
				input = append(appendPose(input, raw, false), 1)
			} else {
				input = append(appendPose(input, raw, false), flags)
				if protocol >= 107 {
					input = append(input, 0xac, 2)
				}
				if protocol >= 755 && protocol <= 761 {
					input = append(input, 0)
				}
			}
			called := false
			v.OnCorrection = func(c PositionCorrection) error {
				called = true
				p := c.Resolve(old, protocol)
				if c.ID != id || p != expected {
					t.Fatalf("校正 %+v 结果 %+v", c, p)
				}
				return v.ConfirmPosition(c.ID, p)
			}
			if _, used, err := v.HandleFrame(input); err != nil || !used || !called {
				t.Fatalf("未校正 %v %v", used, err)
			}
			called = false
			if _, _, err := v.HandleFrame(input[:len(input)-1]); err == nil || called {
				t.Fatal("截断校正不应被确认")
			}
			if err := v.SendMovement(expected, true, true, true, true); err != nil {
				t.Fatal(err)
			}
			bits := byte(1)
			if protocol >= 768 {
				bits = 3
			}
			move, _ := v.Reg.PacketID("play", "toServer", "position_look")
			var frames [][]byte
			if protocol >= 107 {
				ack := []byte{0, 0xac, 2}
				if protocol >= 777 {
					ack = appendPose(ack, expected, false)
				}
				frames = append(frames, ack)
			}
			movement := appendPose([]byte{byte(move)}, expected, false)
			if protocol <= 5 {
				movement = append(binary.BigEndian.AppendUint64(movement[:17:17], math.Float64bits(raw.Y)), movement[17:]...)
			}
			n := len(movement)
			if protocol < 777 {
				frames = append(frames, append(movement[:n:n], 0))
			}
			frames = append(frames, append(movement[:n:n], bits))
			expectFrames(t, s, frames...)
		})
	}
}

func TestClientRepliesAndUseRotation(t *testing.T) {
	for _, tt := range []struct {
		protocol                  int32
		ping, pong, settings, use byte
	}{{763, 0x32, 0x20, 8, 0x32}, {767, 0x35, 0x27, 0, 0x39}, {768, 0x37, 0x29, 0, 0x3b}} {
		v, s := wirePair(t, tt.protocol)
		if err := v.SendClientInformation(6); err != nil {
			t.Fatal(err)
		}
		settings := []byte{tt.settings, 5, 'e', 'n', '_', 'u', 's', 6, 0, 1, 127, 1, 0, 1}
		if tt.protocol >= 768 {
			settings = append(settings, 0)
		}
		if _, _, err := v.HandleFrame([]byte{tt.ping, 1, 2, 3, 4}); err != nil {
			t.Fatal(err)
		}
		if err := v.UseItemFacing(1, 3, 1, -2); err != nil {
			t.Fatal(err)
		}
		use := []byte{tt.use, 1, 3}
		if tt.protocol >= 767 {
			use = append(use, 0x3f, 0x80, 0, 0, 0xc0, 0, 0, 0)
		}
		expectFrames(t, s, settings, []byte{tt.pong, 1, 2, 3, 4}, use)
		if tt.protocol >= 764 {
			if _, _, err := v.HandleFrame([]byte{0xc, 3}); err != nil {
				t.Fatal(err)
			}
			ack := byte(8)
			if tt.protocol >= 768 {
				ack = 9
			}
			expectFrames(t, s, []byte{ack, 0x40, 0xe0, 0, 0})
		}
	}
}

func TestCorrectionPitchClampAndRelativeDelta(t *testing.T) {
	// 768+ pitch 绝对/相对值统一夹取到 [-90,90]；旧协议保持原值。
	prev := PlayerPose{Pitch: 80}
	for _, tc := range []struct {
		protocol int32
		flags    uint32
		rawPitch float32
		want     float32
	}{
		{767, 0, 30, 30},
		{767, 16, 30, 110},
		{768, 0, 30, 30},
		{768, 16, 30, 90},
		{768, 16, -190, -90},
	} {
		c := PositionCorrection{Flags: tc.flags, PlayerPose: PlayerPose{Pitch: tc.rawPitch}}
		if got := c.Resolve(prev, tc.protocol).Pitch; got != tc.want {
			t.Errorf("%d flags=%d pitch=%v => %v，期望 %v", tc.protocol, tc.flags, tc.rawPitch, got, tc.want)
		}
	}

	base := PlayerPose{X: 10, Y: 20, Z: 30, Yaw: 5, Pitch: -5, DX: 10, DY: 20, DZ: 30}
	correction := PositionCorrection{
		Flags: 32 | 64 | 128,
		PlayerPose: PlayerPose{
			X: 1, Y: 2, Z: 3, Yaw: 5, Pitch: -5, DX: 1, DY: 2, DZ: 3,
		},
	}
	// 绝对坐标 + 仅 delta 相对（无 X/Y/Z 位）。
	got := correction.Resolve(base, 768)
	want := PlayerPose{X: 1, Y: 2, Z: 3, Yaw: 5, Pitch: -5, DX: 11, DY: 22, DZ: 33}
	if got != want {
		t.Errorf("delta 相对 = %+v，期望 %+v", got, want)
	}
	// 仅 X 相对。
	correction.Flags = 32
	got = correction.Resolve(base, 768)
	if got.X != 1 || got.DX != 11 || got.DY != 2 || got.DZ != 3 {
		t.Errorf("仅 DX 相对 = %+v", got)
	}
}

func TestCorrectionRotateDeltaMatchesVanilla(t *testing.T) {
	// Java 1.21.11: Vec3(1,2,3).xRot(toRadians(27.5)).yRot(toRadians(-41.25))
	// = (-0.39384152682629290, 3.1592304110527040, 1.9656473304249290)
	previous := PlayerPose{Yaw: 0, Pitch: 0, DX: 1, DY: 2, DZ: 3}
	c := PositionCorrection{
		Flags: 256 | 32 | 64 | 128,
		PlayerPose: PlayerPose{
			Yaw: 41.25, Pitch: -27.5,
			DX: 0.25, DY: -0.5, DZ: 0.75,
		},
	}
	got := c.Resolve(previous, 768)
	wantDX := -0.39384152682629290 + 0.25
	wantDY := 3.1592304110527040 - 0.5
	wantDZ := 1.9656473304249290 + 0.75
	if math.Abs(got.DX-wantDX) > 2e-6 || math.Abs(got.DY-wantDY) > 2e-6 || math.Abs(got.DZ-wantDZ) > 2e-6 {
		t.Errorf("旋转速度 = (%.17g,%.17g,%.17g)，期望 (%.17g,%.17g,%.17g)",
			got.DX, got.DY, got.DZ, wantDX, wantDY, wantDZ)
	}

	// 无 ROTATE_DELTA 位时不得旋转。
	c.Flags = 32 | 64 | 128
	got = c.Resolve(previous, 768)
	if got.DX != 1.25 || got.DY != 1.5 || got.DZ != 3.75 {
		t.Errorf("无旋转位结果 = %+v", got)
	}
}

func TestMthLookupTableValues(t *testing.T) {
	if got := mcSin(0); got != 0 {
		t.Errorf("sin(0)=%v", got)
	}
	if got := mcCos(0); got != 1 {
		t.Errorf("cos(0)=%v", got)
	}
	rad := float32(13.7 * math.Pi / 180)
	if got, want := mcSin(rad), float32(0.23683731257915497); math.Abs(float64(got-want)) > 1e-7 {
		t.Errorf("sin(13.7deg)=%v，期望 %v", got, want)
	}
	if got, want := mcCos(rad), float32(0.97154933214187620); math.Abs(float64(got-want)) > 1e-7 {
		t.Errorf("cos(13.7deg)=%v，期望 %v", got, want)
	}
}

func TestLoginCompressionAtFrameBoundary(t *testing.T) {
	for _, split := range []int{0, 1, 3, 9} {
		addr, stop := fakeLoginServer(t, func(c net.Conn, _ *wire.Reader, _ [][]byte) {
			defer c.Close()
			enc := wire.NewFrameEncoder(1)
			login := enc.Encode(append(append([]byte{2, 42}, make([]byte, 15)...), 1, 'a', 0))
			rest := append(login, enc.Encode([]byte{0x32, 0, 0, 0, 9})...)
			head := []byte{2, 3, 1}
			if split != 0 {
				_, _ = c.Write(append(head, rest[:split]...))
				head = nil
			}
			_, _ = c.Write(append(head, rest[split:]...))
		})
		c, err := Dial(addr, 2*time.Second, 32)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		result, err := PerformHandshakeAndLogin(c, LoginRequest{ProtocolVersion: 763, Address: "localhost", Port: 25565, Username: "a"})
		if err != nil || result.UUID[0] != 42 {
			t.Fatalf("切分 %d: %+v %v", split, result, err)
		}
		expectFrames(t, c, []byte{0x32, 0, 0, 0, 9})
		_ = c.Close()
		stop()
	}
}
