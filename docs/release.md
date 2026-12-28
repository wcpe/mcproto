# 发布说明

mcproto 是 Go module。稳定版本使用 `vX.Y.Z` tag，Go 用户通过 tag 或公共 Go proxy 获取。普通 push 和 PR 不触发发布，维护者在 GitHub Actions 中手动运行 [release 工作流](../.github/workflows/release.yml)。

## 版本规则

- `feat` 提升 minor
- `fix` 和 `perf` 提升 patch
- breaking change 提升 major
- 只有 `docs`、`test`、`chore` 时不发布

版本推导以最后一个稳定 tag 之后的提交为范围。版本号在工作流执行时确定，开发期不要在 README 或代码中预先写下一版本号。

## 发布前检查

1. 确认 main 已包含目标 PR，工作区没有未提交的源码或生成物
2. 更新 CHANGELOG 的 Unreleased 内容，说明公开 API、协议版本和迁移影响
3. 运行 `gofmt -l .`、`go test -count=1 ./...` 和 `go vet ./...`
4. 对协议改动运行字节级回归、覆盖审计和适用的真实服务端验证
5. 检查 README、API 文档、依赖版本和安全说明是否与当前代码一致

## 发布后检查

确认 tag、GitHub Release、Go module 版本和变更记录一致。消费方使用 `go get github.com/wcpe/mcproto@vX.Y.Z` 固定版本，并在升级后重新运行与协议范围相符的测试。

## 回退

回退应在消费方固定到已验证的旧 tag，并保留原有的协议版本和 API 约束。不要移动已经发布的 tag。若发现安全问题，先按照 [安全政策](../SECURITY.md) 私下处理。
