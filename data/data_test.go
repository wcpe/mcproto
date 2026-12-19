package data

import (
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/schema"
)

// 全版本装载验证：每个内嵌 protocol.json 必须零报错装载。
// 这是「接入新版本=录数据」架构承诺的回归锚点。
func TestAllVersionsLoad(t *testing.T) {
	for _, proto := range Versions {
		data, err := Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Errorf("%d(%s) 数据文件缺失: %v", proto, GameVersion[proto], err)
			continue
		}
		reg, err := schema.LoadFile(data)
		if err != nil {
			t.Errorf("%d(%s) 装载失败: %v", proto, GameVersion[proto], err)
			continue
		}
		if len(reg.Names()) < 200 {
			t.Errorf("%d 类型数 %d 异常偏少", proto, len(reg.Names()))
		}
		t.Logf("%d(%s) 装载 %d 类型", proto, GameVersion[proto], len(reg.Names()))
	}
}

func TestVersionRegistryComplete(t *testing.T) {
	if len(Versions) != 12 {
		t.Errorf("版本数 %d, 期望 12（763-774）", len(Versions))
	}
	for _, v := range Versions {
		if GameVersion[v] == "" {
			t.Errorf("协议号 %d 缺游戏版本映射", v)
		}
	}
}
