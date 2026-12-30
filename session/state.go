package session

import "fmt"

// State 标记连接的协议阶段。763 登录完成后直达 play，764 起须经过配置。
type State int

const (
	StateHandshake State = iota
	StateStatus
	StateLogin
	StatePlay
	// StateConfiguration 表示已确认进入配置阶段，尚未确认配置结束。
	StateConfiguration
	// StateReconfiguring 表示已收到重配置请求，等待客户端发送确认。
	StateReconfiguring
	// StateClosed 表示连接已关闭，不再接受阶段切换或插件消息。
	StateClosed
)

func (s State) String() string {
	switch s {
	case StateHandshake:
		return "handshake"
	case StateStatus:
		return "status"
	case StateLogin:
		return "login"
	case StatePlay:
		return "play"
	case StateConfiguration:
		return "configuration"
	case StateReconfiguring:
		return "start_configuration"
	case StateClosed:
		return "closed"
	}
	return fmt.Sprintf("unknown(%d)", int(s))
}

// 合法迁移表：key 为当前状态，value 为允许的下一状态集合。
var transitions = map[State][]State{
	StateHandshake:     {StateStatus, StateLogin, StateClosed},
	StateStatus:        {StateClosed},
	StateLogin:         {StatePlay, StateConfiguration, StateClosed},
	StateConfiguration: {StatePlay, StateClosed},
	StatePlay:          {StateReconfiguring, StateClosed},
	StateReconfiguring: {StateConfiguration, StateClosed},
}

type IllegalTransitionError struct {
	From, To State
}

func (e *IllegalTransitionError) Error() string {
	return fmt.Sprintf("非法状态迁移: %s -> %s", e.From, e.To)
}

// StateMachine 跟踪单连接的状态迁移。
type StateMachine struct {
	cur State
}

func NewStateMachine() *StateMachine { return &StateMachine{cur: StateHandshake} }

// Current 返回当前状态。
func (m *StateMachine) Current() State { return m.cur }

// Transition 执行迁移；非法迁移返回错误且状态不变。
func (m *StateMachine) Transition(to State) error {
	for _, allowed := range transitions[m.cur] {
		if allowed == to {
			m.cur = to
			return nil
		}
	}
	return &IllegalTransitionError{From: m.cur, To: to}
}

// CanTransition 仅检查迁移是否合法，不执行。
func (m *StateMachine) CanTransition(to State) bool {
	for _, allowed := range transitions[m.cur] {
		if allowed == to {
			return true
		}
	}
	return false
}
