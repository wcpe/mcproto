---
slug: /session/movement
sidebar_label: 移动与位置校正
sidebar_position: 8
---

# 移动与位置校正

客户端通过 `SendMovement` 上报姿态。服务端可以下发带传送编号的 `position`，也可以在协议 768 起单独下发 `player_rotation` 调整视角。两者的应答规则不同。

## 处理一次校正

每条连接独立维护一份 `PlayerPose`，按收包顺序处理。把上一帧处理后的姿态传入 `Resolve`，在同一移动锁内确认并更新姿态。下面的示例假定所有移动和分派由同一协程串行完成，初始姿态由调用方提供。

```go
package example

import "github.com/wcpe/mcproto/session"

func trackPose(v *session.VersionedConn, pose *session.PlayerPose) {
	v.OnCorrection = func(c session.PositionCorrection) error {
		next := c.Resolve(*pose, v.Protocol)
		if err := v.ConfirmPosition(c.ID, next); err != nil {
			return err
		}
		*pose = next
		return nil
	}
	v.OnRotation = func(c session.RotationCorrection) error {
		*pose = c.Resolve(*pose)
		return nil
	}
}
```

安装回调后，用 [`HandleFrame` 读循环](lifecycle.md#驱动重配置)分派 play 帧。示例替换该读循环中的校正回调。移动循环也要把自己上报的姿态写入同一份状态。断开时丢弃旧连接、回调和姿态，重连时重新初始化。不要按传送编号跨连接去重。

- 设置 `OnCorrection` 后，应用接管位置确认。每次用服务端给出的 `ID` 调用一次 `ConfirmPosition`，按顺序发出 `teleport_confirm` 和包含绝对坐标、视角的 `position_look`。两帧共用一个写队列位置，分别编码和压缩，回报的落地与水平碰撞位均为零。队列已满会返回 `ErrQueueFull`，两帧都不会入队。
- 不设置 `OnCorrection` 时，`OnTeleport` 只通知包内原始坐标，可能是相对量。库自动确认编号，不会代为推算并回报绝对姿态。仅需确认编号的自定义读循环可直接用 `ConfirmTeleport`，不要和自动确认叠加。
- `player_rotation` 没有传送编号。`OnRotation` 只更新视角，保留坐标和速度。需要回报视角时由应用调用 `SendMovement`。不设置回调时，`HandleFrame` 保持 `consumed=false`，原有自行解码逻辑可继续使用。
- 通过 [`PendingWorldChange`](lifecycle.md#在校正回调中识别上下文) 区分进入世界、重生后的首次位置同步与普通校正。单独的视角包不会消耗这个信号。发送成功只说明应答已入队，判断实际位置仍要观察服务端。

## 相对标志与角度

`PositionCorrection.Flags` 的低五位依次表示 `X`、`Y`、`Z`、`Yaw`、`Pitch`。某一位置位就把对应的原始值加到上一姿态，否则直接替换。角度单位为度。

例如上一姿态为 `(-12.5, 65.25, -31.5, 135, -20)`，收到 `(-0.75, 70, 4.25, 37.5, -5)` 和 `0x1d`，只有高度使用绝对值，结果为 `(-13.25, 70, -27.25, 172.5, -25)`。

| 协议 | 位置包 | 速度和视角 |
| --- | --- | --- |
| 763–767 | 坐标、角度、一字节标志、传送编号 | 相对坐标保留同轴速度，绝对坐标清零同轴速度。保留解析后的俯仰值 |
| 768–772 | 编号、坐标、速度、角度、四字节标志 | `0x20`、`0x40`、`0x80` 分别控制三轴速度相加。`0x100` 先按视角差旋转旧速度。俯仰限制在正负 90 度。独立视角包使用绝对角度 |
| 773–774 | 位置包沿用上一行 | 独立视角包在每个角度后分别携带 `relativeYaw`、`relativePitch`，两轴可独立切换 |

## 上报移动

`SendMovement(pose, position, look, ground, collision)` 的 `position` 和 `look` 决定字段组合。四种包均包含地面状态。763–767 使用一个布尔值，忽略 `collision`。768 起最低位为落地，次低位为水平碰撞。

| `position` | `look` | 上行包 | 763 包号 | 767 包号 |
| --- | --- | --- | --- | --- |
| true | false | `position` | `14` | `1a` |
| true | true | `position_look` | `15` | `1b` |
| false | true | `look` | `16` | `1c` |
| false | false | `flying` | `17` | `1d` |

表中包号均为十六进制。763、767 的下行位置包分别为 `3c`、`40`，上行传送确认均为 `00`。实际包号由当前协议的注册表查询。

## 兼容与验证范围

- 763（Folia 1.20.1）和 767（Paper 1.21.1）覆盖服务端传送、确认编号、绝对姿态回报及后续移动的实际位置。其余协议覆盖独立字节样本，未在对应版本的真实服务器上验证。
- `OnRotation` 与 `RotationCorrection` 属于开发中的接口。回退到 v0.15.0 时，移除这段回调并由应用继续处理未消费的视角包。该版本也没有 `PendingWorldChange`。
- 绑定了协议号的注册表必须和连接匹配。`SendMovement` 只检查本次实际发送的坐标和角度，`ConfirmPosition` 在入队前检查整个上报姿态。校正包内含非有限数值时，已接管该包的会话会返回错误，跳过回调和自动确认。遇到错误应先停止本轮移动，避免继续使用失效的姿态。
