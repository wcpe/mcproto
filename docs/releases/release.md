---
slug: /release
sidebar_label: 发布与回退
sidebar_position: 1
---

# 手动发布和回退

mcproto 通过 Git 标签提供 Go 模块，通过 GitHub Release 发布说明。工作流没有 npm 包、容器镜像或 mcbot 的二进制分发步骤。[release.yml](../../.github/workflows/release.yml) 仅响应 `workflow_dispatch`，合并 PR、推送主线均不会启动发布。

## 发布前检查

1. 维护者选择 `main` 上已验收的提交，确认工作区、目标提交和可达标签。**该工作流没有预演模式，也没有限定只能选择主线的判断**。不要为测试文档或查看版本号而触发。
2. 按[贡献指南](../../CONTRIBUTING.md)执行本地检查。协议变化按[版本接入流程](../protocol/new-version-onboarding.md)做跨版本字节对照和受影响环境的验证。工作流自身不执行这些测试。
3. 核对 [API](../../API.md)、[变更记录](../../CHANGELOG.md)的 Unreleased 段、迁移说明和依赖范围。确认最近标签符合 `vX.Y.Z`，尤其注意非正式标签或分支历史对选取结果的影响。

在有完整标签和提交历史的检出目录中，可只读检查当前提交的基线及标题。

```bash
git describe --tags --abbrev=0
git log --format='%s' "$(git describe --tags --abbrev=0)..HEAD"
```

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

- 维护者在 Actions 中手动运行 `release`。工作流先推送新标签，再用 GitHub 自动生成说明并创建 Release。标签与模块版本可在 Release 页面出现前就已可见。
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
