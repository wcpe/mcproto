// Package data 内嵌全部受支持版本的 protocol.json（embed.FS）。
// 数据基线转换自 minecraft-data（MIT 协议）pc 系数据，
// 之后由本仓自维护差分修正。接入新版本 = 加入新数据文件 + 注册表条目。
package data

import "embed"

//go:embed protos sources.json
var Protos embed.FS

// Versions 是通过稳定发布门的协议号集合。
var Versions = protocolsByStatus(VersionStable)

// GameVersion 是稳定协议号到游戏版本名的映射。
var GameVersion = gameVersionsByStatus(VersionStable)

// PendingVersions 是已导入但尚未进入稳定支持的协议号集合。
var PendingVersions = protocolsByStatus(VersionPending)

// PendingGameVersion 是 pending 协议号到游戏版本名的映射。
var PendingGameVersion = gameVersionsByStatus(VersionPending)
