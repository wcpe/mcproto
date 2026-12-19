package session

import (
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/internal/wire"
)

// 动作层编码必须能被解释器读回且关键字段语义保持。
func TestActionsRoundTripThroughInterpreter(t *testing.T) {
	raw, err := data.Protos.ReadFile(protoFile(763))
	if err != nil {
		t.Fatalf("数据缺失")
	}
	reg, err := schema.LoadFile(raw)
	if err != nil {
		t.Fatalf("装载失败")
	}

	encode := func(name string, vals map[string]any) []byte {
		t.Helper()
		id, ok := reg.PacketID("play", "toServer", name)
		if !ok {
			t.Fatalf("%s 无包 id", name)
		}
		w := wire.NewWriterCap(64)
		w.VarInt(id)
		ty, _ := reg.LookupDir("play", "toServer", "packet_"+name)
		if err := schema.Write(reg, ty, vals, w, nil); err != nil {
			t.Fatalf("%s 编码失败: %v", name, err)
		}
		return w.Bytes()
	}
	decode := func(name string, buf []byte) map[string]any {
		t.Helper()
		r := wire.NewReader(buf)
		r.VarInt() // 包 id
		ty, _ := reg.LookupDir("play", "toServer", "packet_"+name)
		v, err := schema.Read(reg, ty, r, nil)
		if err != nil {
			t.Fatalf("%s 解码失败: %v", name, err)
		}
		m, _ := v.(map[string]any)
		return m
	}

	// 攻击：use_entity mouse=1
	attackVals := map[string]any{"target": int64(42), "mouse": int64(1), "sneaking": false}
	back := decode("use_entity", encode("use_entity", attackVals))
	if toI64(back["target"]) != 42 || toI64(back["mouse"]) != 1 {
		t.Errorf("攻击回读 %+v", back)
	}

	// 挖掘：block_dig
	digVals := map[string]any{
		"status": int64(0), "location": PosValue(100, 64, -200),
		"face": int64(1), "sequence": int64(7),
	}
	back = decode("block_dig", encode("block_dig", digVals))
	if loc, _ := back["location"].(map[string]any); loc != nil {
		if toI64(loc["x"]) != 100 || toI64(loc["y"]) != 64 || toI64(loc["z"]) != -200 {
			t.Errorf("坐标回读 %+v", loc)
		}
	} else {
		t.Errorf("location 形态 %T", back["location"])
	}
	if toI64(back["sequence"]) != 7 {
		t.Errorf("sequence 回读 %v", back["sequence"])
	}

	// 聊天：chat_message
	chatVals := map[string]any{
		"message": "hello", "timestamp": int64(1700000000000), "salt": int64(0),
		"signature": nil, "offset": int64(0), "acknowledged": []byte{0, 0, 0},
	}
	back = decode("chat_message", encode("chat_message", chatVals))
	if back["message"] != "hello" {
		t.Errorf("聊天回读 %+v", back)
	}

	// 挥臂
	back = decode("arm_animation", encode("arm_animation", map[string]any{"hand": int64(0)}))
	if toI64(back["hand"]) != 0 {
		t.Errorf("挥臂回读 %+v", back)
	}

	// 实体动作：mapper 反映射
	entityVals := map[string]any{"entityId": int64(9), "actionId": "start_sneaking", "jumpBoost": int64(0)}
	back = decode("entity_action", encode("entity_action", entityVals))
	if toI64(back["entityId"]) != 9 {
		t.Errorf("实体动作回读 %+v", back)
	}

	// 使用物品
	if _, ok := reg.PacketID("play", "toServer", "use_item"); ok {
		back = decode("use_item", encode("use_item", map[string]any{"hand": int64(0), "sequence": int64(3)}))
		if toI64(back["sequence"]) != 3 {
			t.Errorf("use_item 回读 %+v", back)
		}
	}
}

func toI64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case float64:
		return int64(n)
	}
	return -999999
}
