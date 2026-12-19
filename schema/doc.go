// Package schema 实现数据驱动的协议 schema 体系：
// 协议定义即数据（各版本 protocol.json），本包负责 schema 的
// 解析、校验与解释执行（编解码）。
//
// schema 词汇与 minecraft-data（MIT）的 protocol.json 对齐——
// 接入新版本等价于录入数据文件，引擎不变。类型代数：
// 原生标量（bool/u8/../varint/varlong/string/buffer/UUID/nbt），
// 结构容器 container，参数化构造子 array/switch/option/bitfield/
// mapper/count/entityMetadataLoop/registryEntryHolder 等。
package schema
