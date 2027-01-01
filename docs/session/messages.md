---
slug: /session/messages
sidebar_label: 下行消息与文本组件
sidebar_position: 2
---

# 下行消息与文本组件

`session.VersionedConn.DecodeMessage` 只解释 play 阶段的服务端下行包。先由 `HandleFrame` 取得语义包名，对未消费的数据传入**去掉包号**的包体。每次调用独立读一帧，不等待响应，也不维护历史。

```go
msg, known, err := conn.DecodeMessage(name, body, false)
if known && err == nil && !msg.Filtered {
    // 使用 msg.Kind、msg.Packet 和 msg.Text，不要把消息原文写进日志。
}
```

`known=false` 表示其他包。已识别的消息如果截断、尾部多余、组件格式错误或超过 1 MiB，返回 `known=true` 和错误，不返回部分正文。只在需要读取正文组件时将最后一个参数设为 `true`，此时 `Component` 是独立的 JSON 数据。老版本保留 JSON 正文，新版把匿名 NBT 转成 JSON 值，普通字符串表示为 JSON 字符串。不会附带包头、签名、聊天者标识和装饰中的名称。正文自身仍可能包含私人内容和交互元数据。

| 下行包 | `Kind` | 使用的正文 |
| --- | --- | --- |
| `player_chat` | `chat` | 优先取 `unsignedChatContent`，缺省时将 `plainMessage` 按字面处理。服务端指定部分或全部过滤时 `Filtered=true`，省略文本和组件 |
| `profileless_chat` | `chat` | 代发消息的 `message` |
| `system_chat` | `system` 或 `action_bar` | `content`，按 `isActionBar` 区分 |
| `action_bar` | `action_bar` | `text` |

`Packet` 保留上表中的包名。纯文本按顺序拼接字面值、组件列表和嵌套的 `extra`。没有语言资源时，翻译组件采用键名和有序参数，例如 `key(甲, 4, 乙)`，没有参数就保留键名。JSON 数字保留原文。NBT 混合列表会解开元素的空键包装，整型数组按参数顺序读取。这个转换只作用于 `Text`，按需返回的 `Component` 仍保留原组件结构。

样式、悬停和点击内容不拼入正文。未知组件只保留其可读的 `extra`，空字符串和空复合组件返回空文本。`Literal` 仅在所有节点均为字面文本及其组合时为真。JSON 根值 `null` 和已声明存在但只含结束标签的 NBT 显示组件都会返回错误，避免误用原始聊天。此接口不验证聊天签名，也不渲染语言包或聊天装饰。

旧版 `chat` 包按 `position` 区分普通聊天、系统消息和动作栏。没有位置字段时归类为 `MessageChat`。1.19 的 `system_chat` 使用数字类型，1.19.1 起使用叠加标志。发送无签名消息还取决于服务端策略。

## 样本与兼容边界

[手写对端样本](https://github.com/wcpe/mcproto/blob/main/session/message_test.go) 对照 Java 版 1.20.1、1.21.1 服务端的 `ClientboundPlayerChatPacket`、`ClientboundDisguisedChatPacket`、`ClientboundSystemChatPacket` 和 `ClientboundSetActionBarTextPacket`。测试直接构造 play 下行字节，不使用库内编码器生成预期值。

| 协议 | 玩家聊天 / 代发 / 系统 / 动作栏包号 | 覆盖 |
| --- | --- | --- |
| 763 | `0x35 / 0x1b / 0x64 / 0x46` | JSON 串、字面玩家消息、无签名显示内容、组件数组、中文及嵌套翻译 |
| 767 | `0x39 / 0x1e / 0x6c / 0x4c` | 匿名 NBT 字符串和复合标签、Java 修改版 UTF-8、混合列表和数字参数、历史签名、过滤掩码、注册表引用及内联聊天类型 |

`TestDecodeMessageServerComponents` 另用 Paper 1.21.1 的 `ComponentSerialization.CODEC`、`NbtOps` 和 `NbtIo.writeAnyTag` 生成独立组件字节，覆盖混合 `extra`、翻译参数及大整数。所有样本使用合成内容。

763–774 的内置定义另有合成包体回归，覆盖 765 的 JSON 到 NBT 切换、767 的聊天类型引用和 770 的玩家聊天全局索引。该覆盖不代表每个版本都跑过真实服务器。

这是新增的会话入口。沿用原有 `HandleFrame` 和 `DecodeClientbound` 的调用方无需改动，回退旧版时须去掉对新符号的引用。通用解释器现在拒绝负数组计数、负注册表引用，以及 `option` 已标记存在但内容为 `TAG_End` 的 `anonymousNbt`。消息观察请仅使用完整解码成功的结果。
