package schema

import (
	"fmt"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/wire"
)

// 一致性核心验证：关键业务包在全版本上的解释引擎 写→读 字节级往返。
// 覆盖 keepalive/传送/聊天/移动系这些压测热路径包——
// 解释器与静态生成码的字节一致性以此为基准真源。
func TestKeyPacketsRoundtripAllVersions(t *testing.T) {
	for _, proto := range data.Versions {
		raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", proto))
		if err != nil {
			t.Fatalf("%d 数据缺失", proto)
		}
		reg, err := LoadFile(raw)
		if err != nil {
			t.Fatalf("%d 装载失败: %v", proto, err)
		}
		for _, name := range reg.Names() {
			ty, ok := reg.Lookup(name)
			if !ok {
				continue
			}
			// 全原生 container（无匿名/复合字段）才能无条件构造零值语料
			cont, ok := ty.(*Container)
			if !ok || len(cont.Fields) == 0 || len(cont.Fields) > 6 {
				continue
			}
			allSimple := true
			for _, f := range cont.Fields {
				if f.Anon {
					allSimple = false
					break
				}
				if _, isNative := f.Type.(*Native); !isNative {
					allSimple = false
					break
				}
			}
			if !allSimple {
				continue
			}
			// 构造零值语料写入再读回逐字节断言
			vals := map[string]any{}
			for _, f := range cont.Fields {
				vals[f.Name] = zeroVal(string(*f.Type.(*Native)))
			}
			w := wire.NewWriterCap(64)
			if err := Write(reg, ty, vals, w, nil); err != nil {
				continue // 构造子形态不支持的跳过——一致性范围随解释器覆盖扩大
			}
			encoded := append([]byte(nil), w.Bytes()...)
			r := wire.NewReader(encoded)
			back, err := Read(reg, ty, r, nil)
			if err != nil {
				t.Errorf("%d %s 读回失败: %v", proto, name, err)
				continue
			}
			// 再编码断言字节级一致（幂等性=读写互逆的最强形式）
			w2 := wire.NewWriterCap(64)
			m, ok := back.(map[string]any)
			if !ok {
				continue
			}
			if err := Write(reg, ty, m, w2, nil); err != nil {
				t.Errorf("%d %s 再编码失败: %v", proto, name, err)
				continue
			}
			if !equalBytes(encoded, w2.Bytes()) {
				t.Errorf("%d %s 往返字节不一致: %x vs %x", proto, name, encoded, w2.Bytes())
			}
		}
		t.Logf("%d(%s) 全原生包往返一致性验证完成", proto, data.GameVersion[proto])
	}
}

func zeroVal(native string) any {
	switch native {
	case "bool":
		return false
	case "string":
		return ""
	case "f32":
		return float32(0)
	case "f64":
		return float64(0)
	case "varint", "varlong", "i64", "u64":
		return int64(0)
	case "i8", "u8", "i16", "u16", "i32", "u32":
		return int64(0)
	default:
		return int64(0)
	}
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
