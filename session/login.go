package session

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/wcpe/mcproto/internal/wire"
	layout "github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
	"github.com/wcpe/mcproto/version"
)

// 登录流程（离线模式先行）。
// 多版本使用 LoginIDsFromRegistry 注入握手和登录包编号，字段由 LoginProfileFor 选择。
//
// 正版验证/加密（encryption request/response、session server join、
// AES/CFB8 流加密）由 OnlineModeAuthenticator 挂点驱动；离线压测不配置，
// 收到加密请求即明确报错。加密本身在 Conn 层完成（见 conn.go）。

// LoginRequest 描述一次进服请求。
type LoginRequest struct {
	ProtocolVersion int32
	Address         string // 握手包中宣告的地址（BC/代理转发依赖它路由）
	Port            uint16
	Username        string
	// LoginPluginHandler 登录态插件请求应答挂点（mod 握手用）。
	// nil 则统一以不理解拒绝（vanilla 语义）。
	// 返回 understood=false 时仅回复关联编号和拒绝标志，不携带数据。
	LoginPluginHandler func(messageID int32, channel string, data []byte) (responseData []byte, understood bool)
	// AddressSuffix 握手地址后缀（如 "\x00FML3\x00" mod 客户端身份标记）。
	// 空串为纯 vanilla 身份。
	AddressSuffix string
	// OnlineMode 正版验证挂点；nil 表示离线（收到加密请求即报错）。
	OnlineMode OnlineModeAuthenticator
	// Profile 覆盖按协议号推导的登录布局。版本 manifest 已知布局时由调用方注入，
	// 未设置时使用 LoginProfileFor 的稳定版本规则。
	Profile *LoginProfile
	// PacketIDs 覆盖登录阶段包 ID。为空时按稳定协议清单加载，显式编号供自定义注册表使用。
	PacketIDs *LoginPacketIDs
}

// LoginPacketIDs 是登录阶段按语义包名解析出的包 ID。
type LoginPacketIDs struct {
	ServerboundHandshake      int32
	ServerboundLoginStart     int32
	ClientboundDisconnect     int32
	ClientboundEncryptionReq  int32
	ClientboundSuccess        int32
	ClientboundSetCompression int32
	ClientboundPluginRequest  int32
	ClientboundCookieRequest  int32
	ClientboundApplyOptions   int32
	ServerboundEncryptionResp int32
	ServerboundPluginResponse int32
	ServerboundAcknowledged   int32
	ServerboundCookieResponse int32
	ServerboundOptionsApplied int32
}

// LoginIDs763 返回 1.20.1 的登录包 ID 兼容默认。
func LoginIDs763() LoginPacketIDs {
	return LoginPacketIDs{
		ClientboundDisconnect:     cbLoginDisconnect,
		ClientboundEncryptionReq:  cbLoginEncryptionReq,
		ClientboundSuccess:        cbLoginSuccess,
		ClientboundSetCompression: cbLoginSetCompression,
		ClientboundPluginRequest:  cbLoginPluginRequest,
		ClientboundCookieRequest:  cbLoginCookieRequest,
		ClientboundApplyOptions:   -1,
		ServerboundEncryptionResp: 0x01,
		ServerboundPluginResponse: sbLoginPluginResponse,
		ServerboundAcknowledged:   sbLoginAcknowledged,
		ServerboundCookieResponse: sbLoginCookieResponse,
		ServerboundOptionsApplied: -1,
	}
}

// LoginIDsFromRegistry 从 schema 的登录阶段语义包名构造包 ID。
// 旧版缺少 plugin/cookie 包时将可选字段设为 -1，调用方不得发送它们。
func LoginIDsFromRegistry(reg *schema.Registry, protocol int32) (LoginPacketIDs, error) {
	if reg == nil {
		return LoginPacketIDs{}, fmt.Errorf("协议 %d 缺少 schema 注册表", protocol)
	}
	// 未绑定版本的自定义表仍可显式选版，内嵌表的包号不能跨协议复用。
	if !payloadRegistry(reg, protocol) {
		return LoginPacketIDs{}, ErrPayloadProtocol
	}
	lookup := func(direction, name string) (int32, error) {
		id, ok := reg.PacketID("login", direction, name)
		if !ok {
			return 0, fmt.Errorf("协议 %d 缺少 login.%s %s", protocol, direction, name)
		}
		return id, nil
	}
	optional := func(direction, name string) int32 {
		id, ok := reg.PacketID("login", direction, name)
		if !ok {
			return -1
		}
		return id
	}
	handshake, ok := reg.PacketID("handshake", "toServer", "set_protocol")
	if !ok {
		return LoginPacketIDs{}, fmt.Errorf("协议 %d 缺少 handshake.toServer set_protocol", protocol)
	}
	loginStart, err := lookup("toServer", "login_start")
	if err != nil {
		return LoginPacketIDs{}, err
	}
	disconnect, err := lookup("toClient", "disconnect")
	if err != nil {
		return LoginPacketIDs{}, err
	}
	encryptionReq, err := lookup("toClient", "encryption_begin")
	if err != nil {
		return LoginPacketIDs{}, err
	}
	success, err := lookup("toClient", "success")
	if err != nil {
		return LoginPacketIDs{}, err
	}
	compress := optional("toClient", "compress")
	encryptionResp, err := lookup("toServer", "encryption_begin")
	if err != nil {
		return LoginPacketIDs{}, err
	}
	return LoginPacketIDs{
		ServerboundHandshake: handshake, ServerboundLoginStart: loginStart,
		ClientboundDisconnect:     disconnect,
		ClientboundEncryptionReq:  encryptionReq,
		ClientboundSuccess:        success,
		ClientboundSetCompression: compress,
		ClientboundPluginRequest:  optional("toClient", "login_plugin_request"),
		ClientboundCookieRequest:  optional("toClient", "cookie_request"),
		ClientboundApplyOptions:   optional("toClient", "apply_options"),
		ServerboundEncryptionResp: encryptionResp,
		ServerboundPluginResponse: optional("toServer", "login_plugin_response"),
		ServerboundAcknowledged:   optional("toServer", "login_acknowledged"),
		ServerboundCookieResponse: optional("toServer", "cookie_response"),
		ServerboundOptionsApplied: optional("toServer", "options_applied"),
	}, nil
}

// LoginUUIDMode 描述登录包中的 UUID 表示方式。
type LoginUUIDMode uint8

const (
	// LoginUUIDNone 表示该字段不存在。
	LoginUUIDNone LoginUUIDMode = iota
	// LoginUUIDString 表示 UUID 以字符串编码。
	LoginUUIDString
	// LoginUUIDRaw 表示 UUID 以 16 字节编码。
	LoginUUIDRaw
)

// LoginProfile 描述一个协议版本的登录包布局。
// 该结构只表达登录阶段差异，包 ID 仍由 schema 注册表负责。
type LoginProfile struct {
	LoginStartHasSignature  bool
	LoginStartHasUUID       bool
	LoginStartUUIDRequired  bool
	LoginSuccessUUID        LoginUUIDMode
	LoginSuccessProperties  bool
	LoginSuccessStrictError bool
	LoginSuccessSessionID   bool
	LoginSuccessOptions     bool
}

// LoginProfileFor 返回协议版本的登录布局。
// 1.19、1.19.1/2 的登录开始包在用户名后有签名选项，1.19.1 才增加 UUID 选项。
// 登录成功包从 1.16 起使用原始 UUID，1.19 起增加 properties。
func LoginProfileFor(protocol int32) LoginProfile {
	f := layout.For(protocol)
	p := LoginProfile{
		LoginSuccessUUID: LoginUUIDRaw, LoginSuccessProperties: f.ProfileProperties,
		LoginStartHasSignature: f.LoginSignature, LoginStartHasUUID: f.OptionalUUID || f.Configuration,
		LoginStartUUIDRequired: f.Configuration, LoginSuccessStrictError: f.StrictErrors,
		LoginSuccessSessionID: f.SessionID, LoginSuccessOptions: f.LoginOptions,
	}
	if f.StringUUID {
		p.LoginSuccessUUID = LoginUUIDString
	}
	return p
}

// login 阶段 clientbound 包 ID（763 基线）。
const (
	cbLoginDisconnect     = 0x00
	cbLoginEncryptionReq  = 0x01
	cbLoginSuccess        = 0x02
	cbLoginSetCompression = 0x03
	cbLoginPluginRequest  = 0x04
	cbLoginCookieRequest  = 0x05
	sbLoginPluginResponse = 0x02
	sbLoginAcknowledged   = 0x03
	sbLoginCookieResponse = 0x04
)

var ErrLoginDisconnected = errors.New("服务器在登录阶段断开连接")

// LoginResult 登录成功信息。
type LoginResult struct {
	Username string
	UUID     [16]byte
	Options  byte
}

// 仅缓存成功解析出的编号。缺少可选包时保留 -1，不让相邻版本的同号包参与分派。
var defaultLoginIDs sync.Map

func loginPacketIDs(req LoginRequest) (LoginPacketIDs, error) {
	if req.PacketIDs != nil {
		return *req.PacketIDs, nil
	}
	p := req.ProtocolVersion
	if ids, ok := defaultLoginIDs.Load(p); ok {
		return ids.(LoginPacketIDs), nil
	}
	reg, err := version.NewRegistry().Load(p)
	if err != nil {
		return LoginPacketIDs{}, err
	}
	ids, err := LoginIDsFromRegistry(reg, p)
	if err == nil {
		defaultLoginIDs.Store(p, ids)
	}
	return ids, err
}

// PerformHandshakeAndLogin 在已建立的 Conn 上执行握手和登录。
// 763 及以前成功后进入 play，764 起还需调用 TraverseConfiguration 完成配置。
func PerformHandshakeAndLogin(c *Conn, req LoginRequest) (*LoginResult, error) {
	ids, err := loginPacketIDs(req)
	if err != nil {
		return nil, err
	}
	if err := c.changePhase(req.ProtocolVersion, StateHandshake, StateLogin, nil); err != nil {
		return nil, err
	}
	profile := LoginProfileFor(req.ProtocolVersion)
	if req.Profile != nil {
		profile = *req.Profile
	}

	// 1. 握手包（serverbound handshake 0x00）
	hw := wire.NewWriterCap(64)
	hw.VarInt(ids.ServerboundHandshake)
	hw.VarInt(req.ProtocolVersion)
	hw.String(req.Address + req.AddressSuffix)
	hw.Uint16(req.Port)
	hw.VarInt(2) // next state: login
	if err := c.Send(hw.Bytes()); err != nil {
		return nil, fmt.Errorf("发送握手包失败: %w", err)
	}

	// 2. 登录开始（serverbound login start 0x00：username + 可选 UUID）
	if err := c.Send(encodeLoginStartWithID(ids.ServerboundLoginStart, req.Username, profile)); err != nil {
		return nil, fmt.Errorf("发送登录开始失败: %w", err)
	}

	// 3. 登录应答循环：直到 login success 或 disconnect
	buf := make([]byte, 8192)
	pendingCompression := -1
	// 26.4 起阈值只用于准备。两种确认均按原来的帧格式写完，之后才可使用新格式。
	ackOptions := func(id int32, options byte) error {
		const compression = 0x02
		if options & ^byte(compression) != 0 {
			return fmt.Errorf("尚不支持该登录连接选项")
		}
		if options&compression != 0 && pendingCompression < 0 {
			return fmt.Errorf("启用压缩前未收到有效阈值")
		}
		if err := c.SendSync(wire.AppendVarInt(nil, id)); err != nil {
			return err
		}
		if options&compression != 0 {
			c.SetCompression(pendingCompression)
		}
		return nil
	}
	for {
		frames, err := c.readFrames(buf, true)
		if err != nil {
			return nil, fmt.Errorf("登录阶段读取失败: %w", err)
		}
		for _, frame := range frames {
			r := wire.NewReader(frame)
			id := r.VarInt()
			if r.Err() != nil {
				return nil, r.Err()
			}
			// 可选包使用 -1 表示不存在。必须先拒绝负包号，避免误入缺项的分支。
			if id < 0 {
				return nil, &PayloadError{req.ProtocolVersion, StateLogin, ErrPayloadMalformed}
			}
			switch id {
			case ids.ClientboundDisconnect:
				c.shutdown()
				// 登录态断开原因在新协议仍是 JSON 字符串，配置态与游玩态才使用网络 NBT。
				reason := r.String(262144)
				return nil, fmt.Errorf("%w: %s", ErrLoginDisconnected, reason)
			case ids.ClientboundEncryptionReq:
				if err := handleEncryptionRequest(c, r, req, ids.ServerboundEncryptionResp); err != nil {
					return nil, err
				}
			case ids.ClientboundSetCompression:
				threshold := r.VarInt()
				if r.Err() != nil || r.Remaining() != 0 {
					return nil, fmt.Errorf("登录压缩阈值载荷无效")
				}
				if profile.LoginSuccessOptions {
					pendingCompression = int(threshold)
				} else {
					c.SetCompression(int(threshold))
				}
			case ids.ClientboundApplyOptions:
				if ids.ClientboundApplyOptions < 0 || ids.ServerboundOptionsApplied < 0 {
					return nil, fmt.Errorf("协议 %d 收到未注册 apply_options", req.ProtocolVersion)
				}
				options := r.Byte()
				if r.Err() != nil || r.Remaining() != 0 {
					return nil, fmt.Errorf("登录 apply_options 载荷无效")
				}
				if err := ackOptions(ids.ServerboundOptionsApplied, options); err != nil {
					return nil, fmt.Errorf("发送 options_applied 失败: %w", err)
				}
			case ids.ClientboundPluginRequest:
				if ids.ClientboundPluginRequest < 0 || ids.ServerboundPluginResponse < 0 {
					return nil, fmt.Errorf("协议 %d 收到未注册 login plugin request", req.ProtocolVersion)
				}
				msgID := r.VarInt()
				channel, data, err := readPluginPayload(r, req.ProtocolVersion, StateLogin)
				if err != nil {
					return nil, err
				}
				var respData []byte
				understood := false
				if req.LoginPluginHandler != nil {
					respData, understood = req.LoginPluginHandler(msgID, channel, data)
				}
				if !understood {
					respData = nil
				} else if len(respData) > MaxLoginPayloadBytes {
					return nil, &PayloadError{req.ProtocolVersion, StateLogin, ErrPayloadTooLarge}
				}
				resp := wire.NewWriterCap(len(respData) + 16)
				resp.VarInt(ids.ServerboundPluginResponse)
				resp.VarInt(msgID)
				resp.Bool(understood)
				if understood {
					resp.Write(respData)
				}
				if err := c.Send(resp.Bytes()); err != nil {
					return nil, &PayloadError{req.ProtocolVersion, StateLogin, err}
				}
			case ids.ClientboundCookieRequest:
				if !layout.LoginCookie(req.ProtocolVersion) {
					return nil, fmt.Errorf("协议 %d 不支持登录 cookie_request", req.ProtocolVersion)
				}
				cookie := r.String(32767)
				if r.Err() != nil || r.Remaining() != 0 {
					return nil, fmt.Errorf("登录 cookie_request 载荷无效")
				}
				resp := wire.NewWriterCap(len(cookie) + 8)
				if ids.ServerboundCookieResponse < 0 {
					return nil, fmt.Errorf("协议 %d 缺少 login cookie_response", req.ProtocolVersion)
				}
				resp.VarInt(ids.ServerboundCookieResponse)
				resp.String(cookie)
				resp.Bool(false)
				if err := c.Send(resp.Bytes()); err != nil {
					return nil, err
				}
			case ids.ClientboundSuccess:
				// 同批后续帧是 play/configuration 态流量——回吐防吞
				//（服务器常把 login success 与首批数据同段 flush）。
				res, err := readLoginSuccessWithProfile(r, profile)
				if err != nil {
					return nil, err
				}
				next := StatePlay
				var ack []byte
				if layout.For(req.ProtocolVersion).Configuration {
					// 764+（1.20.2+）须回 login acknowledged（serverbound 0x03 空体）
					// 服务器才切入 configuration 阶段——缺它则双方互等死锁。
					if ids.ServerboundAcknowledged < 0 {
						return nil, fmt.Errorf("协议 %d 缺少 login acknowledged", req.ProtocolVersion)
					}
					next = StateConfiguration
					if profile.LoginSuccessOptions {
						if err := ackOptions(ids.ServerboundAcknowledged, res.Options); err != nil {
							return nil, fmt.Errorf("发送 login acknowledged 失败: %w", err)
						}
					} else {
						ack = wire.AppendVarInt(nil, ids.ServerboundAcknowledged)
					}
				}
				if err := c.changePhase(req.ProtocolVersion, StateLogin, next, ack); err != nil {
					return nil, err
				}
				return res, nil
			default:
				// 登录态未知包：忽略但不终止（兼容性宽松）
				continue
			}
		}
	}
}

func encodeLoginStart(username string, profile LoginProfile) []byte {
	return encodeLoginStartWithID(LoginIDs763().ServerboundLoginStart, username, profile)
}

func encodeLoginStartWithID(id int32, username string, profile LoginProfile) []byte {
	lw := wire.NewWriterCap(32)
	lw.VarInt(id)
	lw.String(username)
	if profile.LoginStartHasSignature {
		lw.Bool(false) // 离线登录无玩家公钥签名。
	}
	if profile.LoginStartHasUUID {
		if profile.LoginStartUUIDRequired {
			// 1.20.2+ hello 布局：name + 固定 16 字节 UUID（无 bool 前缀）。
			// 全零 UUID = 未指定，离线服务器按名生成。
			lw.Write(make([]byte, 16))
		} else {
			// 1.19.1–1.20.1 使用 option UUID，离线模式省略 UUID。
			lw.Bool(false)
		}
	}
	return lw.Bytes()
}

// handleEncryptionRequest 应答服务器加密请求并切换连接为密文。
// 包布局：serverId + 公钥 + verifyToken；766+（1.20.5）追加
// shouldAuthenticate 布尔。应答恒为 加密共享密钥 + verifyToken
// （shouldAuthenticate 为假时原版发明文 token，见 ServerboundKeyPacket）。
func handleEncryptionRequest(c *Conn, r *wire.Reader, req LoginRequest, responseID int32) error {
	f := layout.For(req.ProtocolVersion)
	if f.LoginOptions {
		return fmt.Errorf("协议 %d 的新版在线登录不能使用旧版验证器", req.ProtocolVersion)
	}
	serverID := r.String(20)
	readBytes := func() []byte {
		if f.ShortPayload {
			return r.Bytes(int(r.Int16()))
		}
		return r.VarBytes()
	}
	publicKey := readBytes()
	verifyToken := readBytes()
	shouldAuthenticate := true
	if layout.AuthenticationFlag(req.ProtocolVersion) {
		shouldAuthenticate = r.Bool()
	}
	if r.Err() != nil || r.Remaining() != 0 {
		return fmt.Errorf("登录 encryption_request 载荷无效")
	}
	if req.OnlineMode == nil {
		return errors.New("服务器要求正版验证（online-mode），当前未配置正版验证器")
	}
	publicKeyRSA, err := parseLoginPublicKey(publicKey)
	if err != nil {
		return err
	}
	secret, err := generateSharedSecret()
	if err != nil {
		return err
	}
	if shouldAuthenticate {
		serverHash := minecraftServerHash(serverID, secret, publicKey)
		if err := req.OnlineMode.JoinServer(serverHash); err != nil {
			return fmt.Errorf("session server 验证失败: %w", err)
		}
	}
	encryptedSecret, err := rsaEncryptPKCS1v15(publicKeyRSA, secret)
	if err != nil {
		return err
	}
	tokenPart := verifyToken
	if shouldAuthenticate {
		if tokenPart, err = rsaEncryptPKCS1v15(publicKeyRSA, verifyToken); err != nil {
			return err
		}
	}
	resp := wire.NewWriterCap(len(encryptedSecret) + len(tokenPart) + 16)
	resp.VarInt(responseID)
	if f.ShortPayload {
		if len(encryptedSecret) > 32767 || len(tokenPart) > 32767 {
			return fmt.Errorf("旧版登录密钥字段过长")
		}
		resp.Int16(int16(len(encryptedSecret)))
		resp.Write(encryptedSecret)
		resp.Int16(int16(len(tokenPart)))
		resp.Write(tokenPart)
	} else {
		resp.VarBytes(encryptedSecret)
		if f.LoginSignature {
			resp.Bool(true)
		}
		resp.VarBytes(tokenPart)
	}
	return c.SendEncryptionResponse(resp.Bytes(), secret)
}

func readLoginSuccess(r *wire.Reader, protocol int32) (*LoginResult, error) {
	return readLoginSuccessWithProfile(r, LoginProfileFor(protocol))
}

func readLoginSuccessWithProfile(r *wire.Reader, profile LoginProfile) (*LoginResult, error) {
	res := &LoginResult{}
	switch profile.LoginSuccessUUID {
	case LoginUUIDString:
		value := r.String(64)
		if r.Err() != nil {
			return nil, fmt.Errorf("login success UUID 无效: %w", r.Err())
		}
		if err := parseLoginUUID(value, &res.UUID); err != nil {
			return nil, err
		}
	case LoginUUIDRaw:
		uuidBytes := r.Bytes(16)
		if r.Err() != nil {
			return nil, fmt.Errorf("login success UUID 无效: %w", r.Err())
		}
		if len(uuidBytes) != 16 {
			return nil, fmt.Errorf("login success UUID 长度 %d", len(uuidBytes))
		}
		copy(res.UUID[:], uuidBytes)
	case LoginUUIDNone:
	default:
		return nil, fmt.Errorf("未知 login success UUID 布局 %d", profile.LoginSuccessUUID)
	}
	res.Username = r.String(32767)
	if profile.LoginSuccessProperties {
		count := r.VarInt()
		if r.Err() != nil {
			return nil, r.Err()
		}
		if count < 0 || int(count) > r.Remaining()/3 {
			return nil, fmt.Errorf("login success 属性数无效: %d", count)
		}
		for i := int32(0); i < count; i++ {
			_ = r.String(32767)
			_ = r.String(32767)
			if r.Bool() {
				_ = r.String(32767)
			}
		}
	}
	if profile.LoginSuccessStrictError {
		_ = r.Bool()
	}
	if profile.LoginSuccessSessionID {
		if len(r.Bytes(16)) != 16 || r.Err() != nil {
			return nil, fmt.Errorf("login success sessionId 无效: %w", r.Err())
		}
	}
	if profile.LoginSuccessOptions {
		res.Options = r.Byte()
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	if r.Remaining() != 0 {
		return nil, fmt.Errorf("login success 多余 %d 字节", r.Remaining())
	}
	return res, nil
}

func parseLoginUUID(value string, dst *[16]byte) error {
	compact := strings.ReplaceAll(strings.TrimSpace(value), "-", "")
	if len(compact) != 32 {
		return fmt.Errorf("login success UUID 字符串长度 %d", len(compact))
	}
	decoded, err := hex.DecodeString(compact)
	if err != nil {
		return fmt.Errorf("login success UUID 字符串无效: %w", err)
	}
	copy(dst[:], decoded)
	return nil
}
