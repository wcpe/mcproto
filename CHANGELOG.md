# 变更记录

按 [GitHub Releases](https://github.com/wcpe/mcproto/releases) 的 UTC 发布日期记录主要变化。开发中的公开行为改动先记入 Unreleased，正式标签确定后再归档。

## Unreleased
- 默认登录按协议清单加载包号并保留自定义编号入口，修复未传入编号表时无法确认 26.4 登录选项的问题。集中配置、窗口、移动、玩家列表和物品的布局判断。

## [v0.17.1](https://github.com/wcpe/mcproto/releases/tag/v0.17.1)（2027-01-02）

- 静态生成包和解释器对通用字符串使用相同的读写限制。拒绝非法 UTF-8 和超过 32,767 个 UTF-16 码元的输入，编码失败不会交付部分包体。

- 修复协议 777–779 并发进服时首个带坐标确认偶发触发移动过快的问题。首次确认前同步无坐标移动状态，不再以固定等待推断玩家首拍是否执行。详见[移动与位置校正](docs/session/movement.md)。

- 统一 1.7 压缩 NBT 的缺失标签语义。带类型的 nil map 与 nil 均写为短整数 -1，保留非 nil 空复合根。

- 装备列表复用容器编码上下文，避免其他容器写入时的额外分配。短 VarInt 和定点坐标保留截断与溢出检查。实体事件直接解码 26.3 起的插值步，不再为每一步构造中间字段表。

- 修复装备列表续位与注册表引用写入。限制帧长度、变长整数、压缩流边界和字符串的 Java UTF-16 长度。旧版物品压缩标签只接收复合根。
- 补齐静态包分派、1.7 槽位和坐标编解码，保留原有占位结构。传给 `SendPlayTyped` 的类型与协议不符时返回错误，数组计数异常不再分配目标切片。参见 [静态编解码](API.md#静态编解码兼容性)。

## [v0.17.0](https://github.com/wcpe/mcproto/releases/tag/v0.17.0)（2027-01-01）

- 通过[稀疏版本清单](docs/protocol/new-version-onboarding.md)接入 Java 1.7.2 至 26.4.1 的 54 个协议、86 个正式版，增加来源摘要、协议能力查询、字段差分和静态生成检查。
- 按版本选择登录、配置、压缩、心跳与传送格式。1.7 处理频道短长度和压缩 NBT。窗口同步区分旧交易与状态编号，实体事件保留旧版定点坐标和 26.x 分步位置，旧式挖掘回执保留方块和服务端结果。
- 增加逐版本验收摘要校验。手动发布前复核 mcbot 消费模块的版本、校验和与各补丁版证据。

## [v0.16.0](https://github.com/wcpe/mcproto/releases/tag/v0.16.0)（2026-12-31）

- 为外部 Go 模块增加公开 `schema.Decode` 和 `schema.Encode` 字节切片入口，复用现有解释器处理结构化插件字段。补充截断、尾部字节和多字节字符串边界错误。

- 增加[窗口与物品槽位](docs/session/containers.md)的严格解码、宽窗口编号和点击请求核对。区分全量、单槽、光标与玩家背包更新，保留旧版槽位和组件差异。修正工具组件中注册表集合的标签和列表编码。原有 `WindowClick` 与 `CloseWindow` 保持签名，异常请求或缺少必需组件哈希时会返回错误。

- 新增[实体事件与交互](docs/session/entities.md)的严格解码入口，区分相对移动、传送、绝对同步、批量实体移除和玩家列表更新。按协议读取元数据与伤害来源，未知序列化类型可用 `ErrUnknownEntityMetadataType` 识别。交互请求会拒绝无效手位、非有限命中点和错配的协议表。

- 增加[方块变化与挖掘确认](docs/session/block-events.md)的严格解码入口，覆盖单块、批量状态更新和服务端 sequence 确认，并补充 763、767、770、774 的独立字节回归。

- 新增 [`Conn.PendingWorldChange`](docs/session/lifecycle.md)，区分游戏阶段进入世界、重生之后的首个位置校正与普通传送。已通过会话入口登录的连接会拒绝错误阶段的游戏分派、动作和客户端设置。重配置时暂停游戏操作，按新阶段重建状态，详见[迁移与兼容边界](docs/session/lifecycle.md#代理与兼容边界)。

- [移动与位置校正](docs/session/movement.md)新增可选的 `OnRotation` 回调，支持 768 起的独立视角包。修正 763–765 相对标志的符号扩展。`ConfirmPosition` 将确认和绝对姿态回报一起入队。使用移动接口时请确保坐标与角度有限，并检查连接与注册表的协议号一致。

## [v0.15.0](https://github.com/wcpe/mcproto/releases/tag/v0.15.0)（2026-12-30）

- 插件消息收发按连接阶段、协议号和方向校验。配置和游戏阶段的延迟发送可绑定到当前轮次，错误与调试输出省略原始插件数据。直接包装裸连接的调用方需改用[登录与配置入口](docs/session/plugin-messages.md#错误与迁移)。
- 频道注册与注销按阶段维护本地、对端两份快照，标准公告回调只收到实际增量。Fabric 画像可以保留本地声明并开始新一轮协商。详见[公告处理规则](docs/session/plugin-messages.md#频道注册与注销)。

## [v0.14.0](https://github.com/wcpe/mcproto/releases/tag/v0.14.0)（2026-12-30）

- 增加 [play 下行消息解码](docs/session/messages.md)，区分聊天、系统消息和动作栏，支持按需读取正文组件。修复内联聊天类型、Java NBT 补充字符和混合翻译参数的读取。通用解释器拒绝负数组计数、负注册表引用和已声明存在却缺少内容的匿名 NBT，限制按声明数量预分配的空间。
- 增加[本地测试入口](docs/development/test-artifacts.md)，隔离临时文件，限制默认构建并行度，轮换历史报告。协议再生成脚本结束时回收本次构建的生成器。
- [文档站](https://mcproto.wcpe.top/) 迁移到 Docusaurus，按功能目录自动生成侧边栏，保留原有页面地址和标题锚点，支持中英文搜索和直达 [mcbot 文档](https://mcbot.wcpe.top/)。

## [v0.13.0](https://github.com/wcpe/mcproto/releases/tag/v0.13.0)（2026-12-25）

- 增加 Fabric 通道注册和注销状态管理，补充 Forge FML3 游戏阶段应答及 NeoForge 配置协商，收紧加载器画像和通道参数校验。
- 扩展 `testkit` 的登录与配置模拟，增加跨版本配置确认、上行自定义消息和 Forge 登录应答检查。普通服画像与加载器专属握手需分别验证。
- 升级后请用 `SimProfile.Validate` 检查自定义画像，核对 Forge 请求对应的确认与静默行为。使用方法见[会话指南](docs/session/README.md)。

## [v0.12.0](https://github.com/wcpe/mcproto/releases/tag/v0.12.0)（2026-12-24）

- 扩展原版上行动作、容器状态、实体分类和位置校正，增加在线认证回调、session join 与加密登录支持。
- 发布改为手动触发。调用方使用 Go 模块标签固定版本。

## [v0.11.0](https://github.com/wcpe/mcproto/releases/tag/v0.11.0)（2026-12-20）

- 扩展静态编解码生成器对原生数组、可选项和嵌套数组的覆盖，同步更新生成结果。

## [v0.10.1](https://github.com/wcpe/mcproto/releases/tag/v0.10.1)（2026-12-20）

- 修正 NeoForge `neoforge:register` 协商消息的编码布局。

## 早期版本

| 版本 | 日期 | 主要变化 |
| --- | --- | --- |
| [v0.10.0](https://github.com/wcpe/mcproto/releases/tag/v0.10.0) | 2026-12-20 | 增加合成、交易、附魔原语和上行帧观察回调 |
| [v0.9.1](https://github.com/wcpe/mcproto/releases/tag/v0.9.1) | 2026-12-20 | 修复登录和配置切换时同批帧被丢弃的问题 |
| [v0.9.0](https://github.com/wcpe/mcproto/releases/tag/v0.9.0) | 2026-12-20 | 增加生成编解码器注册表和实体移动跨版本接口 |
| [v0.8.0](https://github.com/wcpe/mcproto/releases/tag/v0.8.0) | 2026-12-20 | 修正静态生成器的字节输出，增加多版本字节对照 |
| [v0.7.1](https://github.com/wcpe/mcproto/releases/tag/v0.7.1) | 2026-12-20 | 缓存移动包布局检查并补充性能基准 |
| [v0.7.0](https://github.com/wcpe/mcproto/releases/tag/v0.7.0) | 2026-12-20 | 增加模拟模组通道的请求与响应测试 |
| [v0.6.1](https://github.com/wcpe/mcproto/releases/tag/v0.6.1) | 2026-12-20 | 将配置阶段起点修正为协议 764，修复 1.20.2 登录等待 |
| [v0.6.0](https://github.com/wcpe/mcproto/releases/tag/v0.6.0) | 2026-12-20 | 增加重生操作及协议 768 起的方块放置字段 |
| [v0.5.0](https://github.com/wcpe/mcproto/releases/tag/v0.5.0) | 2026-12-19 | 恢复 Forge 画像在 play 阶段的宣告，调整发送时序 |
| [v0.4.2](https://github.com/wcpe/mcproto/releases/tag/v0.4.2) | 2026-12-19 | 按协议版本解析断开原因中的 NBT 文本 |
| [v0.4.1](https://github.com/wcpe/mcproto/releases/tag/v0.4.1) | 2026-12-19 | 调整 Forge 模组数据的静默处理和宣告行为 |
| [v0.4.0](https://github.com/wcpe/mcproto/releases/tag/v0.4.0) | 2026-12-19 | 增加 NeoForge 配置协商 |
| [v0.3.0](https://github.com/wcpe/mcproto/releases/tag/v0.3.0) | 2026-12-19 | 增加多版本玩家实体类型表 |
| [v0.2.0](https://github.com/wcpe/mcproto/releases/tag/v0.2.0) | 2026-12-19 | 实现 `lpVec3` 量化速度向量编解码 |
| [v0.1.0](https://github.com/wcpe/mcproto/releases/tag/v0.1.0) | 2026-12-19 | 首次公开发行 |
