# mcproto 公开 API 面

## 公开包（消费方可依赖）

- `session` — 连接生命周期、登录流程、版本无关会话与原版 serverbound 操作面（bot/工具的主要入口）
- `schema` — 类型系统与注册表（解码值形态、LookupDir 查询）
- `version` — 协议版本注册表与协商
- `data` — 内嵌版本数据与版本清单（只读资产）

## 内部包（internal/，不对外承诺）

- `internal/wire` — varint/framing/压缩编解码实现细节
- `internal/nbt` — NBT 网络形编解码实现细节

## 生成代码归属

protogen 生成的静态 codec 必须落在本模块内（packet/ 包），
因为静态编码器引用 internal/wire——这是 internal 边界的设计推论：
高性能路径作为库的一部分发布，消费方引用 mcproto/packet 而非自行生成。

## 演进纪律

公开包新增导出符号即 API 承诺；内部包随时可重构。
发 v1 tag 前公开面只允许收窄不允许放宽。
