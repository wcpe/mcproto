# mcproto

[中文文档](https://mcproto.wcpe.top/) · [快速上手](https://mcproto.wcpe.top/#五分钟上手) · [变更记录](CHANGELOG.md)

[![Go Reference](https://pkg.go.dev/badge/github.com/wcpe/mcproto.svg)](https://pkg.go.dev/github.com/wcpe/mcproto)
[![Release](https://img.shields.io/github/v/release/wcpe/mcproto)](https://github.com/wcpe/mcproto/releases)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![Security](https://img.shields.io/badge/security-policy-blue)](SECURITY.md)

mcproto 是 Minecraft Java 版的 Go 协议库。用它查询不同版本的包表、实现登录和配置流程、收发游戏消息，或在本机启动一个可编程的协议测试服。要直接运行无头机器人、控制动作或调度压测，请看 [mcbot](https://github.com/wcpe/mcbot)。

## 五分钟上手

使用 Go 1.22.12 或更高版本。以下示例基于 [v0.17.1](https://github.com/wcpe/mcproto/releases/tag/v0.17.1)，在空目录执行。已有模块只需执行 `go get`。

```sh
go mod init example.org/mcprotodemo
go get github.com/wcpe/mcproto@v0.17.1
```

将下面的程序保存为 `main.go`。它从内嵌数据中查询 1.21.1 的上行自定义消息编号，无需账号或游戏服务器。

```go
package main

import (
	"fmt"

	"github.com/wcpe/mcproto/version"
)

func main() {
	protocol, ok := version.Resolve("1.21.1")
	if !ok {
		panic("不支持的游戏版本")
	}
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		panic(err)
	}
	id, ok := reg.PacketID("play", "toServer", "custom_payload")
	if !ok {
		panic("未找到上行自定义消息")
	}
	fmt.Printf("protocol=%d custom_payload=%#x\n", protocol, id)
}
```

执行 `go run .`，预期输出 `protocol=767 custom_payload=0x12`。编号随协议、状态和方向变化。下一步按[本机会话示例](docs/session/README.md)登录回环测试服，让服务端独立观察第一条游戏消息。

## 版本与能力

| 需要做什么 | 入口 |
| --- | --- |
| 选择协议 | [版本表](docs/protocol/new-version-onboarding.md#版本对照)列出当前源码的 54 个稀疏协议号和 86 个正式版，范围为 Java 1.7.2 至 26.4.1。[mcbot v0.38.0](https://github.com/wcpe/mcbot/releases/tag/v0.38.0) 使用 mcproto v0.17.1。`version.Resolve` 支持精确游戏版本和协议号 |
| 登录和收发数据 | `session` 负责帧、压缩、登录和会话，支持离线模式以及通过在线认证回调完成 session join 和加密登录 |
| 同步坐标和视角 | [移动与位置校正](docs/session/movement.md)说明相对标志、连续传送确认和地面状态上报 |
| 处理配置阶段 | 763 及以前登录后直接进入 play，764（1.20.2）起进入 configuration，766 起支持已知数据包选择 |
| 对接加载器与插件 | `modproto` 提供 Forge FML3、NeoForge 配置协商和 Fabric 通道管理。`session` 负责传输 `custom_payload` |
| 实现协议工具 | `schema` 解释协议数据，`genproto` 提供静态生成的编解码器，[testkit](testkit/) 提供可编程的测试对端 |

普通 Bukkit、Paper 或 Folia 可以接收品牌和通道宣告。加载器画像不安装模组，是否发生专属协商取决于服务端请求。要验证插件业务结果，请使用真实服务器和服务端断言。协议层的发送成功只说明客户端写入过程正常。

`version.Releases()` 可列出所有正式版名称，`version.Describe` 返回能力和降级信息。请按[迁移说明](docs/protocol/new-version-onboarding.md#从旧版范围迁移)选择登录包表和确认格式。原版离线会话、加载器握手和插件业务验收分别记录。

## 文档与协作

- [公开 API](API.md) · [会话与加载器](docs/session/README.md) · [登录、重生与切服](docs/session/lifecycle.md) · [窗口与物品槽位](docs/session/containers.md) · [方块变化与挖掘确认](docs/session/block-events.md) · [实体事件与交互](docs/session/entities.md) · [接入新版本](docs/protocol/new-version-onboarding.md) · [文档索引](docs/README.md)
- [变更记录](CHANGELOG.md) · [手动发布与回退](docs/releases/release.md) · [使用支持](SUPPORT.md)
- [贡献指南](CONTRIBUTING.md) · [行为准则](CODE_OF_CONDUCT.md) · [私密安全报告](SECURITY.md) · [MIT 许可证](LICENSE)
