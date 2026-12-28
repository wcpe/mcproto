# 安全政策

## 私下报告

登录 GitHub 后使用 [私密漏洞报告](https://github.com/wcpe/mcproto/security/advisories/new)。请勿在公开 issue、PR、提交或 CI 日志中披露未修复问题。若表单无法访问，请先在[仓库安全页](https://github.com/wcpe/mcproto/security)查找 **Report a vulnerability**。仍无法使用时，可在公开讨论中只请求私下联系方式，不要附问题细节。参见 [GitHub 私密报告说明](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/report-privately)。

请提供以下信息，便于维护者判断影响范围。

- mcproto 的版本或提交、Go 版本、游戏版本和协议号。
- 受影响的包、登录模式、协议阶段和数据方向。涉及加载器时注明类型与版本。
- 在隔离环境中观察到的现象、最小复现条件、预期结果和影响。使用合成数据，仅提供必要的脱敏片段。

即使私下报告，也不要上传令牌、密钥、真实账号或 UUID、服务器地址、完整抓包或本机路径。若凭据已经公开，先撤销并轮换，再通知维护者处理残留内容。

## 版本与披露

优先在[最新稳定版](https://github.com/wcpe/mcproto/releases/latest)和 `main` 上确认问题。旧版本请注明最后一个已知正常版本，是否回移修复按影响评估。请与维护者协调披露时间。发布后可查阅[安全公告](https://github.com/wcpe/mcproto/security/advisories)和[变更记录](CHANGELOG.md)。

## 安全使用

- 使用固定的 Go 模块版本，保留 `go.sum`，按[发布说明](docs/releases/release.md)核对实际模块版本及替换。
- 在调用方管理在线认证材料。用本地测试替身验证登录，不将会话内容、认证回调参数或原始网络帧写入公共日志。
- 使用 `testkit` 时优先绑定回环地址，避免向外部网络开放测试服务。
