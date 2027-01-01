---
slug: /session/entities
sidebar_label: 实体事件与交互
sidebar_position: 7
---

# 实体事件与交互

`VersionedConn.DecodeEntityEvent(name, body)` 接收 play 下行包名和去掉包号的包体，返回 `(EntityEvent, known, error)`。用 `Kind` 区分事件，用 `Packet` 区分同一事件的不同包布局。不要靠字段是否为零判断它是否存在。

- 不属于本接口的包返回 `known=false`，可交给其他处理器。
- 已识别的包遇到版本不符、截断、多余字节或无法解码的字段时返回 `known=true` 和错误。失败时不提供部分事件。
- 调用方维护每条连接的实体索引。处理[世界切换或断线](lifecycle.md)时，清除失效的实体引用和待处理交互。

## 身份与跟踪范围

| 下行包 | 事件 | 解读 |
| --- | --- | --- |
| `spawn_entity` | `EntityEventSpawn` | `EntityID`、`UUID`、`EntityType`、位置、角度、速度、`ObjectData`。按当前协议调用 `data.LookupEntity` 查询类型 |
| `named_entity_spawn` | `EntityEventSpawn` | 763 的玩家生成包有玩家 UUID，没有类型编号 |
| `spawn_entity_experience_orb` | `EntityEventSpawn` | 763–769 的专用经验球包提供 `Count` 和坐标，没有 UUID |
| `entity_destroy` | `EntityEventDestroy` | `EntityIDs` 按包内顺序列出停止跟踪的实体编号 |
| `player_remove` | `EntityEventPlayerRemove` | `Players` 列出从玩家列表移除的 UUID，不能用它删除世界实体 |

同类实体可以同时存在，必须按实体编号区分。隐藏实体、离开可见范围和实际删除都可能产生 `entity_destroy`。随后服务端可以重新发送同一实体，也可以给新实体复用旧编号。每次收到生成包都应重新建立记录，避免继承旧目标的元数据或待发送动作。

以下示例只在完整解码移除列表后调用 `drop`。传入的 `body` 已去掉包号。

```go
package example

import "github.com/wcpe/mcproto/session"

func stopTracking(v *session.VersionedConn, name string, body []byte, drop func(int32)) error {
	event, known, err := v.DecodeEntityEvent(name, body)
	if err != nil {
		return err
	}
	if known && event.Kind == session.EntityEventDestroy {
		for _, id := range event.EntityIDs {
			drop(id)
		}
	}
	return nil
}
```

## 坐标与朝向

| 下行包 | 位置与角度 |
| --- | --- |
| `rel_entity_move` | 旧版 1/32 方块偏移转换成 1/4096 单位。`DeltaBlocks()` 返回方块距离。26.3 起，分步偏移还保存在 `RelativeSteps`，该方法会汇总全部步长 |
| `entity_move_look` | 相对位移和绝对 `Yaw/Pitch` |
| `entity_look`、`entity_head_rotation` | 身体朝向和头部 `HeadYaw` 单独更新 |
| `entity_teleport` | 763–767 提供绝对坐标和字节角度。768 起另带速度、浮点角度与 `Flags`，保留包中的相对量 |
| `sync_entity_position` | 768 起提供绝对位置、速度和浮点角度，无相对标志 |

`Yaw`、`Pitch` 和 `HeadYaw` 的单位为度。字节角度按带符号值乘以 `360/256`。例如 `0xc0` 对应 −90 度。`Velocity` 的单位为方块每 tick。通用生成包在 763–772 使用三个有符号短整数除以 8000，773 起使用量化向量。

传送标志的低五位依次表示 X、Y、Z、偏航和俯仰是否相对，接下来三位对应速度分量，`0x100` 表示旋转旧速度。`OnGround` 只在相应包包含该字段时有效。实体传送不带本地玩家的传送编号，无需调用 `ConfirmTeleport`。

1.17 使用 `destroy_entity` 移除单个编号。其他协议的 `entity_destroy` 使用列表，统一通过 `EntityIDs` 读取。26.3 起绝对同步可以包含 `PositionSteps` 和时间偏移，事件的最终坐标为最后一步。旧版有单独的 `spawn_entity_living`，物体和生物编号可能属于不同空间。

## 元数据与异常输入

`EntityEvent.Metadata` 按顺序保留 `Index`、序列化类型名 `Type` 和按当前协议解出的 `Value`。索引的业务含义依赖实体类型，更新只影响包内列出的字段。

- 遇到陌生索引，已知的序列化类型仍然可以安全读取。例如索引 254 的 `byte` 值可以是 −1。
- 可选文本组件可以缺省。必填或声明存在的组件可以包含空字符串，但不能用 JSON `null` 或 NBT 结束标签代替。
- 遇到未知序列化类型，库无法确定值的字节长度。用 `errors.Is(err, session.ErrUnknownEntityMetadataType)` 识别此错误，丢弃整包。不要把值中的 `0xff` 当成下一条目的终止标志。

## 请求与服务端反馈

`Attack`、`Interact` 和 `InteractAt` 发送 `use_entity`。攻击没有手字段。交互使用主手 0 或副手 1，定点交互的三个有限浮点数以目标实体为原点。返回成功只表示本地入队。服务端可能因距离、目标消失或插件取消而拒绝请求。

| 下行包 | 能确认的内容 |
| --- | --- |
| `entity_status` | `Status` 是与实体类型相关的状态字节。此包的实体编号是定长整数 |
| `hurt_animation` | 受击动画及浮点角度，不能单独证明扣血或击杀 |
| `damage_event` | 受伤实体、`SourceTypeID`、来源和可选位置。`SourceCauseID` 与 `SourceDirectID` 已从线上值减一，−1 表示缺失。包内没有实际伤害量 |
| `death_combat_event` | `PlayerID` 与 `DeathMessage`。旧版 JSON 和 765 起的 NBT 组件统一以 JSON 提供，不能据此推断任意目标已被击杀 |
| `update_health` | 本地玩家的 `Health`、`Food` 与 `FoodSaturation`，不代表目标实体的生命值 |

交互包与下行事件没有通用的一一对应编号。判断攻击是否生效，应独立核对服务端事件、目标身份和前后血量。判断剪毛等交互是否生效，还需检查取消状态和目标实际变化。

## 兼容与验证范围

- 763（Folia 1.20.1）和 767（Paper 1.21.1）覆盖实际生成、移动、传送、攻击、交互取消与放行、隐藏与恢复、移除及重新生成。编号复用、陌生索引和双编号移除另用服务端插件构造的虚拟实体包对照。
- 1.7 的定点坐标、1.17 的单实体移除、历史元数据和 26.x 的分步位置有独立字节样本。原版服攻击与可见性检查不替代插件取消或代理切换测试。
- v0.16.0 提供 `DecodeEntityEvent`。回退到 v0.15.0 时可通过 `DecodeClientbound` 按包名读取字段并自行处理。
