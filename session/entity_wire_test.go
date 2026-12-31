package session

import (
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/wcpe/mcproto/version"
)

// 固定的服务端包号与大端样本独立于生成代码和被测包表。
// 交互携带手，指定命中点还需先发三个浮点数。攻击没有这两组字段。
func TestEntityInteractionWire(t *testing.T) {
	for _, tc := range []struct {
		protocol int32
		id       byte
	}{
		{763, 0x10}, {764, 0x12}, {765, 0x13}, {766, 0x16}, {767, 0x16},
		{768, 0x18}, {769, 0x18}, {770, 0x18}, {771, 0x19}, {772, 0x19},
		{773, 0x19}, {774, 0x19},
	} {
		t.Run(strconv.Itoa(int(tc.protocol)), func(t *testing.T) {
			v, peer := payloadPair(t, tc.protocol)
			if err := v.Attack(300, true); err != nil {
				t.Fatal(err)
			}
			peer.expect([]byte{tc.id, 0xac, 2, 1, 1})
			if err := v.Interact(7, 1, false); err != nil {
				t.Fatal(err)
			}
			peer.expect([]byte{tc.id, 7, 0, 1, 0})
			if err := v.InteractAt(16384, -0.25, 0.5, 1.5, 0, true); err != nil {
				t.Fatal(err)
			}
			peer.expect([]byte{tc.id, 0x80, 0x80, 1, 2,
				0xbe, 0x80, 0, 0, 0x3f, 0, 0, 0, 0x3f, 0xc0, 0, 0, 0, 1})
		})
	}
}

func TestEntityInteractionRejectsInvalidFields(t *testing.T) {
	v, peer := payloadPair(t, 767)
	other, err := version.NewRegistry().Load(763)
	if err != nil {
		t.Fatal(err)
	}
	mixed := NewVersionedConn(v.Conn, other, 767)
	for _, err := range []error{
		mixed.Attack(300, false),
		mixed.Interact(300, 0, true),
		mixed.InteractAt(300, 0, 0, 0, 1, true),
		v.Interact(300, -1, false),
		v.InteractAt(300, 0, 0, 0, 2, false),
		v.InteractAt(300, 0, float32(math.NaN()), 0, 1, false),
		v.InteractAt(300, float32(math.Inf(1)), 0, 0, 0, false),
	} {
		if err == nil {
			t.Error("错误包表、手或命中点没有被拒绝")
		}
	}
	if err := v.Attack(7, false); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x16, 7, 1, 0})
}

func TestEntityInteractionPhase(t *testing.T) {
	v, peer := payloadPair(t, 767)
	peer.success(767, peer.login(v.Conn, LoginRequest{ProtocolVersion: 767}))
	if err := v.Attack(300, false); !errors.Is(err, ErrPayloadPhase) {
		t.Fatalf("配置期间允许了攻击: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- TraverseConfiguration(v.Conn, v.Reg, 767, nil) }()
	peer.write([]byte{3})
	peer.expect([]byte{3})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := v.Interact(300, 0, false); err != nil {
		t.Fatal(err)
	}
	peer.expect([]byte{0x16, 0xac, 2, 0, 0, 0})
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	if err := v.InteractAt(300, 0, 1, 0, 0, true); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("断线后仍可对旧编号发送交互: %v", err)
	}
}

func TestEntityEventBoundaries(t *testing.T) {
	v, _ := payloadPair(t, 767)
	if _, known, err := v.DecodeEntityEvent("entity_metadata", []byte{42, 0, 127, 0xff}); err == nil || !known {
		t.Error("未知序列化类型被当成无值元数据")
	}
	if _, known, err := v.DecodeEntityEvent("entity_destroy", []byte{2, 42, 43}); !known || err != nil {
		t.Errorf("实体编号列表没有按移除包处理: %v", err)
	}
	if _, known, err := v.DecodeEntityEvent("entity_teleport", make([]byte, 28)); !known || err != nil {
		t.Errorf("传送未被识别: %v", err)
	}
	damage, known, err := v.DecodeEntityEvent("damage_event", []byte{42, 7, 10, 0, 0})
	if !known || err != nil || damage.SourceCauseID != 9 || damage.SourceDirectID != -1 {
		t.Errorf("伤害来源应为实体 9，直接来源缺失: %v", err)
	}
	mixed := NewVersionedConn(nil, v.Reg, 763)
	if _, known, err := mixed.DecodeEntityEvent("entity_status", []byte{0, 0, 0, 42, 2}); !known || err == nil {
		t.Error("混用协议包表仍返回了实体事件")
	}
}
