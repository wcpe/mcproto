package session

import "testing"

// 固定的 767 实体样本便于和同一台机器上的旧解码路径比较。
func BenchmarkEntityDecode(b *testing.B) {
	v := NewVersionedConn(nil, loadBenchReg(b, 767), 767)
	for _, sample := range []struct {
		name string
		body []byte
	}{
		{"spawn_entity", append([]byte{42}, make([]byte, 51)...)},
		{"rel_entity_move", []byte{42, 0xff, 0xe0, 0, 16, 0, 64, 1}},
		{"entity_metadata", []byte{42, 0, 0, 64, 9, 3, 0x41, 0x20, 0, 0, 0xff}},
		{"damage_event", []byte{42, 7, 10, 10, 0}},
	} {
		b.Run(sample.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				event, known, err := v.DecodeEntityEvent(sample.name, sample.body)
				if !known || err != nil || event.EntityID != 42 {
					b.Fatal("实体样本解码失败", err)
				}
			}
		})
	}
}

// 在当前协程取出入队包，排除网络调度耗时。
func BenchmarkEntityInteraction(b *testing.B) {
	v := NewVersionedConn(&Conn{queue: make(chan writeItem, 1), done: make(chan struct{})}, loadBenchReg(b, 767), 767)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := v.InteractAt(300, .125, .5, -.25, 1, true); err != nil {
			b.Fatal(err)
		}
		<-v.queue
	}
}

func BenchmarkEntityStepDecode(b *testing.B) {
	v := NewVersionedConn(nil, loadBenchReg(b, 779), 779)
	body := []byte{42, 5, 1, 1, 16, 0, 0, 0, 0, 0, 2, 0, 0, 240, 0, 8, 0}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		event, known, err := v.DecodeEntityEvent("rel_entity_move", body)
		if err != nil || !known || len(event.RelativeSteps) != 2 || event.EntityID != 42 {
			b.Fatal("插值样本解析失败", err)
		}
	}
}
