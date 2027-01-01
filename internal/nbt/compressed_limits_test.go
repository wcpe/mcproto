package nbt

import (
	"bytes"
	"compress/gzip"
	"testing"

	"github.com/wcpe/mcproto/internal/wire"
)

func TestCompressedNBTRejectsExtraStreamAndExcessiveSize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   []byte
		repeat int
	}{
		{"第二个压缩流", []byte{10, 0, 0, 0}, 2},
		{"超出解压预算", bytes.Repeat([]byte{0}, maxCompressedNBTPlain+1), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var blob bytes.Buffer
			for i := 0; i < tc.repeat; i++ {
				z := gzip.NewWriter(&blob)
				if _, err := z.Write(tc.data); err != nil {
					t.Fatal(err)
				}
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
			}
			w := wire.NewWriterCap(blob.Len() + 2)
			w.Int16(int16(blob.Len()))
			w.Write(blob.Bytes())
			r := wire.NewReader(w.Bytes())
			if ReadCompressed(r) != nil || r.Err() == nil {
				t.Fatal("接受非法物品压缩数据")
			}
		})
	}
	w := wire.NewWriterCap(32)
	if err := WriteCompressed(w, map[string]any{"data": make([]byte, maxCompressedNBTPlain)}); err == nil || w.Len() != 0 {
		t.Fatal("超限标签仍产生了压缩帧")
	}
}
