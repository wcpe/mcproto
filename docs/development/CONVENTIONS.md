---
slug: /conventions
sidebar_label: 编码规范
sidebar_position: 1
---

# 编码与协作规范

## 提交信息

- 格式 `<type>(<scope>): <中文描述>`，结尾不加句号；type 用英文小写（feat/fix/refactor/docs/chore/test/build/ci/perf），scope 为包名（wire/session/schema/genproto/data/testkit/version/modproto）
- 正文中文，空行分隔，写为什么改与改动要点
- 禁止 AI 署名与工具水印。使用本地已配置的 Git 作者身份，不在文档中填写个人邮箱

## 分包规则

- `internal/wire` 处理 VarInt、分帧和压缩，`internal/nbt` 处理 NBT。避免依赖会话和应用层。
- `data` 维护内嵌定义与实体表。`schema` 解析类型、维护包表、执行解释编解码。`version` 组合二者提供版本选择与装载。
- `genproto` 维护静态注册表和跨版本接口。`genproto/p<协议号>` 由 `cmd/protogen` 生成。
- `session` 负责连接、状态迁移和协议操作，使用 `schema`、`genproto` 及内部读写实现。`Conn` 和 `VersionedConn` 的方法留在本包，按职责分文件。
- `modproto` 负责加载器画像和消息协商，通过回调与会话对接。`testkit` 提供独立的测试对端。
- 依赖保持单向，库不反向依赖 `cmd/` 或机器人应用。新增包时说明现有包无法承载的独立职责。导出边界见 [API.md](../../API.md)。

## 性能纪律

- 热路径（每包/每 tick）禁止反射查找；编译期可见 API 必须静态调用
- 编解码缓冲区复用（sync.Pool），禁止每包分配新大缓冲
- 性能敏感改动必须附基准对比（BenchmarkXxx 前后数字）

## 测试纪律

- 真实行为断言：字节级对照、真机连接验证；禁止仅用自身编码和解码结果相互验证
- schema 录入必须带与参考数据源的交叉对照测试

## 入库禁令

- 禁止过程性文档/计划/验收证据/截图入库；一律 .tmp/ 或库外
- 禁止密钥、内网地址、本机绝对路径入库
- 豁免：长期文档（README/docs/CHANGELOG）、规则、静态测试夹具

## PR 工作流

- 除首提交与纯文档/版本 bump 外一律走 PR；squash 合并，标题手写带 `(#n)`，正文纯文本覆盖全部实质提交
- 合并前必查 rebase 净 diff；合并后清理远程分支
- 审查三轮修复三轮；High/Critical 清零才可合并
