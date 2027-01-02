package session

import (
	"fmt"
	"io"
	"os"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

func debugConfig() bool { return os.Getenv("MCPROTO_DEBUG") != "" }
func stderr() io.Writer { return os.Stderr }

// configuration 阶段穿越（协议 764+/1.20.2+ 引入）。
// 登录成功后服务器进入 configuration 态做注册表同步/特性协商/mod 通道协商，
// 客户端必须正确应答 finish_configuration 才能进入 play——缺此层则 764+
// 任何服务器（含 vanilla）都进不了游戏，NeoForge/Fabric 协商也挂在这一层。

// ConfigHooks configuration 阶段行为挂点。
type ConfigHooks struct {
	// OnStart 在进入 configuration 读循环前调用，用于客户端主动发起的协商链
	//（NeoForge 通道注册、Fabric 通道同步）。send 只在本轮配置有效。
	OnStart func(send func(channel string, payload []byte) error) error
	// OnPayload 接收配置插件消息。标准注册和注销只派发本轮实际变化的名称。
	// 返回应答体与是否同名应答。主动调用 send 时由回调检查错误。
	// NeoForge 网络协商与 Fabric 通道同步都走这里。
	// send 为协商链主动连发注入（通道注册宣告/多包应答序列）——
	// 单包应答模型装不下真实协商链（NeoForge 实证），回调内可直接多发。
	OnPayload func(channel string, data []byte, send func(ch string, payload []byte) error) (response []byte, respond bool)
}

// TraverseConfiguration 在 login success 之后运行 configuration 阶段循环，
// 直到服务器发 finish_configuration、客户端应答确认、状态切入 play 后返回。
// protocol<764 的直连登录无此阶段（1.20.1 及以前登录后直进 play）。
func TraverseConfiguration(c *Conn, reg *schema.Registry, protocol int32, hooks *ConfigHooks) error {
	if !profile.For(protocol).Configuration {
		// 旧版无需读写配置包，但不能让绑定新版本的连接误报配置已结束。
		if c != nil && c.phase.snapshot().protocol != 0 {
			return c.checkPlay(protocol)
		}
		return nil
	}
	if c == nil {
		return &PayloadError{protocol, StateConfiguration, ErrConnClosed}
	}
	if !payloadRegistry(reg, protocol) {
		return &PayloadError{protocol, StateConfiguration, ErrPayloadProtocol}
	}
	epoch, err := c.beginConfiguration(protocol)
	if err != nil {
		return err
	}
	defer c.endConfiguration(epoch)
	if hooks == nil {
		hooks = &ConfigHooks{}
	}
	// 协商链主动发包注入：serverbound custom_payload 直发。
	sendPayload := func(ch string, data []byte) error {
		return c.sendPayload(reg, protocol, StateConfiguration, epoch, ch, data)
	}
	// 26.4 起原版客户端在配置开始时声明模组列表。空映射仍要编码条数。
	if profile.For(protocol).LoginOptions {
		if err := sendPayload("minecraft:mod_list", []byte{0}); err != nil {
			return fmt.Errorf("configuration mod_list 首发失败: %w", err)
		}
	}
	if hooks.OnStart != nil {
		if err := hooks.OnStart(sendPayload); err != nil {
			return &PayloadError{protocol, StateConfiguration, err}
		}
	}
	buf := make([]byte, 65536)
	for {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			return fmt.Errorf("协议 %d configuration 阶段读取失败: %w", protocol, err)
		}
		for fi, frame := range frames {
			r := wire.NewReader(frame)
			id := r.VarInt()
			if r.Err() != nil {
				return &PayloadError{protocol, StateConfiguration, ErrPayloadMalformed}
			}
			name, ok := reg.PacketName("configuration", "toClient", id)
			if debugConfig() {
				fmt.Fprintf(stderr(), "[cfg-dbg] id=%d name=%s ok=%v len=%d\n", id, name, ok, len(frame))
			}
			if !ok {
				continue
			}
			switch name {
			case "finish_configuration":
				if r.Remaining() != 0 {
					return &PayloadError{protocol, StateConfiguration, ErrPayloadMalformed}
				}
				ack := wire.NewWriterCap(8)
				ackID, ok := reg.PacketID("configuration", "toServer", "finish_configuration")
				if !ok {
					return fmt.Errorf("协议 %d 缺 configuration finish_configuration serverbound 包", protocol)
				}
				ack.VarInt(ackID)
				if err := c.changePhase(protocol, StateConfiguration, StatePlay, ack.Bytes()); err != nil {
					return err
				}
				// finish 后同批后续帧已是 play 态——回吐防吞。
				c.PushbackFrames(frames[fi+1:])
				return nil
			case "keep_alive":
				// 原样回声（keepalive id 为 long 或版本相关负载，直接回显字节）
				if err := echoConfigurationKeepAlive(c, reg, id, r.Rest()); err != nil {
					return err
				}
			case "ping":
				// ping 应答 pong：id 为 int32
				pong := wire.NewWriterCap(8)
				pongID, ok := reg.PacketID("configuration", "toServer", "pong")
				if ok {
					pong.VarInt(pongID)
					pong.Write(r.Rest())
					if err := c.Send(pong.Bytes()); err != nil {
						return err
					}
				}
			case "custom_payload":
				channel, data, err := c.incomingPayload(protocol, StateConfiguration, r)
				if err != nil {
					return err
				}
				if channel != "" && hooks.OnPayload != nil {
					if resp, respond := hooks.OnPayload(channel, data, sendPayload); respond {
						if err := sendPayload(channel, resp); err != nil {
							return err
						}
					}
				}
			case "select_known_packs":
				// 766+ 已知数据包协商：应答空表（客户端无缓存），
				// 服务器据此下发全量注册表。缺应答则服务器永远等待。
				pkID, ok := reg.PacketID("configuration", "toServer", "select_known_packs")
				if ok {
					w := wire.NewWriterCap(8)
					w.VarInt(pkID)
					w.VarInt(0) // known packs count = 0
					if err := c.Send(w.Bytes()); err != nil {
						return err
					}
				}
			case "resource_pack_send", "add_resource_pack":
				// 764 的 resource_pack_send 无 UUID；765+ 的 add_resource_pack
				// 首字段固定为 16 字节 UUID，应答必须原样带回。
				var uuid [16]byte
				if profile.ResourcePackUUID(protocol) {
					rawUUID := r.Bytes(16)
					if r.Err() != nil {
						return fmt.Errorf("资源包 UUID 缺失: %w", r.Err())
					}
					if len(rawUUID) != 16 {
						return fmt.Errorf("资源包 UUID 长度 %d", len(rawUUID))
					}
					copy(uuid[:], rawUUID)
				}
				// 最小礼貌应答：accepted+successfully loaded，避免卡在资源包等待
				if err := answerResourcePack(c, reg, protocol, uuid); err != nil {
					return err
				}
			case "cookie_request":
				// 766+ 常见配置查询：无 cookie 存储时回空值 option=false。
				cookie := r.String(32767)
				if r.Err() != nil || r.Remaining() != 0 {
					return fmt.Errorf("configuration cookie_request 载荷无效")
				}
				respID, ok := reg.PacketID("configuration", "toServer", "cookie_response")
				if !ok {
					return fmt.Errorf("协议 %d 缺 configuration cookie_response", protocol)
				}
				w := wire.NewWriterCap(len(cookie) + 8)
				w.VarInt(respID)
				w.String(cookie)
				w.Bool(false)
				if err := c.Send(w.Bytes()); err != nil {
					return err
				}
			case "code_of_conduct":
				// 773+ 服务器下发行为准则，客户端确认后才能继续配置握手。
				_ = r.String(32767)
				if r.Err() != nil || r.Remaining() != 0 {
					return fmt.Errorf("configuration code_of_conduct 载荷无效")
				}
				ackID, ok := reg.PacketID("configuration", "toServer", "accept_code_of_conduct")
				if !ok {
					return fmt.Errorf("协议 %d 缺 configuration accept_code_of_conduct", protocol)
				}
				ack := wire.NewWriterCap(8)
				ack.VarInt(ackID)
				if err := c.Send(ack.Bytes()); err != nil {
					return err
				}
			case "disconnect":
				c.shutdown()
				return fmt.Errorf("协议 %d configuration 阶段被断开", protocol)
			default:
				// registry_data/feature_flags/tags/update_tags 等纯下发包：消费即可
				continue
			}
		}
	}
}

// echoConfigurationKeepAlive 回声 configuration keepalive。
func echoConfigurationKeepAlive(c *Conn, reg *schema.Registry, _ int32, payload []byte) error {
	id, ok := reg.PacketID("configuration", "toServer", "keep_alive")
	if !ok {
		return nil
	}
	w := wire.NewWriterCap(len(payload) + 4)
	w.VarInt(id)
	w.Write(payload)
	return c.Send(w.Bytes())
}

// answerResourcePack 资源包最小应答（accepted → successfully loaded）。
// 765+ 的 serverbound 包要求先回 16 字节资源包 UUID。
func answerResourcePack(c *Conn, reg *schema.Registry, protocol int32, uuid [16]byte) error {
	id, ok := reg.PacketID("configuration", "toServer", "resource_pack_receive")
	if !ok {
		return nil
	}
	// 状态枚举：3=accepted 0=successfully loaded（wiki.vg 语义）
	for _, status := range []int32{3, 0} {
		w := wire.NewWriterCap(24)
		w.VarInt(id)
		if profile.ResourcePackUUID(protocol) {
			w.Write(uuid[:])
		}
		w.VarInt(status)
		if err := c.Send(w.Bytes()); err != nil {
			return err
		}
	}
	return nil
}
