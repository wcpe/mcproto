package session

import (
	"errors"
	"fmt"

	"github.com/wcpe/mcproto/internal/wire"
)

// 登录流程（离线模式先行）。
// 包 ID 以 763(1.20.1) 为基线；多版本差分在 version 包收敛后逐版本注册，
// 这里只关心流程骨架——握手、登录开始、压缩协商、登录成功、进入 play。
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
}

// PerformHandshakeAndLogin 在已建立的 Conn 上执行握手和登录。
// 763 成功后进入 play，764 起还需调用 TraverseConfiguration 完成配置。
func PerformHandshakeAndLogin(c *Conn, req LoginRequest) (*LoginResult, error) {
	if err := c.changePhase(req.ProtocolVersion, StateHandshake, StateLogin, nil); err != nil {
		return nil, err
	}

	// 1. 握手包（serverbound handshake 0x00）
	hw := wire.NewWriterCap(64)
	hw.VarInt(0x00) // packet id
	hw.VarInt(req.ProtocolVersion)
	hw.String(req.Address + req.AddressSuffix)
	hw.Uint16(req.Port)
	hw.VarInt(2) // next state: login
	if err := c.Send(hw.Bytes()); err != nil {
		return nil, fmt.Errorf("发送握手包失败: %w", err)
	}

	// 2. 登录开始（serverbound login start 0x00：username + 可选 UUID）
	lw := wire.NewWriterCap(32)
	lw.VarInt(0x00)
	lw.String(req.Username)
	if req.ProtocolVersion >= 764 {
		// 764+（1.20.2+）hello 布局：name + 固定 16 字节 UUID（无 bool 前缀）。
		// 全零 UUID = 未指定，离线服务器按名生成。
		lw.Write(make([]byte, 16))
	} else {
		lw.Bool(false) // has UUID = false（离线模式让服务器生成）
	}
	if err := c.Send(lw.Bytes()); err != nil {
		return nil, fmt.Errorf("发送登录开始失败: %w", err)
	}

	// 3. 登录应答循环：直到 login success 或 disconnect
	buf := make([]byte, 8192)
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
			switch id {
			case cbLoginDisconnect:
				c.shutdown()
				// 登录态断开原因在新协议仍是 JSON 字符串，配置态与游玩态才使用网络 NBT。
				reason := r.String(262144)
				return nil, fmt.Errorf("%w: %s", ErrLoginDisconnected, reason)
			case cbLoginEncryptionReq:
				if err := handleEncryptionRequest(c, r, req); err != nil {
					return nil, err
				}
			case cbLoginSetCompression:
				threshold := r.VarInt()
				if r.Err() != nil {
					return nil, r.Err()
				}
				c.SetCompression(int(threshold))
			case cbLoginPluginRequest:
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
				resp.VarInt(sbLoginPluginResponse)
				resp.VarInt(msgID)
				resp.Bool(understood)
				if understood {
					resp.Write(respData)
				}
				if err := c.Send(resp.Bytes()); err != nil {
					return nil, &PayloadError{req.ProtocolVersion, StateLogin, err}
				}
			case cbLoginCookieRequest:
				if req.ProtocolVersion < 766 {
					return nil, fmt.Errorf("协议 %d 不支持登录 cookie_request", req.ProtocolVersion)
				}
				cookie := r.String(32767)
				if r.Err() != nil || r.Remaining() != 0 {
					return nil, fmt.Errorf("登录 cookie_request 载荷无效")
				}
				resp := wire.NewWriterCap(len(cookie) + 8)
				resp.VarInt(sbLoginCookieResponse)
				resp.String(cookie)
				resp.Bool(false)
				if err := c.Send(resp.Bytes()); err != nil {
					return nil, err
				}
			case cbLoginSuccess:
				// 同批后续帧是 play/configuration 态流量——回吐防吞
				//（服务器常把 login success 与首批数据同段 flush）。
				res, err := readLoginSuccess(r, req.ProtocolVersion)
				if err != nil {
					return nil, err
				}
				next := StatePlay
				var ack []byte
				if req.ProtocolVersion >= 764 {
					// 764+（1.20.2+）须回 login acknowledged（serverbound 0x03 空体）
					// 服务器才切入 configuration 阶段——缺它则双方互等死锁。
					next = StateConfiguration
					ack = wire.AppendVarInt(nil, sbLoginAcknowledged)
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

// handleEncryptionRequest 应答服务器加密请求并切换连接为密文。
// 包布局：serverId + 公钥 + verifyToken；766+（1.20.5）追加
// shouldAuthenticate 布尔。应答恒为 加密共享密钥 + verifyToken
// （shouldAuthenticate 为假时原版发明文 token，见 ServerboundKeyPacket）。
func handleEncryptionRequest(c *Conn, r *wire.Reader, req LoginRequest) error {
	serverID := r.String(20)
	publicKey := r.VarBytes()
	verifyToken := r.VarBytes()
	shouldAuthenticate := true
	if req.ProtocolVersion >= 766 {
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
	resp.VarInt(0x01) // serverbound encryption_begin
	resp.VarBytes(encryptedSecret)
	resp.VarBytes(tokenPart)
	return c.SendEncryptionResponse(resp.Bytes(), secret)
}

func readLoginSuccess(r *wire.Reader, protocol int32) (*LoginResult, error) {
	res := &LoginResult{}
	uuidBytes := r.Bytes(16)
	if r.Err() != nil {
		return nil, fmt.Errorf("login success UUID 无效: %w", r.Err())
	}
	if len(uuidBytes) != 16 {
		return nil, fmt.Errorf("login success UUID 长度 %d", len(uuidBytes))
	}
	copy(res.UUID[:], uuidBytes)
	res.Username = r.String(32767)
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
	if protocol >= 766 && protocol <= 767 {
		_ = r.Bool()
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	if r.Remaining() != 0 {
		return nil, fmt.Errorf("login success 多余 %d 字节", r.Remaining())
	}
	return res, nil
}
