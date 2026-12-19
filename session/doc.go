// Package session 提供 Minecraft 协议连接的会话层：
// TCP 连接生命周期管理、写队列关闭语义、握手/登录状态机、
// 离线登录流程与 play 态在线保持（keepalive/传送确认）。
//
// 分层位置：之下是 wire（字节编解码与 framing），之上是
// version（多版本包 ID 差分）与 modproto（mod 通道）。
// 会话层不感知具体版本——版本相关包 ID 以可注入表形式传入。
package session
