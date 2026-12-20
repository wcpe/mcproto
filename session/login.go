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
// 正版验证/加密（encryption request/response、Yggdrasil session server）
// 不在本实现范围：接口已留挂点（OnlineModeAuthenticator），实现标记 TODO。
// 压测场景全部离线服，加密握手目前是死重；但协议结构上必须留出门。

// LoginRequest 描述一次进服请求。
type LoginRequest struct {
	ProtocolVersion int32
	Address         string // 握手包中宣告的地址（BC/代理转发依赖它路由）
	Port            uint16
	Username        string
	// LoginPluginHandler 登录态插件请求应答挂点（mod 握手用）。
	// nil 则统一以不理解拒绝（vanilla 语义）。
	// 返回 understood=false 或 error 均按拒绝应答。
	LoginPluginHandler func(messageID int32, channel string, data []byte) (responseData []byte, understood bool)
	// AddressSuffix 握手地址后缀（如 "\x00FML3\x00" mod 客户端身份标记）。
	// 空串为纯 vanilla 身份。
	AddressSuffix string
	// TODO(在线模式): 正版验证时由 OnlineModeAuthenticator 提供
	// Mojang session token / serverId hash 应答材料。
}

// OnlineModeAuthenticator 正版验证挂点。
// TODO(在线模式): 实现 encryption request 应答（shared secret 生成、
// serverId hash、session server join）与 AES/CFB8 流加密包装。
type OnlineModeAuthenticator interface {
	// HandleEncryptionRequest 应答加密请求；离线实现返回错误。
	HandleEncryptionRequest(serverID string, publicKey, verifyToken []byte) error
}

// login 阶段 clientbound 包 ID（763 基线）。
const (
	cbLoginDisconnect     = 0x00
	cbLoginEncryptionReq  = 0x01
	cbLoginSuccess        = 0x02
	cbLoginSetCompression = 0x03
	cbLoginPluginRequest  = 0x04
)

var ErrLoginDisconnected = errors.New("服务器在登录阶段断开连接")

// LoginResult 登录成功信息。
type LoginResult struct {
	Username string
	UUID     [16]byte
}

// PerformHandshakeAndLogin 在已建立的 Conn 上执行握手+离线登录，
// 成功后连接处于 play 态。processPlayPacket 为进入 play 后首批
// 包的最小处理回调（登录完成的确认窗口），登录流程内只消费到
// login success 为止。
func PerformHandshakeAndLogin(c *Conn, req LoginRequest) (*LoginResult, error) {
	sm := NewStateMachine()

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
	if err := sm.Transition(StateLogin); err != nil {
		return nil, err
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
		frames, err := c.ReadPayload(buf)
		if err != nil {
			return nil, fmt.Errorf("登录阶段读取失败: %w", err)
		}
		for fi, frame := range frames {
			r := wire.NewReader(frame)
			id := r.VarInt()
			switch id {
			case cbLoginDisconnect:
				reason := readReasonText(req.ProtocolVersion, r)
				return nil, fmt.Errorf("%w: %s", ErrLoginDisconnected, reason)
			case cbLoginEncryptionReq:
				// TODO(在线模式): 离线实现不应收到此包；收到说明服务器
				// 开了正版验证，明确报错而不是挂死。
				return nil, errors.New("服务器要求正版验证（online-mode），当前仅支持离线模式")
			case cbLoginSetCompression:
				threshold := r.VarInt()
				c.SetCompression(int(threshold))
			case cbLoginPluginRequest:
				msgID := r.VarInt()
				channel := r.String(32767)
				data := r.Rest()
				var respData []byte
				understood := false
				if req.LoginPluginHandler != nil {
					respData, understood = req.LoginPluginHandler(msgID, channel, data)
				}
				resp := wire.NewWriterCap(len(respData) + 16)
				resp.VarInt(0x02) // login plugin response
				resp.VarInt(msgID)
				resp.Bool(understood)
				if understood {
					resp.Write(respData)
				}
				if err := c.Send(resp.Bytes()); err != nil {
					return nil, err
				}
			case cbLoginSuccess:
				// 同批后续帧是 play/configuration 态流量——回吐防吞
				//（服务器常把 login success 与首批数据同段 flush）。
				c.PushbackFrames(frames[fi+1:])
				res := &LoginResult{Username: req.Username}
				uuidBytes := r.Bytes(16)
				if len(uuidBytes) == 16 {
					copy(res.UUID[:], uuidBytes)
				}
				if req.ProtocolVersion >= 764 {
					// 764+（1.20.2+）须回 login acknowledged（serverbound 0x03 空体）
					// 服务器才切入 configuration 阶段——缺它则双方互等死锁。
					ack := wire.NewWriterCap(4)
					ack.VarInt(0x03)
					if err := c.Send(ack.Bytes()); err != nil {
						return nil, fmt.Errorf("发送 login acknowledged 失败: %w", err)
					}
				}
				return res, nil
			default:
				// 登录态未知包：忽略但不终止（兼容性宽松）
				continue
			}
		}
	}
}
