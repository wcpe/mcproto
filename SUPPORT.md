# mcproto 使用支持

## 常见问题

| 现象 | 先检查 |
| --- | --- |
| 无法装载版本 | 对照[版本表](docs/protocol/new-version-onboarding.md#版本对照)。用 `go list -m github.com/wcpe/mcproto` 检查实际模块版本，用 `go env GOWORK` 排查本地替换 |
| 包 ID 不符或查询为空 | 同时核对协议号、状态和方向。参考[离线查包](README.md#五分钟上手)。静态表还需导入目标生成包，见 [API](API.md) |
| 登录后卡住或被踢出 | 区分登录成功和配置完成。764 起需处理配置流程，进入 play 后需持续读取并处理心跳和传送。先跑[本机示例](docs/session/README.md) |
| 画像生效但收不到模组消息 | 区分品牌宣告、通道注册与加载器握手，检查服务端是否实现该插件通道及消息格式 |
| 需要控制机器人动作或判断业务成功 | 机器人操作见 [mcbot](https://github.com/wcpe/mcbot)，插件效果以服务端可观察结果为准 |

## 提交问题

使用[问题模板](https://github.com/wcpe/mcproto/issues/new/choose)选择缺陷、需求、文档或使用问题。请给出模块与 Go 版本、游戏版本与协议号、服务器类型、登录模式、最小示例和实际结果。涉及编解码时注明状态、方向、包名及必要的脱敏字节片段。

不要粘贴凭据、账号、UUID、真实地址、本机路径或原始抓包。安全问题请按[安全政策](SECURITY.md)私密报告，提交修复请看[贡献指南](CONTRIBUTING.md)。
