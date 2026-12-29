# 参与 mcproto

## 从哪里开始

1. 阅读[行为准则](CODE_OF_CONDUCT.md)，在 [Issues](https://github.com/wcpe/mcproto/issues) 中查找相同问题。需要协商兼容范围时，可先用[问题模板](https://github.com/wcpe/mcproto/issues/new/choose)描述场景和验收方式。安全问题请[私密报告](SECURITY.md)。
2. 从最新 `main` 创建主题分支。外部贡献者可先 fork，在自己的仓库中推送分支。准备 [go.mod](go.mod) 指定的 Go 版本（1.22.12 或更高）和 Git。
3. 阅读[编码规范](docs/development/CONVENTIONS.md)及[文档索引](docs/README.md)。一个 PR 聚焦一个问题，同时更新受影响的测试和文档。使用自动化助手时请遵循 [AGENTS.md](AGENTS.md)。

## 本地检查

在仓库根目录执行。为避免工作区依赖掩盖模块问题，使用独立终端，Bash 先运行 `export GOWORK=off`，PowerShell 先运行 `$env:GOWORK = 'off'`。`gofmt -l` 只列出需要格式化的文件，请仅整理本次修改的 Go 文件。

```sh
gofmt -l .
go vet -p=2 ./...
go run -p=2 ./internal/testrun
git diff --check
```

本地入口默认执行 `go test -count=1 ./...`，结束后回收本轮工作目录并轮换报告。专项测试可使用 `go run ./internal/testrun -- go test -count=1 ./...`。保留策略和清理预览见[测试产物管理](docs/development/test-artifacts.md)。

| 改动范围 | 补充验证 |
| --- | --- |
| 文档和模板 | 检查相对链接、锚点、代码块、YAML 和模板标签。运行受影响的示例并说明平台 |
| 版本或 schema | 按[接入流程](docs/protocol/new-version-onboarding.md)运行差分、原生类型审计、静态生成和字节对照 |
| 登录、配置或加载器 | 覆盖相邻版本分界，用[本地测试对端](docs/session/README.md)观察独立消息。涉及真实兼容性时说明实际服务器及加载器版本 |
| 公开 API 或依赖 | 说明调用方如何迁移和回退，检查 [API.md](API.md)，在独立模块使用固定版本验证 |
| 热路径 | 保留同一平台、相同输入下的改动前后 `go test -bench . -benchmem` 对比 |

文档站直接使用仓库中的 Markdown。请把新指南放在对应的功能目录，按[站点维护说明](website/README.md)核对自动生成的侧边栏和原有书签。

## 提交和评审

- 注释和提交说明用中文，标题采用 `<type>(<scope>): <中文描述>`，例如 `fix(session): 修正配置阶段确认边界`。正文说明原因和影响，不附工具署名。
- 公开行为变更写入 [CHANGELOG 的 Unreleased 段](CHANGELOG.md)。请勿预定下一版本或移动已有标签。
- 提交前用 `git diff --cached --check` 和 `git diff --cached` 核对范围。日志、截图、抓包和原始测试结果保存在 `.tmp/` 或仓库外，禁止提交凭据、真实环境和个人信息。
- 按 [PR 模板](.github/PULL_REQUEST_TEMPLATE.md)填写关联问题、影响范围、实际验证和未覆盖项。本仓库的 release 工作流不执行 PR 检查，请在 PR 中附本地验证摘要。维护者评审后采用 squash 合并。

版本由维护者[手动发布](docs/releases/release.md)。合并 PR 不会触发发版。
