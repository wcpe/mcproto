package profile

// ResourcePackUUID 表示资源包请求和状态回报携带独立标识。
func ResourcePackUUID(p int32) bool { return p >= 765 }

// ByteComponentCount 表示组件槽位的数量仍为有符号单字节。
func ByteComponentCount(p int32) bool { return p == 766 }

// RelativeRotation 表示单独的视角包逐轴携带相对标志。
func RelativeRotation(p int32) bool { return p >= 773 }

// ParticlePreference 表示客户端偏好携带粒子显示等级。
func ParticlePreference(p int32) bool { return p >= 768 }

// NamespacedChannels 表示使用命名空间插件频道。
func NamespacedChannels(p int32) bool { return p >= 393 }

// PlayerListOrder 表示玩家列表包含排序操作。
func PlayerListOrder(p int32) bool { return p >= 768 }

// PlayerListHat 表示玩家列表包含帽子显示操作。
func PlayerListHat(p int32) bool { return p >= 769 }

// HatAfterOrder 表示玩家列表的帽子标志位排列在排序标志之后。
func HatAfterOrder(p int32) bool { return p >= 778 }

// CraftRequest 表示配方书支持主动合成请求。
func CraftRequest(p int32) bool { return p >= 338 }

// NumericRecipe 表示合成请求使用数字而非字符串标识。
func NumericRecipe(p int32) bool { return p >= 338 && p < 393 || p >= 768 }

// KnownPacksV2 表示配置阶段的已知数据包请求采用新版包号。
func KnownPacksV2(p int32) bool { return p >= 777 }

// VarIntKeepAlive 表示心跳编号采用变长整数。
func VarIntKeepAlive(p int32) bool { return p >= 47 && p < 340 }

// AuthenticationFlag 表示登录请求显式声明是否进行会话认证。
func AuthenticationFlag(p int32) bool { return p >= 766 }

// LoginCookie 表示登录阶段允许服务端询问 Cookie。
func LoginCookie(p int32) bool { return p >= 766 }

// StepTiming 表示分步移动带有立即开始标志及同步头部偏航角。
func StepTiming(p int32) bool { return p >= 778 }
