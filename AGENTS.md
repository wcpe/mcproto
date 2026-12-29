# mcproto 代理协作指南

mcproto 为 Minecraft Java 版提供 Go 协议库。它负责版本数据、schema、静态编解码、登录与会话、加载器画像和可编程测试对端。机器人调度由 [mcbot](https://github.com/wcpe/mcbot) 等应用负责。

## 开始工作

1. 执行 `git status --short --branch` 和 `go env GOWORK`，确认分支、已有改动和本地工作区依赖。保留他人的工作，限定本次修改范围。
2. 阅读 [.claude/rules/](.claude/rules/) 下的全部规则、[包边界](docs/development/CONVENTIONS.md)、[贡献指南](CONTRIBUTING.md)和[安全政策](SECURITY.md)。
3. 改导出符号先核对 [API.md](API.md)。改协议版本按[接入流程](docs/protocol/new-version-onboarding.md)同时检查数据、别名、生成代码和会话分支。

## 实现与测试

- 从 schema 查询包表，保留热路径的静态调用和索引。生成文件从源数据重建，避免手改。
- 用独立字节、参考实现或对端观察验证状态、方向和版本边界。单一实现的编码再解码不足以证明兼容。
- 登录支持离线和在线模式。用本地 mock 与合成数据测试在线认证。协议 mock 仅能验证约定的消息和状态，插件业务结果由真实服务端判断。

## 交付前

在仓库根目录使用独立终端，Bash 执行 `export GOWORK=off`，PowerShell 执行 `$env:GOWORK = 'off'`。按改动范围执行[贡献指南](CONTRIBUTING.md)中的专项检查。Go 代码的基础检查如下。

```sh
gofmt -l .
go vet -p=2 ./...
go run -p=2 ./internal/testrun
```

- 同步[使用文档](docs/README.md)和[变更记录](CHANGELOG.md)。只在正式标签确定后填写版本号。
- 按[测试产物规则](.claude/rules/test-artifacts.md)运行和收尾。专项测试用 `go run ./internal/testrun -- 命令 参数`，大文件使用 `MC_TEST_WORK`，只将脱敏摘要交给 `MC_TEST_REPORTS`。检查暂存差异、链接和隐私，列明运行过的命令、结果和未覆盖范围。
- 注释和提交说明使用中文。提交、推送、PR、合并及发布按当前授权范围执行。[发布工作流](docs/releases/release.md)手动触发且没有预演模式。
