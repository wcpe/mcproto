package schema

import (
	"bytes"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
)

func TestProtocol5SlotUsesCompressedNBT(t *testing.T) {
	raw, err := data.Protos.ReadFile("protos/5.json")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := LoadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	ty := Native("slot")

	empty := wire.NewWriterCap(16)
	if err := Write(reg, ty, map[string]any{"blockId": int16(-1)}, empty, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(empty.Bytes(), []byte{0xff, 0xff}) {
		t.Fatalf("旧版空槽=%x", empty.Bytes())
	}

	w := wire.NewWriterCap(128)
	want := map[string]any{
		"blockId":    int16(1),
		"itemCount":  int8(1),
		"itemDamage": int16(0),
		"nbtData":    map[string]any{"answer": int32(42)},
	}
	if err := Write(reg, ty, want, w, nil); err != nil {
		t.Fatal(err)
	}
	got, err := Read(reg, ty, wire.NewReader(w.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if m["blockId"] != int16(1) || m["itemCount"] != int8(1) || m["itemDamage"] != int16(0) {
		t.Fatalf("旧版槽位字段=%v", m)
	}
	nbtValue, ok := m["nbtData"].(map[string]any)
	if !ok || nbtValue["answer"] != int32(42) {
		t.Fatalf("旧版压缩 NBT=%v", m["nbtData"])
	}
}
