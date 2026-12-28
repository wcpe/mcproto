# 变更记录

本文件记录 mcproto 的公开行为、协议覆盖和兼容影响。开发中的内容放在 Unreleased，版本号只在正式 tag 创建时确定。

## Unreleased

- 暂无已合并但未发布的变更。

## [v0.13.0](https://github.com/wcpe/mcproto/releases/tag/v0.13.0)（2026-12-25）

- 补齐 Forge FML3、NeoForge configuration 和 Fabric 通道协商路径。
- 增加普通 Paper、Folia 风格服务器的客户端画像兼容验收，明确普通服务端不要求加载器握手。
- 扩展版本映射和 configuration 阶段处理，覆盖协议号 763 到 774。
- 增加真实服务端与 testkit 的登录、通道、品牌和持续在线验证。

## [v0.12.0](https://github.com/wcpe/mcproto/releases/tag/v0.12.0)（2026-12-24）

- 补齐原版 serverbound 操作面和在线验证支撑。
- 增加 session 登录、加密、压缩、窗口和常用动作的公开封装。

## [v0.11.0](https://github.com/wcpe/mcproto/releases/tag/v0.11.0)（2026-12-20）

- 扩展静态 codec 生成器对原生数组、可选项和嵌套数组的覆盖。
- 增加生成结果与解释引擎的字节级一致性回归。

## [v0.10.1](https://github.com/wcpe/mcproto/releases/tag/v0.10.1)（2026-12-20）

- 修正 NeoForge `register` 协商的编码错位，并补充不兼容场景的真实验证。

更早版本请查看 [GitHub Releases](https://github.com/wcpe/mcproto/releases)。
