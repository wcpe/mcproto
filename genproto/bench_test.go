package genproto_test

// 生成码 vs 解释器性能对比基准：生产化收益量化。
// 选定压测最热 inbound 包族（实体移动/速度/keepalive）为样本。

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/genproto/p763"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

func benchReg763(b *testing.B) *schema.Registry {
	raw, err := data.Protos.ReadFile("protos/763.json")
	if err != nil {
		b.Fatalf("数据缺失")
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		b.Fatalf("装载失败")
	}
	return reg
}

// rel_entity_move 字节样本（预编码一次，双方解码同字节）。
func relMoveBytes(b *testing.B, reg *schema.Registry) []byte {
	ty, _ := reg.LookupDir("play", "toClient", "packet_rel_entity_move")
	w := wire.NewWriterCap(32)
	if err := schema.Write(reg, ty, map[string]any{
		"entityId": int64(1234), "dX": int64(16), "dY": int64(-8), "dZ": int64(32), "onGround": true,
	}, w, nil); err != nil {
		b.Fatalf("预编码失败: %v", err)
	}
	return w.Bytes()
}

func BenchmarkDecodeRelMoveGenerated(b *testing.B) {
	raw := relMoveBytes(b, benchReg763(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := wire.NewReader(raw)
		v := &p763.S2CRelEntityMove{}
		p763.DecodeS2CRelEntityMove(r, v)
	}
}

func BenchmarkDecodeRelMoveInterp(b *testing.B) {
	reg := benchReg763(b)
	raw := relMoveBytes(b, reg)
	ty, _ := reg.LookupDir("play", "toClient", "packet_rel_entity_move")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := wire.NewReader(raw)
		if _, err := schema.Read(reg, ty, r, nil); err != nil {
			b.Fatalf("解码失败: %v", err)
		}
	}
}

func BenchmarkEncodeRelMoveGenerated(b *testing.B) {
	v := &p763.S2CRelEntityMove{EntityId: 1234, DX: 16, DY: -8, DZ: 32, OnGround: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := wire.NewWriterCap(32)
		p763.EncodeS2CRelEntityMove(w, v)
	}
}

func BenchmarkEncodeRelMoveInterp(b *testing.B) {
	reg := benchReg763(b)
	ty, _ := reg.LookupDir("play", "toClient", "packet_rel_entity_move")
	vals := map[string]any{
		"entityId": int64(1234), "dX": int64(16), "dY": int64(-8), "dZ": int64(32), "onGround": true,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := wire.NewWriterCap(32)
		if err := schema.Write(reg, ty, vals, w, nil); err != nil {
			b.Fatalf("编码失败: %v", err)
		}
	}
}
