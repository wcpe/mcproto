package modproto

// HandshakeStatus 表示加载器协商的可观察结果。
type HandshakeStatus string

const (
	// HandshakeNotAttempted 表示尚未收到真实协商请求。
	HandshakeNotAttempted HandshakeStatus = "not_attempted"
	// HandshakeInProgress 表示服务端已发起真实协商，但尚未完成。
	HandshakeInProgress HandshakeStatus = "in_progress"
	// HandshakeCompleted 表示对应加载器的真实握手已完成。
	HandshakeCompleted HandshakeStatus = "completed"
	// HandshakeSkipped 表示该加载器没有强制握手，或服务端没有发起协商。
	HandshakeSkipped HandshakeStatus = "skipped"
	// HandshakeFailed 表示真实协商已经失败。
	HandshakeFailed HandshakeStatus = "failed"
)

// HandshakeObservation 是消费端可以安全记录的加载器协商结论。
// Brand 和频道注册只表示画像声明，不能单独生成 HandshakeCompleted。
type HandshakeObservation struct {
	Loader LoaderKind
	Phase  string
	Status HandshakeStatus
	Reason string
}

func notAttempted(loader LoaderKind, phase string) HandshakeObservation {
	return HandshakeObservation{Loader: loader, Phase: phase, Status: HandshakeNotAttempted}
}

func (o HandshakeObservation) isTerminal() bool {
	return o.Status == HandshakeCompleted || o.Status == HandshakeSkipped || o.Status == HandshakeFailed
}
