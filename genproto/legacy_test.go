package genproto_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/genproto"
	"github.com/wcpe/mcproto/genproto/p4"
	"github.com/wcpe/mcproto/genproto/p5"
	"github.com/wcpe/mcproto/genproto/p763"
	"github.com/wcpe/mcproto/genproto/p779"
	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/version"
)

// 在 Java 8 上调用原版服 1.7.2 的 gh.b(ep)、fw.b(ep) 与 1.7.10 的 gq.b(et)、gf.b(et)。
// 两版均以 count=42 的复合标签写出这些包体。gzip 实现可产生不同的压缩字节，
// 因此解码对照原版样本，重新编码则逐字节比较生成码和解释器。
func TestVanillaCompressedTagFixtures(t *testing.T) {
	versions := version.NewRegistry()
	for _, p := range []int32{4, 5} {
		reg, err := versions.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		for name, sample := range map[string]string{
			"set_slot":         "020024011401000700241f8b0800000000000000e362606066604dce2fcd2b616060d062000040eb7ead10000000",
			"tile_entity_data": "fffffffd0040000000090100241f8b0800000000000000e362606066604dce2fcd2b616060d062000040eb7ead10000000",
		} {
			body, err := hex.DecodeString(sample)
			if err != nil {
				t.Fatal(err)
			}
			codec, ok := genproto.Lookup(p, "toClient", name)
			if !ok {
				t.Fatalf("%d %s 缺少编解码器", p, name)
			}
			obj := codec.New()
			r := wire.NewReader(body)
			codec.Decode(r, obj)
			if r.Err() != nil || r.Remaining() != 0 {
				t.Fatalf("%d %s 生成码未完整解码: %v", p, name, r.Err())
			}
			checkItem := func(window int8, slot int16, item genproto.LegacySlot) {
				if window != 2 || slot != 36 || item.BlockID != 276 || item.Count != 1 || item.Damage != 7 || item.NBT["count"] != int32(42) {
					t.Fatalf("%d 旧版物品错误 %+v", p, item)
				}
			}
			checkTile := func(pos genproto.LegacyPosition, action byte, tag map[string]any) {
				if pos != (genproto.LegacyPosition{X: -3, Y: 64, Z: 9}) || action != 1 || tag["count"] != int32(42) {
					t.Fatalf("%d 方块实体错误 %+v", p, pos)
				}
			}
			switch v := obj.(type) {
			case *p4.S2CSetSlotStatic:
				checkItem(v.WindowId, v.Slot, v.Item)
			case *p5.S2CSetSlotStatic:
				checkItem(v.WindowId, v.Slot, v.Item)
			case *p4.S2CTileEntityDataStatic:
				checkTile(v.Location, v.Action, v.NbtData)
			case *p5.S2CTileEntityDataStatic:
				checkTile(v.Location, v.Action, v.NbtData)
			default:
				t.Fatalf("%d %s 类型错误 %T", p, name, v)
			}
			ty, _ := reg.PacketType("play", "toClient", name)
			reader := wire.NewReader(body)
			fields, err := schema.Read(reg, ty, reader, nil)
			if err != nil || reader.Remaining() != 0 {
				t.Fatalf("%d %s 解释器读取失败 %v", p, name, err)
			}
			encoded, want := wire.NewWriter(), wire.NewWriter()
			codec.Encode(encoded, obj)
			if err := schema.Write(reg, ty, fields, want, nil); err != nil || encoded.Err() != nil || !bytes.Equal(encoded.Bytes(), want.Bytes()) {
				t.Fatalf("%d %s 编码不一致 %v %v", p, name, err, encoded.Err())
			}
			for n := 0; n < len(body); n++ {
				r := wire.NewReader(body[:n])
				codec.Decode(r, codec.New())
				if r.Err() == nil {
					t.Fatalf("%d %s 接受长度 %d 的截断包", p, name, n)
				}
			}
		}
	}
}

func TestGeneratedCountsTypesAndReuse(t *testing.T) {
	var out p4.S2CEntityDestroy
	for _, b := range [][]byte{{255}, {2, 0, 0, 0, 1}} {
		r := wire.NewReader(b)
		p4.DecodeS2CEntityDestroy(r, &out)
		if r.Err() == nil || out.EntityIds != nil {
			t.Fatal("无效计数仍分配了实体数组")
		}
	}
	var option p763.S2CSelectAdvancementTab
	p763.DecodeS2CSelectAdvancementTab(wire.NewReader([]byte{1, 1, 'x'}), &option)
	if option.Id == nil || *option.Id != "x" {
		t.Fatal("缺少初始标签")
	}
	p763.DecodeS2CSelectAdvancementTab(wire.NewReader([]byte{0}), &option)
	if option.Id != nil {
		t.Fatal("沿用了上一包的标签")
	}
	w := wire.NewWriter()
	codec, _ := genproto.Lookup(4, "toClient", "set_slot")
	codec.Encode(w, &p5.S2CSetSlotStatic{})
	if !errors.Is(w.Err(), wire.ErrPacketType) || w.Bytes() != nil {
		t.Fatal("跨版本参数没有被拒绝")
	}
	w.Reset()
	p4.EncodeS2CEntityDestroy(w, &p4.S2CEntityDestroy{EntityIds: make([]int32, 128)})
	if !errors.Is(w.Err(), wire.ErrInvalidCount) {
		t.Fatal("计数溢出未拒绝")
	}
}

func TestRegistryContainsEveryImportedProtocol(t *testing.T) {
	for _, spec := range data.ImportedVersionManifest() {
		if _, ok := genproto.Lookup(spec.Protocol, "toClient", "keep_alive"); !ok {
			t.Fatalf("%d 未注册", spec.Protocol)
		}
	}
}

func TestLegacyStaticDoesNotNarrowPublicFields(t *testing.T) {
	// 原版占位结构仍允许调用方保留独立的外部表示。
	previous := p4.S2CBed{Location: map[string]any{"y": 12}}
	if previous.Location == nil {
		t.Fatal("旧版字段不可用")
	}
	for _, y := range []int16{-1, 256} {
		w := wire.NewWriter()
		p4.EncodeS2CBedStatic(w, &p4.S2CBedStatic{Location: genproto.LegacyPosition{Y: y}})
		if !errors.Is(w.Err(), wire.ErrFieldRange) || w.Bytes() != nil {
			t.Fatal("非法的旧版纵坐标被截断")
		}
	}
}

func TestTypedSendRejectsMismatchedPacketBeforeQueueing(t *testing.T) {
	v := session.NewVersionedConn(nil, nil, 4)
	if err := v.SendPlayTyped("keep_alive", nil); !errors.Is(err, wire.ErrPacketType) {
		t.Fatalf("包类型错误未传回调用方 %v", err)
	}
}

func TestCompressedNBTAbsentAndEmpty(t *testing.T) {
	var absent map[string]any
	for _, p := range []int32{4, 5} {
		reg, err := version.NewRegistry().Load(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range []map[string]any{absent, {}} {
			body, err := schema.Encode(reg, schema.Native("compressedNbt"), tag)
			if err != nil {
				t.Fatal(err)
			}
			w := wire.NewWriter()
			genproto.WriteLegacyNBT(w, tag)
			if w.Err() != nil || !bytes.Equal(w.Bytes(), body) {
				t.Errorf("%d 静态与解释器对空标签的处理不同", p)
			}
			if tag == nil {
				if !bytes.Equal(body, []byte{0xff, 0xff}) {
					t.Errorf("%d 缺失标签必须使用短整数 -1", p)
				}
			} else {
				decoded, err := schema.Decode(reg, schema.Native("compressedNbt"), body)
				m, ok := decoded.(map[string]any)
				if err != nil || !ok || m == nil || len(m) != 0 {
					t.Errorf("%d 空复合标签必须保留", p)
				}
			}
		}
	}
}

func TestStringEncodingBounds(t *testing.T) {
	reg, err := version.NewRegistry().Load(779)
	if err != nil {
		t.Fatal(err)
	}
	valid := strings.Repeat("😀", 16383) + "x"
	for _, tc := range []struct {
		name, text string
		want       error
	}{
		{"limit", valid, nil}, {"extra", valid + "x", wire.ErrStringTooLong}, {"invalid", "\xff", wire.ErrInvalidUTF8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wire.NewWriter()
			p779.EncodeC2SNameItem(w, &p779.C2SNameItem{Name: tc.text})
			if !errors.Is(w.Err(), tc.want) || tc.want != nil && w.Bytes() != nil {
				t.Errorf("生成包错误 %v", w.Err())
			}
			for _, ty := range []schema.Type{schema.Native("string"), schema.Native("pstring"), &schema.Pstring{}} {
				raw, err := schema.Encode(reg, ty, tc.text)
				if !errors.Is(err, tc.want) || tc.want != nil && raw != nil {
					t.Errorf("解释器错误 %v", err)
				}
				if tc.want == nil {
					r := wire.NewReader(raw)
					if r.VarInt() != 65533 || r.Remaining() != 65533 || !bytes.Equal(r.Rest(), []byte(tc.text)) || !bytes.Equal(raw, w.Bytes()) {
						t.Fatal("有效边界字符串未按实际字节数编码")
					}
				}
			}
		})
	}
}
