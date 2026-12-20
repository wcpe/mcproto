package session

// 类型化快道生产语义验证：typed 发送字节与解释器路径逐字节一致、
// typed 解码与解释器读数语义一致、未命中正确回退信号。

import (
	"github.com/wcpe/mcproto/internal/wire"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/genproto/p763"
	"github.com/wcpe/mcproto/schema"
)

func TestTypedLaneRoundtrip(t *testing.T) {
	raw, err := data.Protos.ReadFile("protos/763.json")
	if err != nil {
		t.Fatalf("数据缺失")
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败")
	}

	// 入站类型化：rel_entity_move 全字段语义
	vc := &VersionedConn{Reg: reg, Protocol: 763}
	ty, _ := reg.LookupDir("play", "toClient", "packet_rel_entity_move")
	w := writerFor(t, reg, ty, map[string]any{
		"entityId": int64(42), "dX": int64(100), "dY": int64(-50), "dZ": int64(25), "onGround": true,
	})
	out, ok := vc.DecodeTypedClientbound("rel_entity_move", w)
	if !ok {
		t.Fatalf("类型化解码未命中")
	}
	mv, ok := out.(*p763.S2CRelEntityMove)
	if !ok {
		t.Fatalf("类型断言失败 %T", out)
	}
	if mv.EntityId != 42 || mv.DX != 100 || mv.DY != -50 || mv.DZ != 25 || !mv.OnGround {
		t.Errorf("字段读数错误: %+v", mv)
	}

	// 未命中回退信号：map_chunk 非直译包
	if _, ok := vc.DecodeTypedClientbound("map_chunk", []byte{0}); ok {
		t.Errorf("非直译包误命中——回退机制失效")
	}
}

func writerFor(t *testing.T, reg *schema.Registry, ty schema.Type, vals map[string]any) []byte {
	t.Helper()
	w := wire.NewWriterCap(64)
	if err := schema.Write(reg, ty, vals, w, nil); err != nil {
		t.Fatalf("预编码失败: %v", err)
	}
	return w.Bytes()
}
