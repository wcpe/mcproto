package nbt

import (
	"bytes"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

func TestCompressedRoundtrip(t *testing.T) {
	w := wire.NewWriterCap(128)
	want := map[string]any{"answer": int32(42), "name": "legacy"}
	if err := WriteCompressed(w, want); err != nil {
		t.Fatal(err)
	}
	if len(w.Bytes()) <= 2 || bytes.Equal(w.Bytes(), []byte{0xff, 0xff}) {
		t.Fatalf("compressed NBT 未产生数据: %x", w.Bytes())
	}
	got := ReadCompressed(wire.NewReader(w.Bytes()))
	if gotMap, ok := got.(map[string]any); !ok || gotMap["answer"] != int32(42) || gotMap["name"] != "legacy" {
		t.Fatalf("compressed NBT 往返=%v", got)
	}
}

func TestCompressedEmptyUsesShortSentinel(t *testing.T) {
	w := wire.NewWriterCap(2)
	if err := WriteCompressed(w, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.Bytes(), []byte{0xff, 0xff}) {
		t.Fatalf("空 compressed NBT=%x", w.Bytes())
	}
	if got := ReadCompressed(wire.NewReader(w.Bytes())); got != nil {
		t.Fatalf("空 compressed NBT 解码=%v", got)
	}
}
