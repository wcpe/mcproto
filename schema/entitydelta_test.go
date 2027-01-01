package schema

import (
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

func TestEntityDeltaLinearRoundTrip(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	want := map[string]any{
		"onGround": true,
		"steps":    []any{map[string]any{"ticks": int32(0), "dX": int16(1), "dY": int16(-2), "dZ": int16(3)}},
	}
	got := roundtrip(t, reg, Native("entityDelta"), want).(map[string]any)
	if got["onGround"] != true || len(got["steps"].([]any)) != 1 {
		t.Fatalf("线性 entityDelta 往返错误: %#v", got)
	}
	step := got["steps"].([]any)[0].(map[string]any)
	if step["dX"] != int16(1) || step["dY"] != int16(-2) || step["dZ"] != int16(3) || step["ticks"] != int32(0) {
		t.Fatalf("线性 entityDelta 步进错误: %#v", step)
	}
}

func TestEntityDeltaV2SteppedRoundTrip(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	want := map[string]any{
		"onGround":         false,
		"startImmediately": true,
		"steps": []any{
			map[string]any{"ticks": int32(2), "dX": int16(10), "dY": int16(-20), "dZ": int16(30)},
			map[string]any{"ticks": int32(5), "dX": int16(-40), "dY": int16(50), "dZ": int16(-60)},
		},
	}
	w := wire.NewWriterCap(64)
	if err := writeNative(reg, "entityDeltaV2", want, w, nil); err != nil {
		t.Fatal(err)
	}
	if want := []byte{0x04, 0x01, 0x02, 0x00, 0x0a, 0xff, 0xec, 0x00, 0x1e, 0x05, 0xff, 0xd8, 0x00, 0x32, 0xff, 0xc4}; string(w.Bytes()) != string(want) {
		t.Fatalf("V2 stepped 编码错误: %x", w.Bytes())
	}
	got, err := readNative(reg, "entityDeltaV2", wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	gm := got.(map[string]any)
	if gm["startImmediately"] != true || len(gm["steps"].([]any)) != 2 {
		t.Fatalf("V2 stepped 往返错误: %#v", gm)
	}
}

func TestNullableVarIntRoundTrip(t *testing.T) {
	reg := &Registry{types: map[string]Type{}}
	for _, value := range []any{nil, int32(0), int32(42)} {
		got := roundtrip(t, reg, Native("nullableVarInt"), value)
		if got != value {
			t.Fatalf("nullableVarInt %v -> %v", value, got)
		}
	}
}

func TestSteppedZeroTickAndInvalidLengths(t *testing.T) {
	for _, v2 := range []bool{false, true} {
		input := []byte{2}
		if v2 {
			input = append(input, 1)
		}
		input = append(input, 0, 0, 1, 0, 2, 0, 3)
		val, err := readEntityDelta(wire.NewReader(input), v2)
		if err != nil {
			t.Fatal(err)
		}
		w := wire.NewWriterCap(16)
		if err = writeEntityDelta(w, val, v2); err != nil || string(input) != string(w.Bytes()) {
			t.Fatalf("零偏移单步丢失 %x %v", w.Bytes(), err)
		}
		for _, bad := range [][]byte{{0xff, 0xff, 0xff, 0xff, 7, 1}, input[:len(input)-1]} {
			if _, err := readEntityDelta(wire.NewReader(bad), v2); err == nil {
				t.Fatal("错误接纳步数或截断数据")
			}
		}
	}
	for _, step := range []any{nil, map[string]any{"dX": 0}, map[string]any{"dX": 32768, "dY": 0, "dZ": 0}} {
		if err := writeEntityDelta(wire.NewWriterCap(16), map[string]any{"steps": []any{step}}, false); err == nil {
			t.Fatal("错误步进数据不能静默归零")
		}
	}
}
