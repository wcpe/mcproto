package session

import (
	"fmt"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/schema"
)

// 标准入口通过 IDsFromRegistry 选择版本，手工指定四个编号的旧入口保留 763 布局。
// PlayPacketIDs 版本相关的 play 态包 ID 表（763 默认值）。
type PlayPacketIDs struct {
	registry                *schema.Registry
	protocol                int32
	ClientboundKeepalive    int32 // 763: 0x23
	ServerboundKeepalive    int32 // 763: 0x12
	ClientboundSyncPosition int32 // 763: 0x3C
	ServerboundConfirmTp    int32 // 763: 0x00
}

// IDs763 返回 1.20.1(763) 的 play 态包 ID 表。
func IDs763() PlayPacketIDs {
	return PlayPacketIDs{
		ClientboundKeepalive:    0x23,
		ServerboundKeepalive:    0x12,
		ClientboundSyncPosition: 0x3C,
		ServerboundConfirmTp:    0x00,
	}
}

// IDsFromRegistry 从版本 schema 的语义包名构造 play 生存包 ID。
// 旧版和未来版本的包号可能完全不同，调用方不应复制 763 的常量。
func IDsFromRegistry(reg *schema.Registry, protocol int32) (PlayPacketIDs, error) {
	if reg == nil {
		return PlayPacketIDs{}, fmt.Errorf("协议 %d 缺少 schema 注册表", protocol)
	}
	// 未绑定版本的自定义表仍可显式选版，内嵌表的包号不能跨协议复用。
	if !payloadRegistry(reg, protocol) {
		return PlayPacketIDs{}, ErrPayloadProtocol
	}
	lookup := func(direction, name string) (int32, error) {
		id, ok := reg.PacketID("play", direction, name)
		if !ok {
			return 0, fmt.Errorf("协议 %d 缺少 play.%s %s", protocol, direction, name)
		}
		return id, nil
	}
	clientKeepalive, err := lookup("toClient", "keep_alive")
	if err != nil {
		return PlayPacketIDs{}, err
	}
	serverKeepalive, err := lookup("toServer", "keep_alive")
	if err != nil {
		return PlayPacketIDs{}, err
	}
	clientPosition, err := lookup("toClient", "position")
	if err != nil {
		return PlayPacketIDs{}, err
	}
	serverConfirm := int32(-1)
	if id, ok := reg.PacketID("play", "toServer", "teleport_confirm"); ok {
		serverConfirm = id
	}
	return PlayPacketIDs{
		registry: reg, protocol: protocol,
		ClientboundKeepalive:    clientKeepalive,
		ServerboundKeepalive:    serverKeepalive,
		ClientboundSyncPosition: clientPosition,
		ServerboundConfirmTp:    serverConfirm,
	}, nil
}

// PlayHandler play 态最小生存处理：keepalive 应答与传送确认。
// 这两个包不应答就会被服务器踢下线——bot 在线保持的全部秘密。
type PlayHandler struct {
	conn      *Conn
	ids       PlayPacketIDs
	versioned *VersionedConn
	pose      PlayerPose

	// OnTeleport 在注册表模式下返回解析后的坐标与传送编号。手工包号模式保留原始坐标。
	// 需要解析相对位和视角时请使用 VersionedConn.OnCorrection。
	OnTeleport func(x, y, z float64, teleportID int32)
	// OnUnknownPacket 其余 play 包旁路回调（实体跟踪等上层理解层挂点）。可为 nil。
	OnUnknownPacket func(id int32, payload []byte)
}

func NewPlayHandler(c *Conn, ids PlayPacketIDs) *PlayHandler {
	h := &PlayHandler{conn: c, ids: ids}
	if ids.registry != nil {
		h.versioned = NewVersionedConn(c, ids.registry, ids.protocol)
		h.versioned.OnCorrection = func(c PositionCorrection) error {
			h.pose = c.Resolve(h.pose, ids.protocol)
			if err := h.versioned.ConfirmPosition(c.ID, h.pose); err != nil {
				return err
			}
			if h.OnTeleport != nil {
				h.OnTeleport(h.pose.X, h.pose.Y, h.pose.Z, c.ID)
			}
			return nil
		}
	}
	return h
}

// HandleFrame 处理一个 play 态载荷帧（包 ID + 数据）。
// 返回 true 表示该帧已被生存层消费（keepalive/传送），false 交给上层。
func (h *PlayHandler) HandleFrame(frame []byte) (consumed bool, err error) {
	protocol := h.conn.phase.snapshot().protocol
	if err := h.conn.checkPlay(protocol); err != nil {
		return false, err
	}
	r := wire.NewReader(frame)
	id := r.VarInt()
	if r.Err() != nil {
		return false, r.Err()
	}
	if h.versioned != nil && (id == h.ids.ClientboundKeepalive || id == h.ids.ClientboundSyncPosition) {
		_, consumed, err := h.versioned.HandleFrame(frame)
		return consumed, err
	}
	switch id {
	case h.ids.ClientboundKeepalive:
		if r.Remaining() != 8 {
			return true, fmt.Errorf("keep_alive 载荷应为 8 字节")
		}
		ka := r.Int64()
		if r.Err() != nil || r.Remaining() != 0 {
			return true, fmt.Errorf("keep_alive 长度无效")
		}
		resp := wire.NewWriterCap(11)
		resp.VarInt(h.ids.ServerboundKeepalive)
		resp.Int64(ka)
		return true, h.conn.sendAt(protocol, StatePlay, resp.Bytes())
	case h.ids.ClientboundSyncPosition:
		x := r.Float64()
		y := r.Float64()
		z := r.Float64()
		yaw, pitch := r.Float32(), r.Float32()
		_ = r.Byte() // flags
		teleportID := r.VarInt()
		if r.Err() != nil {
			return true, r.Err()
		}
		if r.Remaining() != 0 {
			return true, fmt.Errorf("传送包长度不符")
		}
		if !finite(x) || !finite(y) || !finite(z) || !validAngles(yaw, pitch) {
			return true, fmt.Errorf("位置校正包含非有限值")
		}
		resp := wire.NewWriterCap(5)
		resp.VarInt(h.ids.ServerboundConfirmTp)
		resp.VarInt(teleportID)
		if err := h.conn.sendAt(protocol, StatePlay, resp.Bytes()); err != nil {
			return true, err
		}
		if h.OnTeleport != nil {
			h.OnTeleport(x, y, z, teleportID)
		}
		return true, nil
	default:
		if h.OnUnknownPacket != nil {
			h.OnUnknownPacket(id, frame)
		}
		return false, nil
	}
}

// ReadLoop play 态读循环：持续读帧并分发。
// 返回读路径首个错误；调用方负责在返回后关闭连接。
func (h *PlayHandler) ReadLoop() error {
	buf := make([]byte, 65536)
	for {
		frames, err := h.conn.ReadPayload(buf)
		if err != nil {
			return err
		}
		for _, frame := range frames {
			if _, err := h.HandleFrame(frame); err != nil {
				return err
			}
		}
	}
}

// TimeoutWatchdog 读超时看门狗：maxSilent 时间内无任何帧到达即判超时。
// 服务器 keepalive 周期通常 10-15 秒，30 秒静默必然已死。
type TimeoutWatchdog struct {
	maxSilent time.Duration
	lastFrame time.Time
}

func NewTimeoutWatchdog(maxSilent time.Duration) *TimeoutWatchdog {
	return &TimeoutWatchdog{maxSilent: maxSilent, lastFrame: time.Now()}
}

func (w *TimeoutWatchdog) Touch() { w.lastFrame = time.Now() }

func (w *TimeoutWatchdog) Expired() bool { return time.Since(w.lastFrame) > w.maxSilent }
