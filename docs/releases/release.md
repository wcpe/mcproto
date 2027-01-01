---
slug: /release
sidebar_label: 发布与回退
sidebar_position: 1
---

# 手动发布和回退

mcproto 通过 Git 标签提供 Go 模块，通过 GitHub Release 发布说明。工作流没有 npm 包、容器镜像或 mcbot 的二进制分发步骤。[release.yml](../../.github/workflows/release.yml) 仅响应 `workflow_dispatch`，合并 PR、推送主线均不会启动发布。

## 发布前检查

1. 维护者选择 `main` 上已验收的提交，确认工作区、目标提交和可达标签。**该工作流没有预演模式，也没有限定只能选择主线的判断**。不要为测试文档或查看版本号而触发。
2. 按[贡献指南](../../CONTRIBUTING.md)执行本地检查。协议变化按[版本接入流程](../protocol/new-version-onboarding.md)做跨版本字节对照和受影响环境的验证。工作流会校验跨仓库验收摘要，实际测试仍须提前完成。
3. 核对 [API](../../API.md)、[变更记录](../../CHANGELOG.md)的 Unreleased 段、迁移说明和依赖范围。确认最近标签符合 `vX.Y.Z`，尤其注意非正式标签或分支历史对选取结果的影响。

在有完整标签和提交历史的检出目录中，可只读检查当前提交的基线及标题。

```bash
git describe --tags --abbrev=0
git log --format='%s' "$(git describe --tags --abbrev=0)..HEAD"
```

## 跨仓库验收摘要

每个正式版都要提供独立的原版服记录。见 [mcbot 逐版本验收](https://mcbot.wcpe.top/development/vanilla-compatibility) 和[版本对照](../protocol/new-version-onboarding.md#版本对照)。早期版本和 26.x 需要各自的运行时。普通 Paper/Folia 插件验收、代理和加载器测试另行保留。

1. 在关闭 Go 工作区、没有路径替换的干净 mcbot 检出中，锁定待发布 mcproto 的确切提交并校验模块。发布标签生成前可用该提交的公开 Go 伪版本。工作树替换、未提交的源码和本地模拟模块不能用于发布。正式标签生成后，mcbot 还需按独立依赖升级流程验证实际标签。
2. 用 `go build -buildvcs=true` 构建本轮 CLI。验收控制器必须使用同一制品，按 `<结果目录>/<游戏版本>/check.json` 写出完整结果。确认登录、配置、位置、心跳、能力、动作、离场、服务端存档和各客户端入口。任何别名未验证均不能放行。
3. 如需先核对开发矩阵，将 `MCBOT_MATRIX_DIR` 和 `MCBOT_MATRIX_CLI` 分别指向 mcbot 验收报告目录和 CLI 的绝对路径。运行 `go test -count=1 -tags=realvanilla -run '^TestRealVanillaMatrix$' ./cmd/checkmatrix`，逐版检查证据。这一步不生成发布摘要，也不能替代正式消费验证。
4. 在 mcproto 的目标提交下运行以下本地命令。`RESULTS` 指向结果目录，`CLI` 指向本轮程序，`MODULE` 为程序实际消费的 mcproto 版本。命令不会推送或发版。

```bash
export GOWORK=off
mkdir -p .tmp
go run ./cmd/checkmatrix -dir "$RESULTS" -cli "$CLI" -mcproto "$MODULE" -export > .tmp/matrix.txt
```

5. 只有获得发布授权后，维护者才可把 `.tmp/matrix.txt` 的单行内容作为手动发布的 `matrix` 输入。使用 GitHub CLI 时可用 [`--field` 的文件输入](https://cli.github.com/manual/gh_workflow_run)，参数为 `-F matrix=@.tmp/matrix.txt`。摘要按固定字段导出，原始日志、账号、地址和抓包留在本地。
6. 工作流的只读检查任务按所选提交查询公开模块，复核版本和校验和，并针对本次代码的清单重新检查每个正式版。摘要缺失、内容不符或代理暂时无法解析该提交时，打标签任务不会执行。先检查模块传播及实际构建修订。摘要用于核对维护者提交的结果，不能独立证明外部测试如何运行。

## 如何确定版本

工作流从所选提交上执行 `git describe --tags --abbrev=0`，读取最近的可达标签。扫描该标签之后的**提交标题**，按最高级别推导版本。采用 squash 合并时检查最终标题。

| 标题匹配 | 影响 |
| --- | --- |
| 包含 `!:`，或以 `BREAKING`、`breaking` 开头 | major |
| 以 `feat` 或 `Feat` 开头 | minor |
| 以 `fix`、`Fix` 或 `perf` 开头 | patch |
| 没有新提交或没有匹配项 | 跳过 |

仅在正文中写 `BREAKING CHANGE` 不会触发此工作流的 major 规则。纯文档、测试或依赖提交默认不发版。无标签时以 `v0.0.0` 为基线，首次非破坏性发布从 `v0.1.0` 起。已存在目标标签时工作流跳过。

## 发布与恢复

- 维护者在 Actions 中手动运行 `release`。工作流在验收摘要通过后推送新标签，再用 GitHub 自动生成说明并创建 Release。标签与模块版本可在 Release 页面出现前就已可见。
- 检查标签和 [Releases](https://github.com/wcpe/mcproto/releases) 是否对应同一提交。若标签推送成功但创建 Release 失败，先核对远端标签、目标提交和已有 Release，再由维护者为原标签补建缺失的发布记录。重新运行工作流可能因无新增提交直接跳过。
- 将未发布条目归入实际版本和 UTC 发布日期。工作流不改写 `CHANGELOG.md`。不要移动或重复使用已公开的标签。

## 消费端验证和回退

以下示例在独立的消费项目中执行，`go get` 会修改该项目的模块清单。先保存原来的 `go.mod` 与 `go.sum`，关闭本地工作区替换。

```sh
go get github.com/wcpe/mcproto@v0.13.0
go list -m github.com/wcpe/mcproto
go mod verify
go test -count=1 ./...
```

核对实际选中的版本及是否使用替换。若模块源尚未同步，先核对标签并等待源可用。回退时一并恢复升级前的两个模块文件，重新构建并验证原协议范围。mcbot 需要在自己的仓库中单独升级、验收和发布。
