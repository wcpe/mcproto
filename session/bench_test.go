package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// 系统性性能基准：生产热路径量化底座。
//
// 覆盖三档：
//   1. 解释器编解码单包成本（生产基线路径）
//   2. 移动 fast path vs 解释器对比（静态编码收益量化）
//   3. 代表性 inbound 解码（压测 CPU 大头：实体/区块系世界流量）
//
// 运行：go test ./session/ -bench . -benchmem -benchtime 1s

func loadBenchReg(b *testing.B, proto int32) *schema.Registry {
	b.Helper()
	raw, err := data.Protos.ReadFile(protoFile(proto))
	if err != nil {
		b.Fatalf("%d 数据缺失", proto)
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		b.Fatalf("%d 装载失败", proto)
	}
	return reg
}

func benchEncode(b *testing.B, reg *schema.Registry, state, dir, name string, vals map[string]any) {
	b.Helper()
	id, ok := reg.PacketID(state, dir, name)
	if !ok {
		b.Fatalf("包 %s 不存在", name)
	}
	ty, _ := reg.LookupDir(state, dir, "packet_"+name)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := wire.NewWriterCap(128)
		w.VarInt(id)
		if err := schema.Write(reg, ty, vals, w, nil); err != nil {
			b.Fatalf("编码失败: %v", err)
		}
	}
}

func benchDecodeBytes(b *testing.B, reg *schema.Registry, state, dir, name string, vals map[string]any) {
	b.Helper()
	id, ok := reg.PacketID(state, dir, name)
	if !ok {
		b.Fatalf("包 %s 不存在", name)
	}
	ty, _ := reg.LookupDir(state, dir, "packet_"+name)
	w := wire.NewWriterCap(256)
	w.VarInt(id)
	if err := schema.Write(reg, ty, vals, w, nil); err != nil {
		b.Fatalf("预编码失败: %v", err)
	}
	raw := w.Bytes()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := wire.NewReader(raw)
		r.VarInt()
		if _, err := schema.Read(reg, ty, r, nil); err != nil {
			b.Fatalf("解码失败: %v", err)
		}
	}
}

// ---- 出站移动系：fast path vs 解释器 ----

var benchPositionVals = map[string]any{
	"x": 100.5, "y": 64.0, "z": -200.25, "onGround": true, "flags": byte(1),
}

func BenchmarkInterpEncodePosition763(b *testing.B) {
	benchEncode(b, loadBenchReg(b, 763), "play", "toServer", "position", benchPositionVals)
}

func BenchmarkInterpDecodePosition763(b *testing.B) {
	benchDecodeBytes(b, loadBenchReg(b, 763), "play", "toServer", "position", benchPositionVals)
}

func BenchmarkFastPathVsInterpPosition(b *testing.B) {
	reg := loadBenchReg(b, 763)
	// fast path 编码（不入队，直接比编码函数）
	id, _ := reg.PacketID("play", "toServer", "position")
	ty, _ := reg.LookupDir("play", "toServer", "packet_position")
	vc := &VersionedConn{Reg: reg, Protocol: 763}

	b.Run("fastpath", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, ok := vc.tryFastMovement(id, "position", benchPositionVals); !ok {
				b.Fatalf("fast path 未命中")
			}
		}
	})
	b.Run("interp", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			w := wire.NewWriterCap(64)
			w.VarInt(id)
			if err := schema.Write(reg, ty, benchPositionVals, w, nil); err != nil {
				b.Fatalf("编码失败: %v", err)
			}
		}
	})
}

// ---- inbound 解码系：压测 CPU 大头 ----

func BenchmarkInterpDecodeEntityRelMove763(b *testing.B) {
	// entity_move 形态：entityId varint + dX/dY/dZ short + onGround bool
	benchDecodeBytes(b, loadBenchReg(b, 763), "play", "toClient", "rel_entity_move", map[string]any{
		"entityId": int64(1234), "dX": int64(16), "dY": int64(-8), "dZ": int64(32), "onGround": true,
	})
}

func BenchmarkInterpDecodeKeepalive763(b *testing.B) {
	benchDecodeBytes(b, loadBenchReg(b, 763), "play", "toClient", "keep_alive", map[string]any{
		"keepAliveId": int64(123456789),
	})
}

func BenchmarkInterpDecodeCustomPayload763(b *testing.B) {
	benchDecodeBytes(b, loadBenchReg(b, 763), "play", "toClient", "custom_payload", map[string]any{
		"channel": "testmod:sync", "data": make([]byte, 256),
	})
}

func BenchmarkInterpDecodeEntityVelocity763(b *testing.B) {
	benchDecodeBytes(b, loadBenchReg(b, 763), "play", "toClient", "entity_velocity", map[string]any{
		"entityId": int64(1234), "velocityX": int64(100), "velocityY": int64(50), "velocityZ": int64(-100),
	})
}

// ---- 跨版本一致性抽样：版本差异成本 ----

func BenchmarkInterpDecodePosition774(b *testing.B) {
	benchDecodeBytes(b, loadBenchReg(b, 774), "play", "toServer", "position", benchPositionVals)
}

func BenchmarkInterpEncodePosition774(b *testing.B) {
	benchEncode(b, loadBenchReg(b, 774), "play", "toServer", "position", benchPositionVals)
}
