// Package modproto 提供 mod 加载器协议模拟：通道注册、brand 宣告、
// 登录态插件消息应答与 Forge/Fabric/NeoForge 握手客户端。
//
// 设计目标：让服务器认为客户端安装了指定 mod 集合，用于压测与 mod 服务端
// 交互测试。离线模式专用；在线模式签名流程属正版验证挂点。
package modproto
