package data

import "testing"

func TestEntityTypesByProtocol(t *testing.T) {
	for i, protocol := range Versions {
		for id, name := range map[int32]string{PlayerTypeID(protocol): "player", []int32{54, 54, 55, 58, 58, 69, 68, 68, 69, 69, 70, 71}[i]: "item"} {
			got, ok := LookupEntity(protocol, id)
			if !ok || got.Name != name || (name == "player") != (got.Kind == EntityPlayer) || name == "item" && got.Kind != EntityOther {
				t.Fatalf("%d #%d: %+v", protocol, id, got)
			}
		}
		want := map[string]EntityKind{"arrow": EntityOther, "experience_orb": EntityOther, "item_display": EntityOther, "armor_stand": EntityOther, "zombie": EntityHostile, "slime": EntityHostile, "cow": EntityMob}
		for id := int32(0); id <= PlayerTypeID(protocol)+1; id++ {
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
	for _, k := range [][2]int32{{762, 1}, {775, 0}, {763, -1}, {774, 999}} {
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
