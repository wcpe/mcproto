# mcproto 公开 API

模块路径为 `github.com/wcpe/mcproto`。本页按用途选择入口。完整导出符号、函数签名和版本历史见 [Go Reference](https://pkg.go.dev/github.com/wcpe/mcproto)。使用固定标签时，可在应用模块中运行 `go doc github.com/wcpe/mcproto/session.LoginRequest` 查看实际依赖对应的声明。

## 版本选择与服务端能力

正式组合 [mcproto v0.17.1](https://github.com/wcpe/mcproto/releases/tag/v0.17.1) 和 [mcbot v0.38.0](https://github.com/wcpe/mcbot/releases/tag/v0.38.0) 支持 Java 1.7.2 至 26.4.1 的基础离线会话。请按[协议与别名表](docs/protocol/new-version-onboarding.md#版本对照)调用 `version.Resolve`、`version.Describe`。用 `Capabilities.WithServer` 合并已知的服务端条件。未知权限不能当作已获授权。

在上述正式版本上，调用 `PerformHandshakeAndLogin` 前用 `LoginIDsFromRegistry` 填充 `LoginRequest.PacketIDs`。开发分支在该字段为空时也会按稳定协议查询，显式设置仍然优先。未登记的私有布局请自行传入编号和登录画像。旧入口 `LoginIDs763` 只对应 1.20.1。

开发分支的 [profile 字段规则](profile/fields.go) 补充 `profile.For` 的常用布局，区分资源包 UUID、配方索引、组件数量、玩家列表位序和分步移动。字段规则不决定版本准入。

## 常用包

| 包 | 职责 | 入口 |
| --- | --- | --- |
| [version](version/) | 把协议号或游戏版本转换为协议数据 | `Resolve`、`NewRegistry`、`Registry.Load` |
| [data](data/) | 读取内嵌协议定义和实体信息 | `Versions`、`GameVersion`、`Protos`。请将共享数据视为只读 |
| [schema](schema/) | 查询状态与方向对应的包表，解释类型 | `LoadFile`、`Registry.PacketID`、`Registry.PacketName`、`Registry.LookupDir`、`Decode`、`Encode` |
| [session](session/) | 建立传输、登录、配置、处理 play 帧和发送操作 | `Dial`、`PerformHandshakeAndLogin`、`TraverseConfiguration`、`NewVersionedConn` |
| [modproto](modproto/) | 维护 Forge、Fabric 和 NeoForge 画像与协商状态 | `SimProfile.Validate`、`LoginHandler`、`PlayAnnounce` |
| [testkit](testkit/) | 在本机测试握手和服务器收到的消息 | `MockServer.Listen`、`BoundAddr`、`OnConfigurationFrame`、`OnServerboundFrame`、`Close` |

### 从包名到会话

- [离线查包](README.md#五分钟上手)使用 `version.Resolve` 和 `Registry.Load`。查表时同时指定状态、方向和名称。`toServer` 是上行，`toClient` 是下行。
- [本机会话示例](docs/session/README.md)演示登录、配置、play 发送和资源释放。长期连接需要调用方驱动读取与分派。入站自定义消息可通过 `VersionedConn.OnCustomPayload` 处理，出站使用 `SendCustomPayload`。
- 结构化插件字段使用 `schema.Decode` 和 `schema.Encode` 处理公开 schema 类型，外部模块无需导入 `internal/wire`。
- [原版操作](session/vanilla.go)和[常用动作](session/actions.go)提供协议封装。业务状态、动作调度与重试由调用方负责。
- [移动与位置校正](docs/session/movement.md)使用 `VersionedConn.SendMovement` 上报姿态。接管 `OnCorrection` 后用 `PositionCorrection.Resolve` 和 `ConfirmPosition` 依次处理每个传送编号。768 起可以通过 `OnRotation` 和 `RotationCorrection.Resolve` 单独更新视角。
- [登录、重生与切服](docs/session/lifecycle.md)使用 `Conn.PendingWorldChange()` 查询游戏阶段尚未配对位置校正的世界包。在 `OnCorrection` 或 `OnTeleport` 中读取 `session.WorldChangeNone`、`session.WorldChangeLogin` 或 `session.WorldChangeRespawn`。信号由 `VersionedConn.HandleFrame` 更新，不代表服务端已接受移动。
- [窗口与物品槽位](docs/session/containers.md)使用 `VersionedConn.DecodeContainerEvent` 读取全量、单槽和光标回写，通过 `ContainerEvent.StateFor` 选择当前窗口的状态编号。用 `SendContainerClick`、`CloseContainer` 发送请求，测试对端可用 `DecodeContainerClick` 核对点击字段。
- [方块变化与挖掘确认](docs/session/block-events.md)使用 `VersionedConn.DecodeBlockEvent` 解码单块、批量变化和服务端 sequence 确认。`Dig`、`PlaceBlock` 与 `UseItem` 的写入只表示协议请求已发送。
- [实体事件与交互](docs/session/entities.md)使用 `VersionedConn.DecodeEntityEvent` 解码生成、移动、传送、元数据和战斗反馈。`EntityEvent.DeltaBlocks` 换算相对位移，`EntityIDs` 与 `Players` 分别表示停止跟踪的实体编号和玩家列表 UUID。`Attack`、`Interact`、`InteractAt` 只发送请求，业务结果需由服务端确认。
- [下行消息](docs/session/messages.md)使用 `VersionedConn.DecodeMessage(name, body, includeComponent)`。传入去掉包号的 play 包体，返回 `(session.Message, bool, error)`。普通聊天、系统消息和动作栏分别对应 `MessageChat`、`MessageSystem` 和 `MessageActionBar`。
- [插件消息与频道](docs/session/plugin-messages.md)使用 `Conn.State()` 和 `Conn.PluginChannels()` 查询阶段及双向公告。`VersionedConn.PlayPayloadSender()` 返回本轮有效的游戏发送函数。用 `errors.As` 取得 `*session.PayloadError`，区分阶段、协议、格式、容量和连接错误。
- `modproto.FabricNegotiationState.BeginConfiguration()` 开始新轮次，`LocalChannels()` 和 `RegisteredChannels()` 分别返回本地画像及本轮对端公告。`schema.LoadProtocol` 可为自定义表绑定协议号，`Registry.Protocol()` 查询该值。

## 静态编解码和内部边界

[genproto](genproto/) 提供注册表与跨版本接口。每个协议对应一个生成包，如 [genproto/p767](genproto/p767/)。需要该版本的静态表时，在应用中导入对应生成包，包的 `init` 会调用 `genproto.Register`。可用 `genproto.Lookup` 检查指定方向和包名是否存在静态实现。仅导入 `version` 不会注册所有生成包。

部分消息仅生成结构体。生成器的底层读写依赖 `internal/wire`，外部应用宜通过 `session` 或 `schema` 操作。`internal/wire` 和 `internal/nbt` 属于模块内部实现。请勿复制生成文件到其他模块或依赖内部路径。

[protodiff](cmd/protodiff/)、[protogen](cmd/protogen/) 和 [mockserver](cmd/mockserver/) 是维护和调试命令。要定制测试服务端的行为，请在 Go 测试中使用 `testkit.MockServer`。

## 稀疏协议与能力

- `version.LookupRelease(name)` 返回代表版本、补丁别名、Java 主版本和准入状态。它可用于诊断待验证协议，普通连接必须再检查 `version.Resolve`。版本索引只在启动时读取内嵌来源锁。若清单与内嵌来源矛盾或重名，模块初始化会停止，防止用错误协议发包。
- `version.Releases()` 返回每个稳定正式版到协议号的副本，`version.Describe(protocol)` 提供布局和能力。`data.VersionManifest()` 含尚未开放的状态。`Registry.LoadImported` 只供兼容性测试。`Nearest` 不参与握手选择。
- [profile](profile/) 集中描述字段差异。`For` 不能用于判断支持范围。优先检查 `version.Supported`。`profile.ErrUnsupported` 可通过 `errors.Is` 识别。`Capabilities.WithServer` 可按实际服务端能力收窄结果。
- `session.LoginProfileFor`、`LoginIDsFromRegistry` 和 `IDsFromRegistry` 分别选择登录字段、登录包号和生存包号。`ConfirmPosition` 在协议 777 起只发送带绝对姿态的确认。`EntityEvent.DeltaBlocks` 统一定点与分步移动。
- `ContainerClick.TransactionID` 和 `ClickedItem` 用于 1.16.5 及以前。1.17 使用变化列表但无状态编号，1.17.1 起在收到同步包后用 `ContainerEvent.StateFor` 读取编号。`BlockEvent.LegacyAck` 区分旧式挖掘回执与现代序列确认。
- 版本别名、运行时、编解码验证和未覆盖组合见[版本表](docs/protocol/new-version-onboarding.md#版本对照)。新增公开字段后请使用带字段名的 Go 结构体字面量。

## 兼容性

当前使用 v0 系列标签。升级前检查[变更记录](CHANGELOG.md)，固定模块版本并验证目标协议、包方向和加载器组合。新增或调整导出符号时同步更新文档、回归测试和迁移说明。公开 Go 接口、Minecraft 协议号和加载器版本各有独立的生命周期。

## 静态编解码兼容性

`genproto.Lookup` 按协议号、方向和包名选择静态表。使用返回值的 `New` 创建匹配的结构，再交给对应版本的编解码器。不要跨协议复用同名结构。类型不匹配、数组计数越界或旧版纵坐标不能表示时，`VersionedConn.SendPlayTyped` 返回错误，不发送部分包体。

协议 4 和 5 的旧版槽位、分轴坐标及压缩方块实体使用 `LegacySlot`、`LegacyPosition` 和复合标签。原有带 `any` 字段的占位结构保持可用。新增的强类型布局使用 `Static` 后缀，例如 `p4.S2CSetSlotStatic`。旧版空槽的编号是 -1。压缩 NBT 的 `nil` 和类型为 `map[string]any` 的 nil 值均表示缺失标签，编码为短整数 -1。非 nil 空 map 仍编码为带 gzip 的空复合根。

### 通用字符串编码

静态编解码和 `schema.Encode` 对 `string`、`pstring` 使用与解码端相同的通用上限，最多 32,767 个 UTF-16 码元。补充平面字符占两个码元。发送前仍需遵守具体字段更小的长度限制。非法 UTF-8 或超限输入会返回错误。
