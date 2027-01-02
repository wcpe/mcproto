package session

import (
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
	"testing"
)

// 独立拼出完整包体。用非零末项和紧接的区块字节检查长度边界。
func TestBiomeAndLightLayoutBoundaries(t *testing.T) {
	registry := version.NewRegistry()
	decode := func(protocol int32, name string, body []byte) map[string]any {
		t.Helper()
		reg, err := registry.Load(protocol)
		if err != nil {
			t.Fatal(err)
		}
		typ, ok := reg.PacketType("play", "toClient", name)
		if !ok {
			t.Fatalf("协议 %d 缺少 %s", protocol, name)
		}
		if _, err := schema.Decode(reg, typ, body[:len(body)-1]); err == nil {
			t.Fatalf("协议 %d 的 %s 接受截断载荷", protocol, name)
		}
		v, err := schema.Decode(reg, typ, body)
		if err != nil {
			t.Fatalf("协议 %d 的 %s 解码失败：%v", protocol, name, err)
		}
		return v.(map[string]any)
	}
	for _, p := range []int32{573, 575, 578, 735, 736, 751, 753, 754, 755, 756} {
		body := make([]byte, 8)
		if p < 755 {
			body = append(body, 1)
		}
		if p == 735 || p == 736 {
			body = append(body, 1)
		}
		body = append(body, 0, 10, 0, 0, 0)
		if p < 751 {
			body = append(body, make([]byte, 4096)...)
			body[len(body)-1] = 42
		} else {
			body = append(body, 0x80, 8)
			body = append(body, make([]byte, 1023)...)
			body = append(body, 42)
		}
		fields := decode(p, "map_chunk", append(body, 1, 0x5a, 0))
		biomes, _ := fields["biomes"].([]any)
		raw, _ := fields["chunkData"].([]byte)
		if len(biomes) != 1024 || biomes[1023] != int32(42) || len(raw) != 1 || raw[0] != 0x5a {
			t.Fatalf("协议 %d 的 map_chunk.biomes 与区块数据边界错误", p)
		}
	}
	for _, p := range []int32{755, 756, 757, 758, 759, 760, 761, 762} {
		// 一个非空天空光照区段，其他三个掩码为空。每个区段 4096 个半字节。
		body := []byte{1, 2, 1, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0x80, 16}
		body = append(body, make([]byte, 2048)...)
		body[len(body)-1] = 0xf1
		v := decode(p, "update_light", append(body, 0))
		sky, _ := v["skyLight"].([]any)
		if len(sky) != 1 {
			t.Fatalf("协议 %d 的 update_light.skyLight 数量错误", p)
		}
		light, _ := sky[0].([]any)
		if len(light) != 2048 || light[2047] != uint8(0xf1) {
			t.Fatalf("协议 %d 的 update_light.skyLight 区段边界错误", p)
		}
	}
}
