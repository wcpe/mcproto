package genproto_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
)

// 每个时代使用相同数值的原版包体。包号查表与注册表装载在计时之外，
// 分别测量序列化、反序列化的代价。基准不以本库编码的输出生成输入样本。
func BenchmarkProtocolFamilies(b *testing.B) {
	registry := version.NewRegistry()
	for _, spec := range data.VersionManifest() {
		if spec.Status != data.VersionStable {
			continue
		}
		p := spec.Protocol
		reg, err := registry.Load(p)
		if err != nil {
			b.Fatal(err)
		}
		heartbeat, head := []byte{42}, []byte{42, 64}
		switch {
		case p <= 5:
			heartbeat = []byte{0, 0, 0, 42}
			head = []byte{0, 0, 0, 42, 64}
		case p >= 340:
			heartbeat = []byte{0, 0, 0, 0, 0, 0, 0, 42}
		}
		for _, frame := range []struct {
			dir, name string
			raw       []byte
		}{
			{"toClient", "keep_alive", heartbeat},
			{"toClient", "entity_head_rotation", head},
			{"toServer", "held_item_slot", []byte{0, 4}},
		} {
			codec, ok := versionCodecs[p][frame.dir+"/"+frame.name]
			if !ok {
				b.Fatalf("协议 %d 缺少静态包 %s", p, frame.name)
			}
			typ, ok := reg.PacketType("play", frame.dir, frame.name)
			if !ok {
				b.Fatalf("协议 %d 缺少解释器定义 %s", p, frame.name)
			}
			typed := codec.New()
			reader := wire.NewReader(frame.raw)
			codec.Decode(reader, typed)
			if reader.Err() != nil || reader.Remaining() != 0 {
				b.Fatal("静态样本解析失败")
			}
			reader = wire.NewReader(frame.raw)
			fields, err := schema.Read(reg, typ, reader, nil)
			if err != nil || reader.Err() != nil || reader.Remaining() != 0 {
				b.Fatal("解释器样本解析失败")
			}
			w := wire.NewWriterCap(16)
			codec.Encode(w, typed)
			if !bytes.Equal(w.Bytes(), frame.raw) {
				b.Fatal("静态编码与独立样本不符")
			}
			w.Reset()
			if err := schema.Write(reg, typ, fields, w, nil); err != nil || !bytes.Equal(w.Bytes(), frame.raw) {
				b.Fatal("解释器编码与独立样本不符")
			}
			path := fmt.Sprintf("p%d/%s/", p, frame.name)
			b.Run(path+"decode/generated", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					r := wire.NewReader(frame.raw)
					codec.Decode(r, codec.New())
					if r.Err() != nil {
						b.Fatal(r.Err())
					}
				}
			})
			b.Run(path+"decode/interpreted", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := schema.Read(reg, typ, wire.NewReader(frame.raw), nil); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run(path+"encode/generated", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					w.Reset()
					codec.Encode(w, typed)
				}
			})
			b.Run(path+"encode/interpreted", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					w.Reset()
					if err := schema.Write(reg, typ, fields, w, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
