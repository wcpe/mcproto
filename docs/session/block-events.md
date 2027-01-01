---
slug: /session/block-events
sidebar_label: 方块变化与挖掘确认
sidebar_position: 6
---

# 方块变化与挖掘确认

协议层提供服务端方块更新和挖掘序列确认的严格解码。它不维护世界缓存，也不把 `Dig`、`PlaceBlock` 或 `UseItem` 写入队列视为业务成功。

## 解码服务端事实

`VersionedConn.DecodeBlockEvent(name, body)` 接收去掉包号的 play 包体。

| 包名 | 事件 | 内容 |
| --- | --- | --- |
| `block_change` | `BlockEventChange` | 单个世界坐标和 StateID |
| `multi_block_change` | `BlockEventMultiChange` | 批量世界坐标和 StateID |
| `acknowledge_player_digging` | `BlockEventDigAcknowledged` | 1.14.4 至 1.18.2 返回位置、方块状态和 `LegacyAck`，1.19 起返回 `SequenceID` |

1.7 的单方块 ID 和元数据合并为状态值。批量记录按各版本的区块或区段偏移还原世界坐标。正负区块和负坐标都保留。截断包、无效记录和尾部多余字节会返回错误。无关包返回 `known=false`。

## 发送操作

- `Dig` 发送开始、取消和完成状态，并携带方块坐标、方块面和 sequence。
- `PlaceBlock` 发送主手、目标方块、方块面、命中点、实体内部标记和 sequence。768 起额外字段由 schema 处理。
- `UseItem` 发送手和 sequence，767 起同时带视角。

服务端可能拒绝请求、发送 acknowledge、回滚目标方块或发送相邻方块更新。调用方应同时观察 `BlockEvent` 和真实服务端状态。协议层不判断权限、物品消耗、挖掘完成或放置成功。

## 验收范围

763、767、770 和 774 有独立字节回归，覆盖正负坐标、区块边界、批量状态和序列确认。Paper/Folia 真实服务端验收必须由外部 harness 根据 `BlockPlaceEvent`、`BlockBreakEvent` 和最终方块状态判定。
