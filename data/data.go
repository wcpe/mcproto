// Package data 内嵌全部受支持版本的 protocol.json（embed.FS）。
// 数据基线转换自 minecraft-data（MIT 协议）pc 系数据，
// 之后由本仓自维护差分修正。接入新版本 = 加入新数据文件 + 注册表条目。
package data

import "embed"

//go:embed protos
var Protos embed.FS

// Versions 受支持协议号清单（763-774 全量）。
var Versions = []int32{763, 764, 765, 766, 767, 768, 769, 770, 771, 772, 773, 774}

// GameVersion 协议号对应游戏版本名。
var GameVersion = map[int32]string{
	763: "1.20.1", 764: "1.20.2", 765: "1.20.4", 766: "1.20.6",
	767: "1.21.1", 768: "1.21.3", 769: "1.21.4", 770: "1.21.5",
	771: "1.21.6", 772: "1.21.8", 773: "1.21.10", 774: "1.21.11",
}
