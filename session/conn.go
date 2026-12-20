package session

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
)

// 连接关闭语义（吸取 go-mc 竞态教训）：
// 关闭后写入必须返回错误而不是 panic。实现上用状态机 + 写队列单写者：
// 唯一写者是 writeLoop goroutine，Close 通过关闭信号通道 + 等写循环退出
// 完成，关闭后 Send 一律返回 ErrConnClosed，无「队列关闭瞬间写入」窗口。

var (
	ErrConnClosed = errors.New("连接已关闭")
	ErrQueueFull  = errors.New("写队列已满")
)

// Conn 是一条协议连接的写路径与生命周期管理。
// 读路径由调用方驱动（ReadPayload），因为读通常只有一处消费者。
type Conn struct {
	nc        net.Conn
	encMu     sync.Mutex // 压缩协商切换与编码器替换互斥
	enc       *wire.FrameEncoder
	dec       atomic.Pointer[wire.FrameDecoder]
	queue     chan []byte
	done      chan struct{}
	closeOnce sync.Once
	writeDone chan struct{}
	closed    atomic.Bool
	writeErr  atomic.Value
	// backlog 阶段切换回吐帧：login/configuration 处理器按批量帧处理，
	// 遇状态迁移即返回——同批后续帧若不 preserve 即静默丢失（实证：
	// 服务器 login success 与首批 play 包常同 TCP 段 flush，早期 play
	// 包被吞）。迁移点将剩余帧回吐，下一阶段 ReadPayload 先取 backlog。
	backlogMu sync.Mutex
	backlog   [][]byte
}

// PushbackFrames 将未消费帧按序回吐——下次 ReadPayload 优先返回。
// 仅用于协议状态迁移点（login→play、configuration→play）。
func (c *Conn) PushbackFrames(frames [][]byte) {
	if len(frames) == 0 {
		return
	}
	c.backlogMu.Lock()
	// 追加在既有回吐之后：既有 backlog 是更早批次读出的帧，流序在前。
	c.backlog = append(c.backlog, frames...)
	c.backlogMu.Unlock()
}

// Dial 建立 TCP 连接并启动写循环。writeQueue 为出站缓冲深度。
func Dial(address string, timeout time.Duration, writeQueue int) (*Conn, error) {
	nc, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return nil, err
	}
	return NewConn(nc, writeQueue), nil
}

// NewConn 包装已有 net.Conn。
func NewConn(nc net.Conn, writeQueue int) *Conn {
	c := &Conn{
		nc:        nc,
		enc:       wire.NewFrameEncoder(-1),
		queue:     make(chan []byte, writeQueue),
		done:      make(chan struct{}),
		writeDone: make(chan struct{}),
	}
	c.dec.Store(wire.NewFrameDecoder(-1))
	go c.writeLoop()
	return c
}

// SetCompression 切换压缩阈值。必须在双方协商完成的时点上调用，
// 且与 Send 并发安全（内部互斥）。
func (c *Conn) SetCompression(threshold int) {
	c.encMu.Lock()
	c.enc = wire.NewFrameEncoder(threshold)
	c.encMu.Unlock()
	c.dec.Store(wire.NewFrameDecoder(threshold))
}

// Send 将一个载荷（包 ID+数据，无 framing）排入写队列。
// 连接关闭后返回 ErrConnClosed 而非 panic；队列满返回 ErrQueueFull。
func (c *Conn) Send(payload []byte) (err error) {
	if c.closed.Load() {
		return ErrConnClosed
	}
	// 关闭瞬间入队的极端竞态：recover 兜底转错误。
	// 正常路径不会到这里——closed 检查已挡住绝大多数，
	// 这里是最后防线而非主机制。
	defer func() {
		if r := recover(); r != nil {
			err = ErrConnClosed
		}
	}()
	select {
	case c.queue <- payload:
		return nil
	case <-c.done:
		return ErrConnClosed
	default:
		return ErrQueueFull
	}
}

func (c *Conn) writeLoop() {
	defer close(c.writeDone)
	// 写合并：阻塞拿到首包后非阻塞 drain 队列，多帧拼进一次 write syscall。
	// 压测场景 20hz×N bot 的最大成本是 syscall+futex 调度而非编码——
	// netty FlushConsolidation 同构手法。上限 256 帧/64KB 防饿死后来者。
	scratch := make([]byte, 0, 64*1024)
	for {
		select {
		case payload := <-c.queue:
			scratch = scratch[:0]
			c.encMu.Lock()
			scratch = append(scratch, c.enc.Encode(payload)...)
			drained := 1
		drain:
			for drained < 256 && len(scratch) < 60*1024 {
				select {
				case p2 := <-c.queue:
					scratch = append(scratch, c.enc.Encode(p2)...)
					drained++
				default:
					break drain
				}
			}
			c.encMu.Unlock()
			if _, err := c.nc.Write(scratch); err != nil {
				c.writeErr.Store(err)
				return
			}
		case <-c.done:
			return
		}
	}
}

// ReadPayload 从连接读入字节并解出完整载荷帧。
// 返回 nil 表示本次读取没有完整帧（正常半包情况）。
func (c *Conn) ReadPayload(buf []byte) ([][]byte, error) {
	c.backlogMu.Lock()
	pending := c.backlog
	c.backlog = nil
	c.backlogMu.Unlock()
	if len(pending) > 0 {
		// 回吐帧立即交付，不得被 nc.Read 阻塞卡住——否则无新流量时
		// 迁移点后的首批 play 包滞留到下个 keepalive 才处理（实证 2.5s+）。
		// socket 里的新字节安全留待下次读取，顺序不破。
		return pending, nil
	}
	n, err := c.nc.Read(buf)
	if err != nil {
		return nil, err
	}
	return c.dec.Load().Feed(buf[:n])
}

// WriteError 返回写路径首个错误（若有）。
func (c *Conn) WriteError() error {
	if v := c.writeErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

// Close 关闭连接。幂等；关闭后 Send 返回 ErrConnClosed。
// 等待写循环退出后关闭底层 socket，顺序保证写路径无复活窗口。
func (c *Conn) Close() error {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		close(c.done)
		// 先关底层 socket：写循环若阻塞在 Write（对端不消费）
		// 会立即以错误返回，否则 Close 会永远等不到写循环退出。
		_ = c.nc.Close()
		<-c.writeDone
	})
	return nil
}

// Closed 报告连接是否已关闭。
func (c *Conn) Closed() bool { return c.closed.Load() }

// SetReadDeadline 透传读超时。
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }

// RemoteAddr 透传对端地址。
func (c *Conn) RemoteAddr() net.Addr { return c.nc.RemoteAddr() }
