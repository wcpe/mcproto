package session

import "fmt"

// 协议连接状态机：握手包决定后续状态走向。
// handshake 之后只能二选一进入 status（服务器列表 ping）或 login（进服）；
// login 成功后进入 play。状态不可逆、不可跳跃——非法迁移是编程错误或
// 对端不合法行为，必须显式报错而非静默忽略。

type State int

const (
	StateHandshake State = iota
	StateStatus
	StateLogin
	StatePlay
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
	}
	return fmt.Sprintf("unknown(%d)", int(s))
}

// 合法迁移表：key 为当前状态，value 为允许的下一状态集合。
var transitions = map[State][]State{
	StateHandshake: {StateStatus, StateLogin},
	StateStatus:    {}, // status 完成后连接直接关闭
	StateLogin:     {StatePlay},
	StatePlay:      {},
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
