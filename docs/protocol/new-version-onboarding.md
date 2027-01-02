---
slug: /versions
sidebar_label: 协议版本与接入
sidebar_position: 1
---

# 接入新的 Minecraft Java 协议版本

## 版本对照

下表列出当前源码选择的 54 个稀疏协议号和 86 个 Java 正式版。[mcproto v0.17.1](https://github.com/wcpe/mcproto/releases/tag/v0.17.1) 与 [mcbot v0.38.0](https://github.com/wcpe/mcbot/releases/tag/v0.38.0) 使用此表。使用其他标签时，以所选模块的 [版本清单](../../data/manifest.go) 和 `version.Releases()` 为准。一个协议可能有多个正式版，验收时每个完整版本名都需单独运行。表中的 Java 版本用于本地原版服务器。

| 协议号 | 代表版本 | 同协议别名 | 验收 Java |
| --- | --- | --- | --- |
| 4 | 1.7.2 | 1.7.3、1.7.4、1.7.5 | 8 |
| 5 | 1.7.10 | 1.7.6、1.7.7、1.7.8、1.7.9 | 8 |
| 47 | 1.8.9 | 1.8、1.8.1、1.8.2、1.8.3、1.8.4、1.8.5、1.8.6、1.8.7、1.8.8 | 8 |
| 107 | 1.9 | — | 8 |
| 108 | 1.9.1 | — | 8 |
| 109 | 1.9.2 | — | 8 |
| 110 | 1.9.4 | 1.9.3 | 8 |
| 210 | 1.10.2 | 1.10、1.10.1 | 8 |
| 315 | 1.11 | — | 8 |
| 316 | 1.11.2 | 1.11.1 | 8 |
| 335 | 1.12 | — | 8 |
| 338 | 1.12.1 | — | 8 |
| 340 | 1.12.2 | — | 8 |
| 393 | 1.13 | — | 8 |
| 401 | 1.13.1 | — | 8 |
| 404 | 1.13.2 | — | 8 |
| 477 | 1.14 | — | 8 |
| 480 | 1.14.1 | — | 8 |
| 485 | 1.14.2 | — | 8 |
| 490 | 1.14.3 | — | 8 |
| 498 | 1.14.4 | — | 8 |
| 573 | 1.15 | — | 8 |
| 575 | 1.15.1 | — | 8 |
| 578 | 1.15.2 | — | 8 |
| 735 | 1.16 | — | 8 |
| 736 | 1.16.1 | — | 8 |
| 751 | 1.16.2 | — | 8 |
| 753 | 1.16.3 | — | 8 |
| 754 | 1.16.5 | 1.16.4 | 8 |
| 755 | 1.17 | — | 16 |
| 756 | 1.17.1 | — | 16 |
| 757 | 1.18 | 1.18.1 | 17 |
| 758 | 1.18.2 | — | 17 |
| 759 | 1.19 | — | 17 |
| 760 | 1.19.2 | 1.19.1 | 17 |
| 761 | 1.19.3 | — | 17 |
| 762 | 1.19.4 | — | 17 |
| 763 | 1.20.1 | 1.20 | 17 |
| 764 | 1.20.2 | — | 17 |
| 765 | 1.20.4 | 1.20.3 | 17 |
| 766 | 1.20.6 | 1.20.5 | 21 |
| 767 | 1.21.1 | 1.21 | 21 |
| 768 | 1.21.3 | 1.21.2 | 21 |
| 769 | 1.21.4 | — | 21 |
| 770 | 1.21.5 | — | 21 |
| 771 | 1.21.6 | — | 21 |
| 772 | 1.21.8 | 1.21.7 | 21 |
| 773 | 1.21.10 | 1.21.9 | 21 |
| 774 | 1.21.11 | — | 21 |
| 775 | 26.1 | 26.1.1、26.1.2 | 25 |
| 776 | 26.2 | — | 25 |
| 777 | 26.3 | — | 25 |
| 778 | 26.4 | — | 25 |
| 779 | 26.4.1 | — | 25 |

清单不含 Bedrock、快照、Beta 或协议转换插件。版本字符串和十进制协议号由 `version.Resolve` 做精确匹配。`version.Nearest` 只提供诊断提示。`data.ImportedVersionManifest()` 和 `Registry.LoadImported` 可供受控测试访问待验收协议，常规入口只加载稳定记录。

### 26.x 包表变化

以下按相邻正式协议的包表差分列出新增和替换。名称属于 schema，不能据此推断机器人已经具备相应业务操作。

| 协议 | 阶段与方向 | 变化 |
|---|---|---|
| 775 | 游戏下行与上行 | 下行新增 `game_rule_values`、`low_disk_space_warning`。上行新增 `attack`、`set_game_rule`、`spectate_entity` |
| 776 | 登录下行、游戏上行 | 登录成功新增会话编号，`spectator_action` 替换 `spectate_entity` |
| 777 | 配置下行、游戏双向 | 两阶段下行新增 `post_effects`，游戏下行新增 `add_transient_block` 和 `swing_animation`。上行 `punch` 替换 `arm_animation`。传送确认携带姿态 |
| 778 | 登录双向、配置与游戏下行 | 登录下行 `apply_options`、上行 `options_applied`。配置下行新增 `declare_commands`，游戏下行新增 `add_entity_motion` |
| 779 | 游戏上行 | 没有新增包。`set_game_rule.entries` 改用编号与字符串值 |

### 分层验收

| 层次 | 需要检查的证据 |
| --- | --- |
| 数据与编解码 | [来源锁](../../data/sources.json)记录提交、原始数据路径、摘要和服务端 SHA-1。对照独立线格式样本，逐协议检查生成代码、解释器、原生类型和相邻版本差分 |
| 会话与动作 | 逐协议检查登录、压缩、保活、位置校正、窗口、实体、方块及消息。用 `version.Describe` 查询功能限制和 `Layout.ActionPacket` 选择包名 |
| 真实服务器 | [mcbot 原版验收](https://mcbot.wcpe.top/development/vanilla-compatibility)逐个启动官方原版服，核对服务端状态、实际受击、方块移除、位置与选槽存档、心跳和离场 |
| 独立消费与性能 | 关闭工作区，核对依赖修订、校验和与二进制。对照生成和解释路径的耗时与分配，记录连接、动作、心跳、进程资源和收尾 |
| 额外组合 | Paper、Folia、代理、加载器、在线认证和强制签名按目标环境另行验证。Worker 连接检查仅覆盖消费入口，JianManager 编排和 mc-testkit 场景需要各自的服务端证据 |

正式版逐版本验证原版离线登录、基础动作和消费端。传统加密仅用本地对端，778 起的新版在线认证不适用该测试。聊天功能受签名策略约束。插件频道可传输不代表已完成加载器认证。JianManager 验证到独立 Worker 的指令与游戏状态回执，外部部署、完整模组服和强制签名服仍需单独验证。发布检查使用 `cmd/checkmatrix` 核对每个别名的 mcbot 回执、能力表和模块摘要，不接受缺失版本。

### 从旧版范围迁移

- 枚举 `version.Releases()` 和 `data.VersionManifest()`。显式处理 `VersionMissing` 和 `VersionPending`。未知编号不能用相邻协议代替。公开结构请用带字段名的初始化方式。
- 先从同一版本的注册表调用 `session.LoginIDsFromRegistry`，将结果赋给 `LoginRequest.PacketIDs`。旧式 `LoginIDs763` 和 `IDs763` 只描述 1.20.1。自动 play 处理可以使用 `session.IDsFromRegistry` 或 `VersionedConn`。
- 1.7 使用定点实体坐标、眼高和带短长度的插件消息，1.8–1.12.1 的心跳为 VarInt。1.9 引入副手和传送编号。1.13 进入物品扁平化过渡，1.17.1 起窗口包含状态编号。
- 763 及以前登录后直接进入 play。764 先完成登录确认，再走 configuration 和配置完成确认。766 起协商已知数据包。26.1 拆出独立攻击包，26.3 的传送确认携带姿态，26.4 的登录选项在旧帧格式下完成确认后才启用。
- 当 `version.Describe` 返回 `degraded` 时，应按目标版本缩小请求范围。`unsupported` 表示线上无此能力，`server_unavailable` 表示服务端未提供，`unverified` 表示尚无证据。`supported` 只描述客户端能力。业务结果仍以服务端为准。

## 录入与差分

1. 核实目标为正式版。若与现有协议共享包表和状态机，更新 `version/resolve.go`、`data/sources.json` 的别名与对应服务端摘要，补独立真服结果。
2. 依照来源锁核对 Java 数据的仓库、提交、许可证与文件摘要。将 schema 放入 `data/protos/<协议号>.json`，登记 `data/manifest.go` 的状态与来源，更新来源锁和版本测试。待验收记录通过全部条件后才能进入默认集合。
3. 检查玩家、旧式物体与生物的编号空间。按来源锁准备 minecraft-data 和原版报告，运行 `node data/generate-entities.cjs <数据仓库> <报告根目录>`，追加 `--check` 复核。26.x 需要对应版本的官方包表和注册表报告。
4. 运行相邻协议差分，核查各状态和方向增删的包名、ID 及字段布局。包表差分不能取代字段和原生类型对照。发现新类型时先补 `schema` 解析、读写和独立字节样本。

以下命令在仓库根目录执行，以已有的 763 与 764 为例。先按[贡献指南](../../CONTRIBUTING.md)关闭本地工作区。

```sh
go test -count=1 ./data ./version
go run ./cmd/protodiff -from 763 -to 764 -state all
go test -count=1 ./schema -run '^TestAuditNativeCoverage$'
```

### 26.x 原版报告

把所用版本的官方报告放在 `<报告根目录>/<游戏版本>/generated/reports/` 下。设置 `MCPROTO_REPORTS` 指向根目录，再运行以下专项检查。它核对 `packets.json` 的独立摘要，并按官方协议号和维护的命名对照核对五个阶段的包表。`registries.json` 由实体生成器核对。

```sh
go run -p=2 ./internal/testrun -- go test -count=1 -tags=vanillareports -run '^TestOfficialPacketReports$' -v ./version
```

## 重新生成

先在临时目录试生成目标协议，检查结构体和可静态编解码的字段。以下以 767 为例。

```sh
go run -p=2 ./internal/testrun -- sh -c 'go run ./cmd/protogen -in data/protos/767.json -out "$MC_TEST_WORK/p767" -pkg p767 -state play && ls "$MC_TEST_WORK/p767"'
```

[生成脚本](../../genproto/regen.sh)运行 `protogen -list` 读取已导入清单，同时更新 [字节对照测试](../../genproto/byteexact_test.go)使用的静态索引。以下命令需要 POSIX shell，会重写生成文件。请在隔离工作树执行。

```sh
go run -p=2 ./internal/testrun -- sh genproto/regen.sh
git status --short -- genproto data
git diff --stat -- genproto data
go test -count=1 ./genproto -run '^TestByteExactGeneratedVsInterp$'
```

## 验收清单

- 对照独立的包 ID、样本字节和消息语义，核查上行、下行和登录状态迁移。静态与解释器结果一致后，仍需外部样本确认数据本身正确。
- 按[本机会话示例](../session/README.md)检查目标版本及相邻版本。按需扩展 `testkit` 的配置、确认和加载器请求序列。不要只用被测库生成预期值。
- 对受影响的部署使用相应游戏版本的受控服务器，检查握手、进服、心跳、传送确认及相关动作。普通服画像和真实加载器协商分别报告。
- 运行完整测试与静态检查。若涉及热路径，比较性能基准。同步版本表、[API](../../API.md) 和 [CHANGELOG](../../CHANGELOG.md)。日志、抓包和过程材料只保存在 `.tmp/` 或库外。
