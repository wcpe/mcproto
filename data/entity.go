package data

// EntityKind 为原版实体的静态类别，未知类型和非生物不会被当成战斗目标。
type EntityKind uint8

const (
	// EntityOther 含掉落物、展示实体、弹射物等非自动战斗目标。
	EntityOther EntityKind = iota
	// EntityPlayer 表示玩家。
	EntityPlayer
	// EntityMob 表示被动或中立生物。
	EntityMob
	// EntityHostile 表示怪物类别，不表示当前仇恨状态。
	EntityHostile
)

// EntityType 记录当前协议号的原版实体名与类别。
type EntityType struct {
	Name string
	Kind EntityKind
}

// LookupEntity 在指定协议号的注册表中按类型编号查询，越界或未收录时返回 false。
func LookupEntity(protocol, id int32) (EntityType, bool) {
	return lookupEntity(entityTypes[protocol], id)
}

// LookupObject 查询 spawn_entity 的类型。1.14 之前它和 spawn_entity_living 使用不同编号。
func LookupObject(protocol, id int32) (EntityType, bool) {
	if types, ok := objectTypes[protocol]; ok {
		return lookupEntity(types, id)
	}
	return LookupEntity(protocol, id)
}

func lookupEntity(types []EntityType, id int32) (EntityType, bool) {
	if id < 0 || id >= int32(len(types)) {
		return EntityType{}, false
	}
	e := types[id]
	return e, e.Name != ""
}
