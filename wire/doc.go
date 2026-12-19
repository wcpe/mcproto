// Package wire 实现 Minecraft 协议的字节层：
// varint/varlong 编解码、顺序读写器、包 framing 与压缩阈值协商。
// 本层版本无关，全部协议号共用；热路径零分配设计，
// 读写器配合池化复用（sync.Pool）支撑每连接高吞吐。
package wire
