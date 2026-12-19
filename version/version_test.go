package version

import "testing"

func TestSupportedAndNearest(t *testing.T) {
	if !Supported(763) || !Supported(774) {
		t.Error("边界版本必须受支持")
	}
	if Supported(47) {
		t.Error("远古版本不得受支持")
	}
	if Nearest(764) != 764 {
		t.Error("精确命中最近版本应为自身")
	}
	if got := Nearest(100); got != 763 {
		t.Errorf("过低版本最近应为 763, got %d", got)
	}
	if got := Nearest(9999); got != 774 {
		t.Errorf("过高版本最近应为 774, got %d", got)
	}
}

func TestLoadAllVersions(t *testing.T) {
	reg := NewRegistry()
	for _, v := range []int32{763, 767, 774} {
		s, err := reg.Load(v)
		if err != nil {
			t.Errorf("%d 装载失败: %v", v, err)
			continue
		}
		if len(s.Names()) < 200 {
			t.Errorf("%d 类型数异常", v)
		}
		// 缓存命中验证
		if s2, _ := reg.Load(v); s2 != s {
			t.Errorf("%d 缓存未命中", v)
		}
	}
	if _, err := reg.Load(47); err == nil {
		t.Error("不支持版本必须报错")
	}
}
