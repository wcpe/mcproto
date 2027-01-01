package session

import (
	"crypto/aes"
	"errors"
	"fmt"
	"io"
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
	phase     connectionPhase
	encMu     sync.Mutex // 压缩协商切换与编码器替换互斥
	enc       *wire.FrameEncoder
	encCipher *cfb8 // 出站 AES/CFB8；writeLoop 独占，encMu 保护
	decMu     sync.Mutex
	dec       *wire.FrameDecoder
	decCipher *cfb8 // 入站 AES/CFB8；decMu 保护
	queue     chan writeItem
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

// 同一次校正的确认和坐标回报共用一个队列位置，写出时仍是两帧。
// 仅在登录时分配同步或加密切换参数，避免扩大每个常驻队列元素。
type writeItem struct {
	payload  []byte
	followUp []byte
	barrier  *writeBarrier
}

type writeBarrier struct {
	secret []byte
	done   chan error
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
		queue:     make(chan writeItem, writeQueue),
		done:      make(chan struct{}),
		writeDone: make(chan struct{}),
	}
	c.dec = wire.NewFrameDecoder(-1)
	go c.writeLoop()
	return c
}

// SetCompression 切换压缩阈值。必须在双方协商完成的时点上调用，
// 且与 Send 并发安全（内部互斥）。
func (c *Conn) SetCompression(threshold int) {
	c.encMu.Lock()
	c.enc = wire.NewFrameEncoder(threshold)
	c.encMu.Unlock()
	// 保留同一次 TCP 读取中紧随协商包到达的完整帧或半帧。
	c.decMu.Lock()
	c.dec.Threshold = threshold
	c.decMu.Unlock()
}

// Send 将一个载荷（包 ID+数据，无 framing）排入写队列。
// 连接关闭后返回 ErrConnClosed 而非 panic；队列满返回 ErrQueueFull。
func (c *Conn) Send(payload []byte) error {
	return c.enqueue(payload, nil)
}

func (c *Conn) enqueue(payload, followUp []byte) (err error) {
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
	case c.queue <- writeItem{payload: payload, followUp: followUp}:
		return nil
	case <-c.done:
		return ErrConnClosed
	default:
		return ErrQueueFull
	}
}

// SendSync 排入一帧并等待写循环真正写入底层连接。
// 状态切换包使用它，避免编码器在写循环尚未取出旧帧前被替换。
func (c *Conn) SendSync(payload []byte) error {
	return c.sendAndWait(writeItem{payload: payload})
}

// SendEncryptionResponse 发送登录加密应答并把连接切换为 AES/CFB8。
// 返回时应答帧已明文写出、收发加密均已启用；之后 Send/ReadPayload
// 全部走密文。secret 为 16 字节共享密钥（同时作 IV，原版语义）。
func (c *Conn) SendEncryptionResponse(payload, secret []byte) error {
	if c.closed.Load() {
		return ErrConnClosed
	}
	if len(secret) != 16 {
		return fmt.Errorf("共享密钥长度 %d，期望 16", len(secret))
	}
	return c.sendAndWait(writeItem{
		payload: payload,
		barrier: &writeBarrier{secret: append([]byte(nil), secret...)},
	})
}

// 底层写错会先结束写循环，连接持有者可能还在同步等待这帧，不能只等待 Close。
func (c *Conn) sendAndWait(item writeItem) error {
	if c.closed.Load() {
		return ErrConnClosed
	}
	if item.barrier == nil {
		item.barrier = &writeBarrier{}
	}
	item.barrier.done = make(chan error, 1)
	select {
	case c.queue <- item:
	case <-c.done:
		return ErrConnClosed
	case <-c.writeDone:
		return c.writeFailure()
	}
	select {
	case err := <-item.barrier.done:
		return err
	case <-c.done:
		return c.writeFailure()
	case <-c.writeDone:
		select {
		case err := <-item.barrier.done:
			return err
		default:
			return c.writeFailure()
		}
	}
}

func (c *Conn) writeFailure() error {
	if err := c.WriteError(); err != nil {
		return err
	}
	return ErrConnClosed
}

func (c *Conn) writeLoop() {
	defer close(c.writeDone)
	// 写合并：阻塞拿到首包后非阻塞 drain 队列，多帧拼进一次 write syscall。
	// 压测场景 20hz×N bot 的最大成本是 syscall+futex 调度而非编码——
	// netty FlushConsolidation 同构手法。上限 256 帧/64KB 防饿死后来者。
	scratch := make([]byte, 0, 64*1024)
	var deferred *writeItem
	for {
		var item writeItem
		if deferred != nil {
			item, deferred = *deferred, nil
		} else {
			select {
			case item = <-c.queue:
			case <-c.done:
				return
			}
		}
		scratch = scratch[:0]
		c.encMu.Lock()
		// Encode 每次返回新缓冲，启用加密后原地变换安全。
		appendEncoded := func(dst, payload []byte) []byte {
			frame := c.enc.Encode(payload)
			if c.encCipher != nil {
				c.encCipher.XORKeyStream(frame, frame)
			}
			return append(dst, frame...)
		}
		frames := 0
		appendItem := func(it writeItem) {
			scratch = appendEncoded(scratch, it.payload)
			frames++
			if it.followUp != nil {
				scratch = appendEncoded(scratch, it.followUp)
				frames++
			}
		}
		appendItem(item)
		if item.barrier == nil {
		drain:
			for frames < 256 && len(scratch) < 60*1024 {
				select {
				case next := <-c.queue:
					// 登录同步帧独占一次写。批次只剩一帧空间时将整对留给下一批。
					if next.barrier != nil || frames == 255 && next.followUp != nil {
						deferred = &next
						break drain
					}
					appendItem(next)
				default:
					break drain
				}
			}
		}
		c.encMu.Unlock()
		if _, err := c.nc.Write(scratch); err != nil {
			if c.closed.Load() {
				// 主动关闭时由 Close 统一收尾，不能抢先中断读侧。
				return
			}
			c.writeErr.Store(err)
			c.shutdown()
			return
		}
		if change := item.barrier; change != nil {
			if change.secret != nil {
				if err := c.activateEncryption(change.secret); err != nil {
					// 同步等待者和后续发送者都需要看到失败，不能让已退出的写循环留下可写连接。
					c.writeErr.Store(err)
					c.shutdown()
					return
				}
			}
			change.done <- nil
		}
	}
}

// activateEncryption 在加密应答明文写出后启用双向 AES/CFB8。
// 由 writeLoop 调用：此刻读侧唯一消费者（登录流程）正等待应答完成，
// 不会并发读，因此可以安全切换读解码器状态。
func (c *Conn) activateEncryption(secret []byte) error {
	block, err := aes.NewCipher(secret)
	if err != nil {
		return fmt.Errorf("初始化 AES 失败: %w", err)
	}
	c.decMu.Lock()
	// 明文半帧残留会被当密文解，必须先拒绝而不是静默损坏。
	if pending := c.dec.Pending(); pending > 0 {
		c.decMu.Unlock()
		return fmt.Errorf("启用加密前读缓冲仍有 %d 字节明文", pending)
	}
	c.decCipher = newCFB8(block, secret, true)
	c.decMu.Unlock()
	c.encMu.Lock()
	c.encCipher = newCFB8(block, secret, false)
	c.encMu.Unlock()
	return nil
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
	return c.readFrames(buf, false)
}

func (c *Conn) readFrames(buf []byte, one bool) ([][]byte, error) {
	if c.closed.Load() {
		return nil, net.ErrClosed
	}
	c.decMu.Lock()
	if c.dec.Pending() > 0 {
		frames, err := c.feedLocked(nil, one)
		if err != nil || len(frames) > 0 {
			c.decMu.Unlock()
			return frames, err
		}
	}
	c.decMu.Unlock()
	n, err := c.nc.Read(buf)
	if c.closed.Load() {
		return nil, net.ErrClosed
	}
	if err != nil {
		// TCP 重置在不同系统上由不同的底层错误表示。保留读超时后的重试，
		// 对端正常关闭或连接中断时则立即撤销旧阶段发送权限。
		var op *net.OpError
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
			errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) ||
			errors.As(err, &op) && !op.Timeout() {
			c.shutdown()
		}
		return nil, err
	}
	c.decMu.Lock()
	defer c.decMu.Unlock()
	if c.decCipher != nil {
		c.decCipher.XORKeyStream(buf[:n], buf[:n])
	}
	return c.feedLocked(buf[:n], one)
}

func (c *Conn) feedLocked(buf []byte, one bool) ([][]byte, error) {
	if one {
		return c.dec.FeedOne(buf)
	}
	return c.dec.Feed(buf)
}

// WriteError 返回写路径首个错误（若有）。
func (c *Conn) WriteError() error {
	if v := c.writeErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

// 终止连接时先封住阶段发送，再唤醒读写双方。写循环本身也可能是发起者，
// 不能在这段一次性清理里等自己的 writeDone。
func (c *Conn) shutdown() {
	c.closeOnce.Do(func() {
		c.phase.mu.Lock()
		next := c.phase.snapshot()
		_ = next.state.Transition(StateClosed)
		c.phase.clearPhaseData()
		c.phase.binding.Store(&next)
		c.closed.Store(true)
		c.phase.mu.Unlock()
		close(c.done)
		// 初始区块还在到达时，直接关闭有未读数据的 TCP 会让服务端收到连接重置。
		// 先发送 FIN，等对端读到并结束下行。只丢弃尚在途的数据，不交给业务层。
		// 限制字节数和总时长，持续推流或不响应的对端也不能阻塞回收。
		if tcp, ok := c.nc.(*net.TCPConn); ok && tcp.CloseWrite() == nil {
			limit := time.AfterFunc(100*time.Millisecond, func() { _ = tcp.Close() })
			_, _ = io.CopyN(io.Discard, tcp, 2<<20)
			limit.Stop()
		}
		// 关闭底层连接以解除阻塞写入，再等待唯一写循环退出。
		_ = c.nc.Close()
	})
}

// Close 关闭连接并等待写循环退出。重复调用安全，关闭后 Send 返回 ErrConnClosed。
func (c *Conn) Close() error {
	c.shutdown()
	<-c.writeDone
	return nil
}

// Closed 报告连接是否已关闭。
func (c *Conn) Closed() bool { return c.closed.Load() }

// SetReadDeadline 透传读超时。
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }

// RemoteAddr 透传对端地址。
func (c *Conn) RemoteAddr() net.Addr { return c.nc.RemoteAddr() }
