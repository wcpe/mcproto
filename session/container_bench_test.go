package session

import "testing"

// 767 的普通单箱为 27 个容器槽加 36 个玩家槽。保留非空物品和光标，避免仅测空列表。
func BenchmarkContainerDecode(b *testing.B) {
	v := NewVersionedConn(nil, loadBenchReg(b, 767), 767)
	full := append([]byte{1, 7, 63, 3, 0xac, 2, 0, 0}, make([]byte, 62)...)
	full = append(full, 3, 0xac, 2, 0, 0)
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"window_items", full},
		{"set_slot", []byte{1, 8, 0, 4, 3, 0xac, 2, 1, 0, 3, 7}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				event, known, err := v.DecodeContainerEvent(tc.name, tc.body)
				if err != nil || !known || event.WindowID != 1 || !event.HasStateID {
					b.Fatal("窗口样本解码失败", err)
				}
			}
		})
	}
}

// 记录兼容入口的编码和队列开销，不计网络调度。
func BenchmarkContainerClick(b *testing.B) {
	v := NewVersionedConn(&Conn{queue: make(chan writeItem, 1), done: make(chan struct{})}, loadBenchReg(b, 767), 767)
	changed := []ChangedSlot{{Location: 0, Item: EmptySlot()}}
	cursor := ItemSlot(300, 3, nil)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := v.WindowClick(1, 7, 0, 0, ClickNormal, changed, cursor); err != nil {
			b.Fatal(err)
		}
		<-v.queue
	}
}
