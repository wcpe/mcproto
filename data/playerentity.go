package data

// PlayerEntityTypeID 由对应的实体注册表构建，查询时无需遍历。
// 旧协议单独发送玩家生成包，没有注册表编号的版本不分配虚拟 ID。
var PlayerEntityTypeID = func() map[int32]int32 {
	out := make(map[int32]int32, len(entityTypes))
	for protocol, table := range entityTypes {
		for id, entity := range table {
			if entity.Kind == EntityPlayer {
				out[protocol] = int32(id)
				break
			}
		}
	}
	return out
}()

// PlayerTypeID 查询版本玩家实体类型 id，无编号或未知版本返回 -1。
func PlayerTypeID(protocol int32) int32 {
	if id, ok := PlayerEntityTypeID[protocol]; ok {
		return id
	}
	return -1
}
