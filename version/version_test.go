package version

import (
	"testing"

	"github.com/wcpe/mcproto/data"
)

func TestSupportedAndNearest(t *testing.T) {
	if !Supported(4) || !Supported(779) {
		t.Error("边界版本必须受支持")
	}
	if Supported(46) {
		t.Error("协议空洞不得受支持")
	}
	if Nearest(764) != 764 {
		t.Error("精确命中最近版本应为自身")
	}
	if got := Nearest(-1); got != 4 {
		t.Errorf("过低版本最近应为 4, got %d", got)
	}
	if got := Nearest(100); got != 107 {
		t.Errorf("协议 100 最近应为 107, got %d", got)
	}
	if got := Nearest(9999); got != 779 {
		t.Errorf("过高版本最近应为 779, got %d", got)
	}
}

func TestLoadAllVersions(t *testing.T) {
	reg := NewRegistry()
	for _, v := range data.Versions {
		s, err := reg.Load(v)
		if err != nil {
			t.Errorf("%d 装载失败: %v", v, err)
			continue
		}
		if len(s.PacketIDs("play", "toClient")) == 0 || len(s.PacketIDs("play", "toServer")) == 0 {
			t.Errorf("%d 类型数异常", v)
		}
		// 缓存命中验证
		if s2, _ := reg.Load(v); s2 != s {
			t.Errorf("%d 缓存未命中", v)
		}
	}
	if _, err := reg.Load(46); err == nil {
		t.Error("不支持版本必须报错")
	}
}
