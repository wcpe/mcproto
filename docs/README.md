---
slug: /contents
sidebar_label: 全部文档
sidebar_position: 2
---

# mcproto 文档

[在线阅读](https://mcproto.wcpe.top/) · [mcbot 文档](https://mcbot.wcpe.top/)

| 想完成的任务 | 从这里开始 |
| --- | --- |
| 查询稀疏版本、能力和包 ID | [最小示例](../README.md#五分钟上手) · [版本对照](protocol/new-version-onboarding.md#版本对照) |
| 运行回环登录、配置和自定义消息 | [本机会话示例](session/README.md) · [加载器画像](session/README.md#加载器画像) |
| 核对方块变化、挖掘和放置请求 | [方块变化与挖掘确认](session/block-events.md) |
| 核对实体生成、传送、批量移除和交互反馈 | [实体事件与交互](session/entities.md) |
| 核对容器点击、光标回写与窗口重同步 | [窗口与物品槽位](session/containers.md) |
| 区分登录、进入世界、重生和普通传送 | [连接阶段与重配置](session/lifecycle.md) |
| 上报移动、解析相对视角和确认连续传送 | [移动与位置校正](session/movement.md) |
| 读取聊天、系统消息和动作栏 | [下行消息与文本组件](session/messages.md) |
| 核对插件询问、配置协商、频道公告与重配置 | [插件消息与频道](session/plugin-messages.md) |
| 找到合适的 Go 包 | [公开 API](../API.md) · [Go Reference](https://pkg.go.dev/github.com/wcpe/mcproto) |
| 定位连接问题或反馈缺陷 | [使用支持](../SUPPORT.md) · [私密安全报告](../SECURITY.md) |
| 接入协议、生成静态代码 | [新版本接入流程](protocol/new-version-onboarding.md) · [包边界与性能要求](development/CONVENTIONS.md) |
| 了解版本变化或回退 | [变更记录](../CHANGELOG.md) · [发布说明](releases/release.md) |
| 贡献代码、测试或文档 | [贡献指南](../CONTRIBUTING.md) · [行为准则](../CODE_OF_CONDUCT.md) · [代理协作](../AGENTS.md) |
| 回收测试产物和限制构建并行度 | [测试产物管理](development/test-artifacts.md) |

需要机器人行为、IPC 或压测调度时，请看 [mcbot](https://github.com/wcpe/mcbot)。本库的 `testkit` 用于协议测试。服务器插件的业务断言由真实服务器或外部测试框架负责。
