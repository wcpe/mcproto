package data

import "testing"

func TestEntityTypesByProtocol(t *testing.T) {
	itemTypeID := map[int32]int32{
		763: 54, 764: 54, 765: 55, 766: 58, 767: 58, 768: 69,
		769: 68, 770: 68, 771: 69, 772: 69, 773: 70, 774: 71, 775: 71, 776: 71, 777: 72, 778: 74, 779: 74,
	}
	for _, protocol := range Versions {
		expected := map[int32]string{}
		if protocol >= 393 {
			expected[PlayerTypeID(protocol)] = "player"
		}
		if protocol < 477 {
			if item, ok := LookupObject(protocol, 2); !ok || item.Name != "item" || item.Kind != EntityOther {
				t.Errorf("%d 掉落物 %+v", protocol, item)
			}
			if o, ok := LookupObject(protocol, 60); !ok || o.Name != "arrow" || o.Kind != EntityOther {
				t.Errorf("%d 箭 %+v", protocol, o)
			}
		}
		if id, ok := itemTypeID[protocol]; ok {
			expected[id] = "item"
		}
		for id, name := range expected {
			got, ok := LookupEntity(protocol, id)
			if !ok || got.Name != name || (name == "player") != (got.Kind == EntityPlayer) || name == "item" && got.Kind != EntityOther {
				t.Fatalf("%d #%d: %+v", protocol, id, got)
			}
		}
		want := map[string]EntityKind{"arrow": EntityOther, "experience_orb": EntityOther, "item_display": EntityOther, "armor_stand": EntityOther, "zombie": EntityHostile, "slime": EntityHostile, "cow": EntityMob}
		if protocol < 762 {
			delete(want, "item_display")
		}
		if protocol < 315 {
			delete(want, "experience_orb")
			delete(want, "arrow")
		}
		if protocol < 47 {
			delete(want, "armor_stand")
		}
		for id := int32(0); id < int32(len(entityTypes[protocol])); id++ {
			e, ok := LookupEntity(protocol, id)
			if !ok {
				continue
			}
			if k, hit := want[e.Name]; hit {
				if k != e.Kind {
					t.Errorf("%d: %+v", protocol, e)
				}
				delete(want, e.Name)
			}
		}
		if len(want) > 0 {
			t.Errorf("%d 缺 %v", protocol, want)
		}
	}
	for _, k := range [][2]int32{{3, 1}, {780, 0}, {763, -1}, {774, 999}} {
		if _, ok := LookupEntity(k[0], k[1]); ok {
			t.Fatal(k)
		}
	}
}

func BenchmarkLookupEntity(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = LookupEntity(763, 54)
	}
}

func TestSeparateSpawnTables(t *testing.T) {
	mob, ok := LookupEntity(47, 50)
	object, exists := LookupObject(47, 50)
	if !ok || !exists || mob.Name != "creeper" || mob.Kind != EntityHostile || object.Name != "tnt" || object.Kind != EntityOther {
		t.Fatalf("1.8 编号 50 冲突 %+v %+v", mob, object)
	}
	for _, p := range Versions {
		if p >= 477 {
			for id, e := range entityTypes[p] {
				if o, ok := LookupObject(p, int32(id)); !ok || o != e {
					t.Fatalf("%d 类型 %d 未统一", p, id)
				}
			}
		}
	}
}
