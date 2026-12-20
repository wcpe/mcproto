package session

import (
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/version"
)

// TestCraftRecipeCrossVersionWire 合成请求跨版本字节形态：
// 763 recipe string 标识符 vs 768+ recipeId varint——分歧编码各自正确。
func TestCraftRecipeCrossVersionWire(t *testing.T) {
	cases := []struct {
		proto  int32
		recipe any
		check  func(t *testing.T, body []byte)
	}{
		{763, "minecraft:torch", func(t *testing.T, body []byte) {
			needle := []byte("minecraft:torch")
			found := false
			for i := 0; i+len(needle) <= len(body); i++ {
				if string(body[i:i+len(needle)]) == string(needle) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("763 craft 缺 string 配方: %x", body)
			}
		}},
		{768, int64(42), func(t *testing.T, body []byte) {
			// 尾两字节 recipeId varint(42=0x2a) + makeAll true
			if len(body) < 3 || body[len(body)-2] != 0x2a || body[len(body)-1] != 0x01 {
				t.Errorf("768 craft recipeId/makeAll 字节异常: %x", body)
			}
		}},
		{774, int64(7), func(t *testing.T, body []byte) {
			if len(body) < 3 || body[len(body)-2] != 0x07 {
				t.Errorf("774 craft recipeId 字节异常: %x", body)
			}
		}},
	}
	for _, tc := range cases {
		client, server := net.Pipe()
		c := NewConn(client, 8)
		reg := version.NewRegistry()
		r, err := reg.Load(tc.proto)
		if err != nil {
			t.Fatalf("%d schema: %v", tc.proto, err)
		}
		vc := NewVersionedConn(c, r, tc.proto)
		frameCh := make(chan []byte, 4)
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := server.Read(buf)
				if err != nil {
					return
				}
				cp := make([]byte, n)
				copy(cp, buf[:n])
				frameCh <- cp
			}
		}()
		if err := vc.CraftRecipe(1, tc.recipe, true); err != nil {
			t.Fatalf("%d craft 发送失败: %v", tc.proto, err)
		}
		select {
		case frame := <-frameCh:
			// 帧格式：length varint + body——跳过 length 前缀断言包体
			// 写循环直通无压缩无加密，length 前缀为首个 varint
			body := frame
			for len(body) > 0 && body[0]&0x80 != 0 {
				body = body[1:]
			}
			if len(body) > 0 {
				body = body[1:] // length varint 最后一字节
			}
			tc.check(t, body)
		case <-time.After(2 * time.Second):
			t.Errorf("%d craft 帧未到达", tc.proto)
		}
		c.Close()
		server.Close()
	}
}
