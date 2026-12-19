package wire

import (
	"bytes"
	"testing"
)

func payload(sample byte, n int) []byte {
	p := make([]byte, n)
	for i := range p {
		p[i] = sample + byte(i%7)
	}
	return p
}

func TestUncompressedFrameRoundtrip(t *testing.T) {
	enc := NewFrameEncoder(-1)
	dec := NewFrameDecoder(-1)
	in := payload(0x10, 100)
	frame := enc.Encode(in)

	// 帧结构：varint 总长 + 载荷原样
	bodyLen, nlen, err := ReadVarInt(frame)
	if err != nil || int(bodyLen) != len(in) {
		t.Fatalf("长度前缀异常: len=%d err=%v", bodyLen, err)
	}
	if !bytes.Equal(frame[nlen:], in) {
		t.Fatal("无压缩态包体应原样跟随")
	}

	frames, err := dec.Feed(frame)
	if err != nil || len(frames) != 1 || !bytes.Equal(frames[0], in) {
		t.Fatalf("解码往返失败: frames=%d err=%v", len(frames), err)
	}
}

func TestSmallPacketNotCompressed(t *testing.T) {
	enc := NewFrameEncoder(256)
	dec := NewFrameDecoder(256)
	in := payload(0x20, 100) // 小于阈值
	frame := enc.Encode(in)
	frames, err := dec.Feed(frame)
	if err != nil || len(frames) != 1 || !bytes.Equal(frames[0], in) {
		t.Fatalf("小包往返失败: err=%v", err)
	}
	// 包体应以 varint 0 引导（未压缩标记）
	_, nlen, _ := ReadVarInt(frame)
	if frame[nlen] != 0x00 {
		t.Error("小包应以数据长度 0 引导")
	}
}

func TestLargePacketCompressedRoundtrip(t *testing.T) {
	enc := NewFrameEncoder(64)
	dec := NewFrameDecoder(64)
	in := bytes.Repeat([]byte{0xAA}, 1000) // 高重复度，压缩率可观
	frame := enc.Encode(in)
	if len(frame) >= len(in) {
		t.Errorf("帧长 %d 未小于原始 %d，压缩未生效", len(frame), len(in))
	}
	frames, err := dec.Feed(frame)
	if err != nil || len(frames) != 1 || !bytes.Equal(frames[0], in) {
		t.Fatalf("大包往返失败: err=%v", err)
	}
	// 数据长度字段应为解压后长度 1000
	_, nlen, _ := ReadVarInt(frame)
	dl, _, _ := ReadVarInt(frame[nlen:])
	if dl != 1000 {
		t.Errorf("数据长度字段 = %d, 期望 1000", dl)
	}
}

func TestFragmentedFrameReassembly(t *testing.T) {
	enc := NewFrameEncoder(-1)
	dec := NewFrameDecoder(-1)
	p1 := payload(0x30, 50)
	p2 := payload(0x40, 70)
	stream := append(enc.Encode(p1), enc.Encode(p2)...)

	// 逐字节喂入模拟极端分片
	// 零拷贝契约：帧内容必须当轮消费断言，跨 Feed 留存行为本身即违约
	var expect [][]byte
	if len(p1) > 0 {
		expect = append(expect, p1)
	}
	expect = append(expect, p2)
	matched := 0
	for i := 0; i < len(stream); i++ {
		frames, err := dec.Feed(stream[i : i+1])
		if err != nil {
			t.Fatalf("第 %d 字节喂入出错: %v", i, err)
		}
		for _, f := range frames {
			if matched >= len(expect) {
				t.Fatalf("多出帧")
			}
			if !bytes.Equal(f, expect[matched]) {
				t.Fatalf("第 %d 帧内容不符", matched)
			}
			matched++
		}
	}
	if matched != 2 {
		t.Fatalf("分片重组失败: 仅拼出 %d 帧", matched)
	}
}

func TestDecompressedLengthMismatchError(t *testing.T) {
	// 手工构造一个声明解压长度错误的压缩帧
	dec := NewFrameDecoder(64)
	bad := NewWriter()
	bad.VarInt(999)                                                   // 声明解压后 999 字节
	bad.Write([]byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01}) // 合法 zlib 空流
	body := bad.Bytes()
	frame := NewWriter()
	frame.VarInt(int32(len(body)))
	frame.Write(body)
	_, err := dec.Feed(frame.Bytes())
	if err == nil {
		t.Error("期望解压长度不符判错，实际通过")
	}
}

func BenchmarkEncodeCompressedFrame(b *testing.B) {
	enc := NewFrameEncoder(64)
	in := payload(0x50, 512)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = enc.Encode(in)
	}
}

func BenchmarkEncodeUncompressedFrame(b *testing.B) {
	enc := NewFrameEncoder(-1)
	in := payload(0x50, 512)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = enc.Encode(in)
	}
}
