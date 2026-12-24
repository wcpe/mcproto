# 编码与协作规范

## 提交信息

- 格式 `<type>(<scope>): <中文描述>`，结尾不加句号；type 用英文小写（feat/fix/refactor/docs/chore/test/build/ci/perf），scope 为包名（wire/session/schema/codec/data/packet/version/modproto）
- 正文中文，空行分隔，写为什么改与改动要点
- 禁止 AI 署名与工具水印；作者身份 wxys233 <1837019522@qq.com>

## 分包规则

- `wire`：版本无关字节层——varint、framing、压缩；不得 import 上层
- `session`：连接与状态机；只依赖 wire/packet，不依赖具体版本 data
- `schema`：协议 schema 格式、加载、校验、解释引擎；纯数据逻辑零网络依赖
- `codec`：编解码执行层（解释引擎桥接 + 静态代码生成器）；生成器只放 cmd/protogen
- `data`：内嵌版本 schema 数据，只读资产，禁止业务逻辑
- `packet`：通用包表示与热路径强类型包；零依赖叶子包
- `version`：版本注册表、协商、差分合并
- `modproto`：mod 通道与加载器握手，依赖 session/packet
- 依赖方向单向：wire ← session ← {codec, version, modproto} ← 应用方；禁止反向与环
- 新包立项必须在 PR 描述论证：现有包为什么放不下
- 包边界即目录；同一包内按职责分文件是 Go 惯例。`Conn`/`VersionedConn` 的方法必须留在 `session`（Go 方法接收者约束），不为其机械拆子包；仅无接收者的独立组件才考虑独立包或 `internal`

## 性能纪律

- 热路径（每包/每 tick）禁止反射查找；编译期可见 API 必须静态调用
- 编解码缓冲区复用（sync.Pool），禁止每包分配新大缓冲
- 性能敏感改动必须附基准对比（BenchmarkXxx 前后数字）

## 测试纪律

- 真实行为断言：字节级对照、真机连接验证；禁止自回声显式自欺测试
- schema 录入必须带与参考数据源的交叉对照测试

## 入库禁令

- 禁止过程性文档/计划/验收证据/截图入库；一律 .tmp/ 或库外
- 禁止密钥、内网地址、本机绝对路径入库
- 豁免：长期文档（README/docs/CHANGELOG）、规则、静态测试夹具

## PR 工作流

- 除首提交与纯文档/版本 bump 外一律走 PR；squash 合并，标题手写带 `(#n)`，正文纯文本覆盖全部实质提交
- 合并前必查 rebase 净 diff；合并后清理远程分支
- 审查三轮修复三轮；High/Critical 清零才可合并
