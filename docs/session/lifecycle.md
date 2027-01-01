---
slug: /session/lifecycle
sidebar_label: 登录、重生与切服
sidebar_position: 4
---

# 登录、重生与切服

本页示例使用 v0.16.0 提供的接口。v0.15.0 尚无 `PendingWorldChange`，运行示例时需要固定到包含该方法的修订。旧版本接入方式见[代理与兼容边界](#代理与兼容边界)。

`PerformHandshakeAndLogin` 返回成功表示登录通过。`Conn.State()` 表示当前协议阶段。进入 `StatePlay` 后还要分别观察游戏阶段的 `login`、`respawn` 和位置校正，不能把登录成功直接算作进入世界。

## 何时可以发送游戏包

| 环节 | 763（1.20.1） | 767（1.21.1） |
| --- | --- | --- |
| 登录成功 | 直接进入 play | 先发送登录确认 `03`，进入 configuration |
| 初次客户端设置 | 收到游戏阶段 `login` 后发送 `08` | 配置开始时发送 `00` |
| 配置结束 | 没有该阶段 | 收到 `03`，在配置阶段回 `03`，再进入 play |
| 游戏阶段进入世界 | `28` | `2b` |
| 服务端重生 | `41` | `47` |
| 位置校正 | `3c` | `40` |
| 使用 `ConfirmPosition` | 先发 `00` 确认传送编号，再发 `15` 回报坐标和视角 | 先发 `00`，再发 `1b` |
| 重配置 | 无此流程 | 收到 `69` 后暂停游戏操作，发 `0c` 确认，重新设置并完成配置 |

表内包号为十六进制。同号的登录确认与配置结束确认分别属于两个阶段，两次都必须完成。764 起引入 configuration，764 和 765 的配置结束确认使用 `02`。其余版本以及每阶段的插件频道规则见[插件消息与频道](plugin-messages.md)。

登录拒绝、配置中断、服务端踢出和读到 EOF 时，停止当前连接的处理，释放等待者并调用 `Close`。读超时后是否继续由调用方的超时策略决定。出错后不要继续分发当前批次的剩余数据。

## 在校正回调中识别上下文

对通过会话登录入口绑定的连接，`VersionedConn.HandleFrame` 核对阶段并检查世界切换包的完整性。`login` 和 `respawn` 继续返回 `consumed=false`，上层可解码实体编号、维度等业务状态。`Conn.PendingWorldChange()` 返回本轮 play 内最近一个尚未配对的信号。

| 返回值 | 能确认的事实 |
| --- | --- |
| `WorldChangeLogin` | 收到了游戏阶段 `login`（Join Game），与登录阶段的成功应答不同 |
| `WorldChangeRespawn` | 收到了 `respawn`，可能来自死亡重生、换维度或代理转服 |
| `WorldChangeNone` | 没有待配对信号。可能是普通传送，也可能是未发送世界切换包的服务端直接下发位置 |

在同步的 `OnCorrection` 或 `OnTeleport` 内读取信号。处理成功后清除本次信号，截断的校正和失败的回调不会消耗它。连续多个世界包只保留最近一个，旧回调迟到时不会清掉新一轮的信号。进入重配置或关闭连接会清空待配对状态。

768 起，`player_rotation` 可以单独调整视角。它没有传送编号，也不会清除待配对信号。相对标志、连续传送与 `OnRotation` 的接入方式见[移动与位置校正](movement.md)。

`Respawn()` 发送客户端重生请求，不能代替服务端的 `respawn` 包。一次位置确认只说明本地已把应答排入队列。判断玩家是否重新存活、到达目标后端或可以执行动作，还要核对上层状态和服务端观测。

## 驱动重配置

先按照[本机会话示例](README.md)完成登录和初始配置。下面的示例由一个读循环串行分发游戏包。它接管 `OnCorrection`，由回调调用一次 `ConfirmPosition`。不设置该回调时，库保留旧版的 `OnTeleport` 通知和自动传送确认，调用方无需重复确认。

```go
package example

import "github.com/wcpe/mcproto/session"

func readWorld(v *session.VersionedConn, hooks *session.ConfigHooks,
    observe func(session.WorldChange, session.PlayerPose)) error {
    var pose session.PlayerPose
    v.OnCorrection = func(c session.PositionCorrection) error {
        change := v.PendingWorldChange()
        next := c.Resolve(pose, v.Protocol)
        if err := v.ConfirmPosition(c.ID, next); err != nil {
            return err
        }
        pose = next
        observe(change, pose)
        return nil
    }
    buf := make([]byte, 65536)
    for {
        frames, err := v.ReadPayload(buf)
        if err != nil {
            return err
        }
        for i, frame := range frames {
            name, consumed, err := v.HandleFrame(frame)
            if err != nil {
                return err
            }
            if consumed {
                continue
            }
            if name == "login" && v.Protocol < 764 {
                if err := v.SendClientInformation(4); err != nil {
                    return err
                }
            }
            if name == "start_configuration" {
                if err := v.SendPlay("configuration_acknowledged", nil); err != nil {
                    return err
                }
                if err := v.SendClientInformation(4); err != nil {
                    return err
                }
                v.PushbackFrames(frames[i+1:])
                if err := session.TraverseConfiguration(v.Conn, v.Reg, v.Protocol, hooks); err != nil {
                    return err
                }
                break
            }
        }
    }
}
```

`start_configuration` 后同批次的剩余数据要交还给配置循环。`TraverseConfiguration` 会把配置结束后的同批游戏包交还给下一次 `ReadPayload`。不要再次遍历已交还的帧。配置完成后按需重新声明插件频道，等待新世界数据，再恢复需要位置的动作。

## 代理与兼容边界

- 代理可以复用一条客户端 TCP 连接。763 上可能出现第二个游戏阶段 `login`，紧接着是 `respawn` 和位置。767 上也可能先重新配置，再出现相同的世界切换序列。两种情况都不必再次执行握手。后端身份和切服原因需要代理或服务端提供。
- 协议库不分配 Bot 连接代次或出生轮次。应用应按连接隔离任务，处理世界包时撤销旧动作，将位置确认与实际出生条件分开。重配置完成本身不会合成位置事件。
- 使用 `PerformHandshakeAndLogin` 的连接会在游戏分发和语义发送时核对阶段。阶段不符可用 `errors.Is(err, session.ErrPayloadPhase)` 识别。并发发送方需处理切换时的拒绝，不能只依赖发送前的状态快照。`Conn.Send` 保留原始字节入口。未经过会话握手的裸连接没有完整阶段信息，旧版非插件消息用法继续兼容。
- 旧版 `PlayHandler` 只处理配置的心跳和传送包号。需要世界切换信号时请用 `VersionedConn.HandleFrame`。回退至 v0.15.0 时，移除 `PendingWorldChange` 及相关常量的引用，由调用方自行记录未消费的世界包并维护阶段边界。
- 协议 763 和 767 已对照直连重生及 BungeeCord 切换后端。764 至 766、768 至 774 有固定字节的离线顺序回归，未逐一验证真实服务器。不同代理和插件可能改变包序。
