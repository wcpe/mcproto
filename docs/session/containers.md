---
slug: /session/containers
sidebar_label: 窗口与物品槽位
sidebar_position: 5
---

# 窗口与物品槽位

`VersionedConn.DecodeContainerEvent(name, body)` 解码 play 下行包体，`body` 不含包号。先检查错误，再按 `Kind` 选取字段。未知包名返回 `known=false`。已识别的包若损坏，返回 `known=true`、错误和零值事件，避免交付半个窗口。

## 服务端回写

| 包名 | 事件 | 可读取的内容 |
| --- | --- | --- |
| `open_window` | `ContainerEventOpen` | `WindowID`、`InventoryType`、统一为 JSON 的 `Title` |
| `open_horse_window` | `ContainerEventOpenHorse` | `WindowID`、原始 `SlotCount` 和坐骑 `EntityID` |
| `window_items` | `ContainerEventItems` | `StateID`、完整 `Items` 和光标 `CarriedItem` |
| `set_slot` | `ContainerEventSlot` | 窗口编号、状态编号、槽索引 `Slot` 和 `Item` |
| 旧版 `set_slot` 的窗口 −1 或新版 `set_cursor_item` | `ContainerEventCursor` | `CarriedItem`，包括清空光标 |
| 旧版 `set_slot` 的窗口 −2 或新版 `set_player_inventory` | `ContainerEventInventorySlot` | 玩家背包的 `Slot` 和 `Item` |
| `close_window` | `ContainerEventClose` | 服务端关闭的窗口编号 |

`Packet` 保留原始包名。用 `HasWindowID`、`HasStateID`、`HasSlot` 区分字段缺省和合法的零值。窗口 0 代表玩家物品栏。763–767 的光标更新在包中使用窗口 −1、槽 −1。768 起，独立的光标和玩家背包包都不含窗口编号或状态编号。

## 状态编号与点击

- 1.16.5 及以前用 `TransactionID` 和 `ClickedItem`。旧 `WindowClick` 入口沿用 `stateID` 和 `cursorItem` 参数传递这两项。服务端拒绝交易时，`HandleFrame` 按原交易号回复。`ContainerItem.Damage` 保存 1.13 之前的物品数据值。
- 1.17 已有变化槽列表，尚无状态编号。1.17.1 起才可通过 `StateFor` 获取状态。窗口编号、状态编号和交易号不可互换。1.8 至 1.13.2 的字符串菜单类型由 `LegacyType` 保存，1.7 的纯文本标题转换成 JSON 字符串。

调用方按连接和本轮打开的窗口维护状态。只在当前窗口上下文内按收包顺序使用 `next, ok := event.StateFor(activeWindowID)`。当 `ok` 为真时，保存 `next`，包括编号 0。旧版光标更新可能晚于普通槽位纠正，携带更新的状态编号。直接背包更新、其他窗口的槽位和没有状态编号的包不会推进当前窗口状态。

- 收到 `window_items` 时，替换该窗口的全部槽位。1.17.1 起还会携带光标，之前的版本要等单槽更新。只收到单槽或光标更新时，按实际字段修正。
- 点击后，服务端可能只发送预测与实际不同的槽位，也可能重新发送整个窗口。过期的状态编号可能触发全量重同步，点击仍可能生效。不能据此断定点击被拒绝，更不能直接重复发送点击。
- 插件取消点击后，服务端可能先发全量内容，再分别纠正槽位与光标。原版包里没有通用的插件取消标志。是否转移成功应核对服务端最终物品和光标状态。
- 客户端使用 `CloseContainer` 请求关窗。主动关闭时不一定收到同名下行包。窗口关闭、连接断开或[切换世界](lifecycle.md)时，丢弃本轮状态和未完成的预测，避免窗口编号复用时串用旧状态。

## 从非空槽位取出一组物品

以下示例假设刚收到完整内容、光标为空、首槽允许取出，且操作前没有新的回写。`ChangedSlots` 和 `CarriedItem` 表示点击后的客户端预测。其他点击模式需要按实际操作构造预测。

```go
package example

import (
	"errors"

	"github.com/wcpe/mcproto/session"
)

func takeFirst(v *session.VersionedConn, full session.ContainerEvent) error {
	if full.Kind != session.ContainerEventItems || !full.HasWindowID || !full.HasStateID ||
		len(full.Items) == 0 || full.Items[0].Empty() || !full.CarriedItem.Empty() {
		return errors.New("当前窗口不符合取出条件")
	}
	return v.SendContainerClick(session.ContainerClick{
		WindowID:     full.WindowID,
		StateID:      full.StateID,
		Slot:         0,
		Mode:         session.ClickNormal,
		ChangedSlots: []session.ContainerChange{{Location: 0}},
		CarriedItem:  full.Items[0],
	})
}
```

请求成功返回仅表示入队。测试对端可用 `DecodeContainerClick(body)` 读取去掉包号的上行 `window_click`，核对窗口、状态、按钮、模式、全部变化槽和光标。普通点击与拖拽都允许协议规定的特殊槽号 −999。变化列表只允许非负槽索引，最多 128 项，不得重复。

## 物品与协议差异

`ContainerItem` 零值表示空槽，使用 `Empty()` 判断。非空物品提供 `ItemID` 和 `Count`。下行内容始终携带完整物品，点击请求的表示随版本变化。

| 协议 | 物品与窗口布局 |
| --- | --- |
| 4、5 | 短整数编号、损伤值和短长度 gzip NBT。空物品和无 NBT 都使用 −1，各自占用不同字段 |
| 47–340 | 短整数编号、损伤值和可选具名 NBT |
| 393、401 | 扁平化短整数物品编号和可选具名 NBT |
| 404–763 | `present`、物品编号、单字节数量和可选的具名根 NBT。窗口标题为 JSON 字符串 |
| 764–765 | 物品 NBT 省略根名称，765 起标题使用匿名 NBT |
| 766 | 数量零为空槽，非空物品有新增和移除组件。数量用单字节表示 |
| 767 | 物品数量改为 VarInt，单槽光标和玩家背包仍使用特殊窗口编号 |
| 768–769 | 点击、关窗和窗口同步使用 VarInt 窗口编号，增加独立光标和背包更新 |
| 770 起 | 仅上行点击的变化槽和光标改为可选 `HashedSlot`，空槽编码为不存在 |

旧物品的 `NBT` 保存复合标签。写入前会检查嵌套标签和列表元素类型，非法数据不会产生部分点击请求。组件物品的 `Components` 保留当前协议中的类型名和组件值字节 `Data`，不含类型编号。`RemovedComponents` 按顺序保存移除类型。工具规则的方块集合可使用标签名或编号列表。不要把组件编码跨版本复用。

770 起，非空物品的每个新增组件都需要调用方提供 `Hash` 指针，数值为零也有效。解码点击时只能取得哈希，无法还原组件值。库不计算哈希，也不会把缺失的哈希填零。上例遇到尚未提供哈希的组件会返回 `ErrContainerHashRequired`。

## 错误与兼容范围

使用 `errors.Is` 判断错误。`ErrContainerTruncated` 表示截断，`ErrContainerTrailing` 表示尾部冗余，`ErrContainerField` 表示窗口或事务参数无效。`ErrContainerItem`、`ErrUnknownSlotComponent` 和 `ErrContainerHashRequired` 分别表示物品格式不符、组件类型未知和缺少哈希。`ErrPayloadProtocol` 表示包表或协议不匹配。

保留 `WindowClick`、`CloseWindow`、`ChangedSlot`、`ItemSlot` 和 `EmptySlot` 的原有签名。旧接口的窗口编号为 `uint8`，较大编号请使用 `SendContainerClick` 和 `CloseContainer`。回退到 v0.15.0 时，使用旧接口及 `DecodeClientbound`，自行处理特殊编号、组件和字段完整性，避免强制截断宽编号。

763（Folia 1.20.1）与 767（Paper 1.21.1）覆盖世界内真实箱子的打开、取放、过期点击、取消、重同步、重试及双向关窗。763–774 均有独立字节样本，其他版本尚未进行对应真服验收。
