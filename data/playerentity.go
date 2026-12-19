package data

// PlayerEntityTypeID 各协议版本 minecraft:player 实体类型注册表 id。
// 1.20.2+（764+）玩家经 spawn_entity 包生成（named_entity_spawn 移除），
// 类型判别依赖此 id——数据来源 minecraft-data entities.json（MIT，
// 见 NOTICE），逐版本实查摘录。
var PlayerEntityTypeID = map[int32]int32{
	763: 122, // 1.20/1.20.1
	764: 122, // 1.20.2
	765: 124, // 1.20.3/1.20.4
	766: 128, // 1.20.5/1.20.6
	767: 128, // 1.21/1.21.1（entities 数据沿袭 1.20.5）
	768: 148, // 1.21.2/1.21.3
	769: 147, // 1.21.4
	770: 148, // 1.21.5
	771: 149, // 1.21.6
	772: 149, // 1.21.7/1.21.8
	773: 151, // 1.21.9
	774: 155, // 1.21.11
}

// PlayerTypeID 查询版本玩家实体类型 id，未知版本返回 -1。
func PlayerTypeID(protocol int32) int32 {
	if id, ok := PlayerEntityTypeID[protocol]; ok {
		return id
	}
	return -1
}
