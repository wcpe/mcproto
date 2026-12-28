# mcproto

高性能、多版本 Minecraft 协议库（Go）。数据驱动 schema 体系覆盖协议号 763-774（1.20.1 → 1.21.11 共 12 个版本），支持离线登录、mod 加载器协商（Forge FML3 / NeoForge / Fabric）与自定义通道扩展，为压测机器人、协议 mock、无头客户端等工具链提供地基。

[![Go Reference](https://pkg.go.dev/badge/github.com/wcpe/mcproto.svg)](https://pkg.go.dev/github.com/wcpe/mcproto)
[![Release](https://img.shields.io/github/v/release/wcpe/mcproto)](https://github.com/wcpe/mcproto/releases)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![Security](https://img.shields.io/badge/security-policy-blue)](SECURITY.md)

## 特性

- **多版本一体**：763/764/765/766/767/768/769/770/771/772/773/774 全协议号内嵌 schema，注册表协商，客户端可按任意受支持版本号握手
- **性能优先**：帧解码零拷贝、移动包快速路径、写合并、无每包反射——热路径编译期直连（protogen 静态生成 + 解释引擎双路径字节级一致性回归）
- **mod 生态**：Forge FML3 完整握手状态机（真机验证）、NeoForge configuration 阶段类型化协商、Fabric 通道同步、modlist 上报与 register/brand 宣告
- **完整登录**：离线登录全实现，正版验证支持 session join、RSA/AES 加密应答，并提供 testkit mock 验证
- **764+ configuration 阶段**：从 1.20.2 起在登录后处理注册表、特性和通道协商，766 起支持已知数据包选择。763（1.20.1）登录后直接进入 play。
- **自定义通道**：custom_payload 双向收发挂点，支持 mod 自定义协议扩展
- **testkit**：可编程假服务器基建——vanilla 登录全放行 + FML3 服务端侧，协议 mock 测试开箱即用

## 项目边界

mcproto 负责协议底层、连接状态、版本数据、加载器协商和协议级 testkit。bot 生命周期、压测编排、场景调度、GUI 和服务端业务判定属于上层应用。客户端收到写入成功不能替代服务端对业务结果的判定。

## 安装

```bash
go get github.com/wcpe/mcproto@latest
```

Go modules 原生以 git tag 为版本，公开仓由 proxy.golang.org 自动索引，无需任何额外 registry。

## 最小用例

```go
package main

import (
	"time"

	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/version"
)

func main() {
	c, err := session.Dial("127.0.0.1:25565", 5*time.Second, 64)
	if err != nil {
		panic(err)
	}
	_, err = session.PerformHandshakeAndLogin(c, session.LoginRequest{
		ProtocolVersion: 763, // 1.20.1
		Address:         "127.0.0.1",
		Port:            25565,
		Username:        "testbot",
	})
	if err != nil {
		panic(err)
	}
	// 进入 play 态——版本无关会话层接管 keepalive/传送确认
	_ = version.NewRegistry()
	// 详见 API.md 与 docs/
}
```

普通 Bukkit/Paper/Folia 不要求加载器握手。客户端应按目标游戏版本选择协议（如 1.21.1 为 767，1.21.11 为 774），不按加载器选协议。进入 play 后用 `modproto.PlayAnnounce` 宣告注册通道和品牌；这不表示服务端安装了模组，也不代表已完成模组专属协商。

mod 客户端模拟（Forge 身份进服）：

```go
req := session.LoginRequest{
	// ...
	AddressSuffix:      "\x00FML3\x00", // forge 客户端身份标记
	LoginPluginHandler: modproto.LoginHandler(profile),
}
```

完整 API 面见 [API.md](API.md)，架构与新版本接入流程见 [docs/](docs/)。

## 文档与协作

- [文档索引](docs/README.md)
- [贡献指南](CONTRIBUTING.md)
- [安全政策](SECURITY.md)
- [支持说明](SUPPORT.md)
- [变更记录](CHANGELOG.md)

## 版本与发布

手动发布：在 Actions 手动运行 `release` 工作流，按上一 tag 以来的 Conventional Commits 推导 SemVer。`feat` 升 minor，`fix` 和 `perf` 升 patch，其余类型不发版，打 tag 并创建 GitHub Release。合并 PR 不会自动发版。消费方应在 `go.mod` 中固定版本号。

## 真实验证矩阵

- Forge 1.20.1（forge-47.3.0）：FML3 握手全序列 + play 宣告，服务器日志 Handshake complete 实证
- NeoForge 21.1.x：configuration 协商 + 进游
- Paper 1.21.11（协议 774）：最新版进游 + 30 bot 规模在线
- 字节级：12 版本 schema 往返一致性回归 + 覆盖审计零盲区

当前稳定版本是 [v0.13.0](https://github.com/wcpe/mcproto/releases/tag/v0.13.0)。协议支持范围和新增版本接入方式以 [变更记录](CHANGELOG.md) 与[版本接入文档](docs/new-version-onboarding.md)为准。

## License

[MIT](LICENSE)
