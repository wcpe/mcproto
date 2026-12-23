package version

import (
	"strconv"
	"strings"

	"github.com/wcpe/mcproto/data"
)

// 同一协议号对应多个补丁版本，服务端配置可能使用其中任一名称。
var protocolByName = func() map[string]int32 {
	out := map[string]int32{
		"1.20": 763, "1.20.3": 765, "1.20.5": 766, "1.21": 767,
		"1.21.2": 768, "1.21.7": 772, "1.21.9": 773,
	}
	for protocol, name := range data.GameVersion {
		out[name] = protocol
		out[strconv.Itoa(int(protocol))] = protocol
	}
	return out
}()

// Resolve 精确匹配游戏版本或协议号。未知值由调用方报错，避免发起错误版本的登录。
func Resolve(name string) (int32, bool) {
	p, ok := protocolByName[strings.TrimSpace(name)]
	return p, ok
}
