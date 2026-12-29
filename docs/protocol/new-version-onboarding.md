---
slug: /versions
sidebar_label: 协议版本与接入
sidebar_position: 1
---

# 接入新的 Minecraft Java 协议版本

## 版本对照

[内嵌数据](../../data/data.go)给出每个协议的代表版本。[版本解析](../../version/resolve.go)另收录共享协议号的别名，也接受表中十进制协议号的字符串。`version.Resolve` 不会连接服务器猜测版本。

| 协议号 | 代表版本 | 同协议别名 |
| --- | --- | --- |
| 763 | 1.20.1 | 1.20 |
| 764 | 1.20.2 | — |
| 765 | 1.20.4 | 1.20.3 |
| 766 | 1.20.6 | 1.20.5 |
| 767 | 1.21.1 | 1.21 |
| 768 | 1.21.3 | 1.21.2 |
| 769 | 1.21.4 | — |
| 770 | 1.21.5 | — |
| 771 | 1.21.6 | — |
| 772 | 1.21.8 | 1.21.7 |
| 773 | 1.21.10 | 1.21.9 |
| 774 | 1.21.11 | — |

763 在登录后直接进入 play。**764（1.20.2）开始有 configuration**，要分别处理登录确认与配置完成确认。766 起还要考虑已知数据包选择。版本表说明可装载的数据范围，真实服务端、代理及加载器组合需单独验收。

## 录入与差分

1. 若新补丁版共享现有协议号，先核实包表和状态机是否一致。仅需别名时，补充 `version/resolve.go` 和对应测试即可。
2. 对新协议号，从 [PrismarineJS/minecraft-data](https://github.com/PrismarineJS/minecraft-data) 的 Java 版数据选取对应定义，核实版本、来源、授权和仓库已有差异。将协议文件放入 `data/protos/<协议号>.json`。更新 `data.Versions`、`data.GameVersion`、别名和版本测试。
3. 检查玩家实体 ID 与实体分类表。同步检查 [实体生成器](../../data/generate-entities.cjs) 中的协议上下界、索引起点、[实体查询](../../data/entity.go)及相关测试。当前实体表生成器标注的参考依赖是 `minecraft-data@3.117.0`。重建时使用已核对且覆盖目标协议的版本，执行 `node data/generate-entities.cjs minecraft-data`，随后用同一命令追加 `--check` 校验。
4. 运行相邻协议差分，核查各状态和方向增删的包名、ID 及字段布局。包表差分不能取代字段和原生类型对照。发现新类型时先补 `schema` 解析、读写和独立字节样本。

以下命令在仓库根目录执行，以已有的 763 与 764 为例。先按[贡献指南](../../CONTRIBUTING.md)关闭本地工作区。

```sh
go test -count=1 ./data ./version
go run ./cmd/protodiff -from 763 -to 764 -state all
go test -count=1 ./schema -run '^TestAuditNativeCoverage$'
```

## 重新生成

先在临时目录试生成目标协议，检查结构体和可静态编解码的字段。以下以 767 为例。

```sh
go run -p=2 ./internal/testrun -- sh -c 'go run ./cmd/protogen -in data/protos/767.json -out "$MC_TEST_WORK/p767" -pkg p767 -state play && ls "$MC_TEST_WORK/p767"'
```

实际录入新协议时还需更新 [regen.sh](../../genproto/regen.sh) 中的协议清单，并检查 [genproto 字节对照测试](../../genproto/byteexact_test.go)导入列表与版本表。以下命令需要 POSIX shell，会重写受版本控制的生成文件。请在干净的工作树中执行。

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
