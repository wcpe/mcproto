package session

import (
	"fmt"
	"io"
	"os"

	"github.com/wcpe/mcproto/internal/wire"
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
	// OnPayload custom_payload 回调（mod 协商通道）。返回应答体与是否应答。
	// NeoForge 网络协商与 Fabric 通道同步都走这里。
	// send 为协商链主动连发注入（通道注册宣告/多包应答序列）——
	// 单包应答模型装不下真实协商链（NeoForge 实证），回调内可直接多发。
	OnPayload func(channel string, data []byte, send func(ch string, payload []byte) error) (response []byte, respond bool)
}

// TraverseConfiguration 在 login success 之后运行 configuration 阶段循环，
// 直到服务器发 finish_configuration、客户端应答确认、状态切入 play 后返回。
// protocol<764 的直连登录无此阶段（1.20.1 及以前登录后直进 play）。
func TraverseConfiguration(c *Conn, reg *schema.Registry, protocol int32, hooks *ConfigHooks) error {
	if protocol < 764 {
		return nil
	}
	if hooks == nil {
		hooks = &ConfigHooks{}
	}
	// 协商链主动发包注入：serverbound custom_payload 直发。
	sendPayload := func(ch string, data []byte) error {
		outID, ok := reg.PacketID("configuration", "toServer", "custom_payload")
		if !ok {
			return fmt.Errorf("协议 %d 无 configuration serverbound custom_payload", protocol)
		}
		out := wire.NewWriterCap(len(data) + 32)
		out.VarInt(outID)
		out.String(ch)
		out.Write(data)
		return c.Send(out.Bytes())
	}
	buf := make([]byte, 65536)
	for {
		frames, err := c.ReadPayload(buf)
		if err != nil {
			return fmt.Errorf("configuration 阶段读取失败: %w", err)
		}
		for fi, frame := range frames {
			r := wire.NewReader(frame)
			id := r.VarInt()
			name, ok := reg.PacketName("configuration", "toClient", id)
			if debugConfig() {
				fmt.Fprintf(stderr(), "[cfg-dbg] id=%d name=%s ok=%v len=%d\n", id, name, ok, len(frame))
			}
			if !ok {
				continue
			}
			switch name {
			case "finish_configuration":
				ack := wire.NewWriterCap(8)
				ackID, ok := reg.PacketID("configuration", "toServer", "finish_configuration")
				if !ok {
					return fmt.Errorf("协议 %d 缺 configuration finish_configuration serverbound 包", protocol)
				}
				ack.VarInt(ackID)
				if err := c.Send(ack.Bytes()); err != nil {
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
				channel := r.String(32767)
				data := r.Rest()
				if debugConfig() {
					fmt.Fprintf(stderr(), "[cfg-dbg] payload ch=%s len=%d hex=%x\n", channel, len(data), data)
				}
				if hooks.OnPayload != nil {
					if resp, respond := hooks.OnPayload(channel, data, sendPayload); respond {
						out := wire.NewWriterCap(len(resp) + 32)
						outID, ok := reg.PacketID("configuration", "toServer", "custom_payload")
						if !ok {
							continue
						}
						out.VarInt(outID)
						out.String(channel)
						out.Write(resp)
						if err := c.Send(out.Bytes()); err != nil {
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
			case "add_resource_pack":
				// 最小礼貌应答：accepted+successfully loaded，避免卡在资源包等待
				if err := answerResourcePack(c, reg); err != nil {
					return err
				}
			case "disconnect":
				// configuration 阶段仅存在于 765+，reason 恒为 NBT 文本组件
				reason := readReasonText(protocol, r)
				return fmt.Errorf("configuration 阶段被断开: %s (rawhex=%x)", reason, frame)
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
func answerResourcePack(c *Conn, reg *schema.Registry) error {
	id, ok := reg.PacketID("configuration", "toServer", "resource_pack_receive")
	if !ok {
		return nil
	}
	// 状态枚举：3=accepted 0=successfully loaded（wiki.vg 语义）
	for _, status := range []int32{3, 0} {
		w := wire.NewWriterCap(8)
		w.VarInt(id)
		w.VarInt(status)
		if err := c.Send(w.Bytes()); err != nil {
			return err
		}
	}
	return nil
}
