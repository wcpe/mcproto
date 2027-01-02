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

- 设置 `OnCorrection` 后，应用接管位置确认。通过 `Resolve` 得到绝对姿态，再调用一次 `ConfirmPosition`。1.7 和 1.8 没有传送编号，只回报移动。协议 107 至 776 按顺序发送 `teleport_confirm` 和 `position_look`。这两帧共用一个写队列位置，满队列时同时失败。协议 777 起，确认本身包含坐标和视角。收到游戏阶段的 `login` 后，首次位置确认前会先发送不含坐标和视角的 `flying` 状态帧，使服务端在首个玩家 tick 之前也能用出生点校验位移。自动补发时两帧共用一个写队列位置。如果调用方已在本轮同步状态，则不再补发。后续普通校正只发带姿态的确认。
- 未设置 `OnCorrection` 时，`OnTeleport` 只通知包内坐标。协议 107 至 776 自动确认编号。777 起自动处理绝对姿态，遇到相对校正必须由应用基于旧姿态解析后确认。仅确认编号的 `ConfirmTeleport` 不适用于这种格式。
- `player_rotation` 没有传送编号。`OnRotation` 只更新视角，保留坐标和速度。需要回报视角时由应用调用 `SendMovement`。不设置回调时，`HandleFrame` 保持 `consumed=false`，原有自行解码逻辑可继续使用。
- 通过 [`PendingWorldChange`](lifecycle.md#在校正回调中识别上下文) 区分进入世界、重生后的首次位置同步与普通校正。单独的视角包不会消耗这个信号。发送成功只说明应答已入队，判断实际位置仍要观察服务端。

## 相对标志与角度

`PositionCorrection.Flags` 的低五位依次表示 `X`、`Y`、`Z`、`Yaw`、`Pitch`。某一位置位就把对应的原始值加到上一姿态，否则直接替换。角度单位为度。

例如上一姿态为 `(-12.5, 65.25, -31.5, 135, -20)`，收到 `(-0.75, 70, 4.25, 37.5, -5)` 和 `0x1d`，只有高度使用绝对值，结果为 `(-13.25, 70, -27.25, 172.5, -25)`。

| 协议 | 位置包 | 速度和视角 |
| --- | --- | --- |
| 4、5、47 | 坐标、角度，无传送编号 | 1.7 处理眼高与脚底坐标的差异，1.8 处理相对标志 |
| 107–767 | 坐标、角度、相对标志和传送编号 | 按具体版本解码附加字段。相对坐标保留同轴速度，绝对坐标清零同轴速度 |
| 768–772 | 编号、坐标、速度、角度、四字节标志 | `0x20`、`0x40`、`0x80` 分别控制三轴速度相加。`0x100` 先按视角差旋转旧速度。俯仰限制在正负 90 度。独立视角包使用绝对角度 |
| 773–776 | 位置包沿用上一行 | 独立视角包在每个角度后分别携带 `relativeYaw`、`relativePitch`，两轴可独立切换 |
| 777 起 | 位置校正与带姿态的确认 | 先解析相对坐标和视角。确认必须携带绝对姿态 |

## 上报移动

`SendMovement(pose, position, look, ground, collision)` 的 `position` 和 `look` 决定字段组合。四种包均包含地面状态。767 及以前使用一个布尔值，忽略 `collision`。768 起最低位为落地，次低位为水平碰撞。

| `position` | `look` | 上行包 | 763 包号 | 767 包号 |
| --- | --- | --- | --- | --- |
| true | false | `position` | `14` | `1a` |
| true | true | `position_look` | `15` | `1b` |
| false | true | `look` | `16` | `1c` |
| false | false | `flying` | `17` | `1d` |

表中包号均为十六进制。763、767 的下行位置包分别为 `3c`、`40`，上行传送确认均为 `00`。实际包号由当前协议的注册表查询。

## 兼容与验证范围

- 763（Folia 1.20.1）和 767（Paper 1.21.1）覆盖服务端传送、确认编号、绝对姿态回报及后续移动。原版服的登录移动矩阵与上述插件场景分别验收。
- `OnRotation` 与 `RotationCorrection` 在 v0.16.0 可用。回退到 v0.15.0 时，移除这段回调并由应用继续处理未消费的视角包。该版本也没有 `PendingWorldChange`。
- 绑定了协议号的注册表必须和连接匹配。`SendMovement` 只检查本次实际发送的坐标和角度，`ConfirmPosition` 在入队前检查整个上报姿态。校正包内含非有限数值时，已接管该包的会话会返回错误，跳过回调和自动确认。遇到错误应先停止本轮移动，避免继续使用失效的姿态。
