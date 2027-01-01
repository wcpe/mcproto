---
slug: /session/plugin-messages
sidebar_label: 插件消息与频道
sidebar_position: 3
---

# 插件消息与频道

1.13 以前的 play 频道为旧式名称，允许大写和竖线，长度至多 20 个 UTF-16 码元。声明与注销分别使用 `REGISTER`、`UNREGISTER`。1.7 的负载还包含短整数长度，接收时必须与剩余字节数相同。1.13 起使用命名空间频道。

登录插件询问、配置协商和游戏通信使用不同的包表。按[会话示例](README.md)建立连接，调用 `PerformHandshakeAndLogin`，再调用 `TraverseConfiguration`。763 及以前会跳过配置。`Conn.State()` 可用于显示当前阶段，实际写入以发送函数的返回值为准。

## 方向与应答

下行指服务端发给客户端，上行指客户端发给服务端。上限按数据本身的字节数计算，不含包号、频道、关联编号、布尔标志及帧头。表中使用原版 Java 版的通用自定义负载上限。特定频道还可能有自己的格式或更小的限制。

| 阶段 | 下行 | 上行 | 关联和应答 |
| --- | --- | --- | --- |
| login | `login_plugin_request`，1,048,576 字节 | `login_plugin_response`，1,048,576 字节 | 每个有效询问应答一次。沿用请求的 VarInt 编号，只在接受时附数据。无处理器或返回 `false` 时明确拒绝 |
| configuration | `custom_payload`，1,048,576 字节 | `custom_payload`，32,767 字节 | 764 起可用。没有通用关联编号。`OnStart` 可主动发送，`OnPayload` 返回 `true` 会在同一频道应答，返回 `false` 仅结束本次处理 |
| play | `custom_payload`，1,048,576 字节 | `custom_payload`，32,767 字节 | 没有通用关联编号或自动应答。`OnCustomPayload` 的返回值只指示是否已消费。当前轮次可用 `SendCustomPayload` 发送 |

## 结构化插件字段

插件频道的业务字段由上层约定。协议库提供公开 `schema.Decode` 和 `schema.Encode`，复用已有的协议类型解释器，外部 Go 模块无需导入 `internal/wire`。

```go
reg, err := version.NewRegistry().Load(767)
if err != nil {
    return err
}
ty, ok := reg.PacketType("play", "toServer", "custom_payload")
if !ok {
    return errors.New("missing schema type")
}
body, err := schema.Encode(reg, ty, map[string]any{
    "channel": "demo:request",
    "data":    []byte{1, 2, 3},
})
if err != nil {
    return err
}
value, err := schema.Decode(reg, ty, body)
```

`Decode` 要求完整消费输入，截断数据返回 `schema.ErrDecodeTruncated`，尾部多余字节返回 `schema.ErrDecodeTrailing`。它不会交付部分成功值。频道关联编号、请求响应匹配和业务字段校验仍由调用方协议约定负责。

频道使用显式 `namespace:path`，两部分均非空，允许小写英文字母、数字、点、下划线和连字符，路径另允许斜杠。频道最多 32,767 个 ASCII 字符。未知业务频道的数据按原字节传递。回调如需在下一次读取后保留数据，应先复制。库不会自动识别插件的业务字段或判定服务端效果。

### 登录

在 `LoginRequest.LoginPluginHandler` 中检查编号、频道和内容。只返回应答数据与是否理解该请求。外层编号及应答标志由会话写入。不要把登录询问当成主动上行通道。Forge FML3 可使用 `modproto.LoginHandler(profile)`。

### 配置

同名应答可直接返回 `response, true`。异名或多条应答通过本轮回调的 `send` 发出，并返回 `nil, false`，避免再发一条同名包。例如用 NeoForge 协商器处理一个配置轮次。

```go
negotiator := modproto.NewNeoForgeNegotiator(profile)
var replyErr error
hooks := &session.ConfigHooks{
    OnStart: func(send func(string, []byte) error) error {
        return send(negotiator.InitialRegistration())
    },
    OnPayload: func(ch string, data []byte, send func(string, []byte) error) ([]byte, bool) {
        for _, reply := range negotiator.HandlePayload(ch, data) {
            if err := send(reply.Channel, reply.Data); err != nil {
                replyErr = err
                _ = conn.Close()
                break
            }
        }
        return nil, false
    },
}
err := session.TraverseConfiguration(conn, reg, protocol, hooks)
if replyErr != nil {
    return replyErr
}
return err
```

`OnPayload` 没有单独的错误返回值，主动调用 `send` 时必须检查其结果。示例在发送失败后终止连接。每轮创建新协商器。配置结束、失败或关闭后，原有 `send` 立即失效，下一轮也不会恢复。

### 游戏和重配置

`HandleFrame` 返回未消费的 `start_configuration` 时，连接已进入 `StateReconfiguring`。暂停游戏操作，调用 `vc.SendPlay("configuration_acknowledged", nil)`，按需发送客户端设置。将同一批中剩余的配置帧交给 `conn.PushbackFrames`，随后调用 `TraverseConfiguration`。收到 `finish_configuration` 并成功排入确认包后，才能再次发送游戏插件消息。配置循环会保留同一批中的后续游戏帧。

异步处理游戏请求时，在收到消息的当轮调用 `send, err := vc.PlayPayloadSender()`，检查错误后将 `send` 交给工作协程。旧轮次的函数在开始重配置时失效。直接保存 `vc.SendCustomPayload` 方法值只会检查执行时的阶段，不能据此区分两轮 play。

## 频道注册与注销

`conn.PluginChannels()` 返回同一时刻的 `Phase`、`Local` 和 `Peer`。两份集合均为可独立读取的排序快照。`Local` 只包括成功排入写队列的本阶段公告，`Peer` 来自当前阶段服务端的公告。它们不能证明消息已由对端处理或协商已成功。通用插件消息不要求对端先公告。

- `minecraft:register` 取并集，`minecraft:unregister` 只删除列出的名称。重复注册和注销没有额外回调。两种回调的正文只含实际改变的名称，按首次出现顺序排列，以 NUL 分隔并保留尾分隔。业务频道不参与去重。
- 入站公告允许无尾分隔、连续空段及乱序。忽略空段和非法名称，合法项仍生效。`modproto.ChannelRegistration` 仅编码去重后的有效名称，手写上行公告含非法非空项则整批拒绝。画像先用 `Validate` 校验，不能把含 NUL 的名称当成两个频道。
- 会话为每阶段、每方向分别保留最多 8,192 个名称，名称合计不超过 1 MiB。这是本库的内存预算。超限返回 `ErrChannelLimit`，整批不更新，仍可注销已有项。未成功入队的上行公告不会改变快照。
- 每轮配置、每轮游戏及每个连接独立。收到重配置请求、配置完成、配置失败或关闭连接时清空上一阶段的两份记录。763 直接在游戏阶段建立集合。客户端在新阶段需要相同频道时应重新声明。

Fabric 画像每条连接创建一个 `modproto.NewFabricNegotiation(profile)`。在 `ConfigHooks.OnStart` 中调用 `send(fabric.BeginConfiguration())`，在 `OnPayload` 中将公告交给 `fabric.HandleConfigPayload(ch, data)`。`LocalChannels()` 返回构造时保存的本地声明，`RegisteredChannels()` 返回本轮对端快照。`InitialRegistration()` 只读取本地公告，不重置协商。单独使用这个兼容处理器时，超出容量的批次被忽略，使用会话入口可获得错误分类。

普通公告没有目标阶段字段。Fabric 的 [配置处理器](https://github.com/FabricMC/fabric/blob/1.21.1/fabric-networking-api-v1/src/client/java/net/fabricmc/fabric/impl/networking/client/ClientNetworkingImpl.java) 另行处理显式指向游戏阶段的 `c:register`。本库让该类加载器私有数据原样通过，调用方自行按对应协议处理。

## 协议对照

以下均为十六进制包号，每对依次列出下行、上行。所有版本的登录询问与应答均为 `04 / 02`。764 起登录成功后先发 `03` 确认。重配置列为游戏阶段的 `start_configuration / configuration_acknowledged`。

| 协议 | 配置插件消息 | 配置结束 | 游戏插件消息 | 重配置 |
| --- | --- | --- | --- | --- |
| 763 | 无 | 无 | 17 / 0D | 无 |
| 764 | 00 / 01 | 02 / 02 | 18 / 0F | 65 / 0B |
| 765 | 00 / 01 | 02 / 02 | 18 / 10 | 67 / 0B |
| 766–767 | 01 / 02 | 03 / 03 | 19 / 12 | 69 / 0C |
| 768–769 | 01 / 02 | 03 / 03 | 19 / 14 | 70 / 0E |
| 770 | 01 / 02 | 03 / 03 | 18 / 14 | 6F / 0E |
| 771–772 | 01 / 02 | 03 / 03 | 18 / 15 | 6F / 0F |
| 773–774 | 01 / 02 | 03 / 03 | 18 / 15 | 74 / 0F |

包号来自各版本的内置注册表。763、764、767、774 另有[独立字节样本](https://github.com/wcpe/mcproto/blob/main/session/payload_test.go)。数据上限对照这四版原版服务端的登录自定义询问、应答和双向自定义负载包实现。

## 错误与迁移

用 `errors.As` 取得 `*session.PayloadError` 的 `Protocol` 和 `Phase`，用 `errors.Is` 区分 `ErrPayloadPhase`、`ErrPayloadProtocol`、`ErrPayloadChannel`、`ErrPayloadTooLarge`、`ErrPayloadMalformed`、`ErrConnClosed` 与 `ErrQueueFull`。错误文本不含插件原文，配置钩子返回的底层错误仍可用于匹配，不要直接记录业务错误或原始包。

原先直接包装裸连接发送插件消息的调用方，须先通过会话登录及配置入口建立阶段状态。`SendPlay("custom_payload", ...)` 与 `SendCustomPayload` 遵守相同约束。优先使用 `version.NewRegistry().Load(protocol)` 获取带版本的注册表，直接 `schema.LoadFile` 装载的自定义表由调用方核对版本。低层 `Conn.Send` 只负责给原始包排队，不提供语义检查。回退到 v0.14.0 时移除新增阶段、错误和发送函数的引用，调用方需自行管理旧回调。

`HandleFrame` 在查包号前核对协议号、注册表和握手版本，避免错用其他版本的断开通知或应答规则。收到服务端断开通知、读到 EOF、TCP 连接重置或写循环失败时，连接立即撤销发送权限并清空频道。主动关闭仍应调用 `Close()` 等待写循环退出。单次读取超时不会清除状态，调用方可更新读取期限后继续。
