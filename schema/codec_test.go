package schema

import (
	"bytes"
	"errors"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

func TestPublicCodecBytesAndBoundaries(t *testing.T) {
	reg := regWith(t, map[string]string{
		"Request": `["container",[{"name":"count","type":"varint"},{"name":"name","type":"string"},{"name":"data","type":["array",{"countType":"varint","type":"u8"}]}]]`,
	})
	ty, ok := reg.Lookup("Request")
	if !ok {
		t.Fatal("missing request type")
	}
	value := map[string]any{"count": int32(300), "name": "a中", "data": []any{uint8(0), uint8(255), uint8(7)}}
	got, err := Encode(reg, ty, value)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0xac, 0x02, 0x04, 'a', 0xe4, 0xb8, 0xad, 0x03, 0x00, 0xff, 0x07}
	if !bytes.Equal(got, want) {
		t.Fatalf("encoded bytes %x, want %x", got, want)
	}
	decoded, err := Decode(reg, ty, want)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.(map[string]any)["name"] != "a中" {
		t.Fatalf("decoded value %#v", decoded)
	}
	for i := range want {
		if _, err := Decode(reg, ty, want[:i]); !errors.Is(err, ErrDecodeTruncated) {
			t.Fatalf("prefix %d returned %v", i, err)
		}
	}
	if _, err := Decode(reg, ty, append(want, 0)); !errors.Is(err, ErrDecodeTrailing) {
		t.Fatalf("trailing byte returned %v", err)
	}
}

func TestPublicCodecDoesNotExposeInternalReader(t *testing.T) {
	reg := regWith(t, map[string]string{"Value": `"varint"`})
	ty, _ := reg.Lookup("Value")
	if _, err := Decode(reg, ty, wire.AppendVarInt(nil, 1)); err != nil {
		t.Fatal(err)
	}
}
