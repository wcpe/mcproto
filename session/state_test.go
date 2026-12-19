package session

import "testing"

func TestLegalTransitionChain(t *testing.T) {
	m := NewStateMachine()
	if m.Current() != StateHandshake {
		t.Fatal("初始状态应为 handshake")
	}
	if err := m.Transition(StateLogin); err != nil {
		t.Fatalf("handshake->login 应合法: %v", err)
	}
	if err := m.Transition(StatePlay); err != nil {
		t.Fatalf("login->play 应合法: %v", err)
	}
}

func TestStatusQueryPath(t *testing.T) {
	m := NewStateMachine()
	if err := m.Transition(StateStatus); err != nil {
		t.Fatalf("handshake->status 应合法: %v", err)
	}
}

func TestIllegalTransitions(t *testing.T) {
	cases := []struct {
		name string
		path []State // 先走合法路径
		to   State
	}{
		{"handshake 直达 play", nil, StatePlay},
		{"handshake 自迁移", nil, StateHandshake},
		{"login 回退 status", []State{StateLogin}, StateStatus},
		{"login 回退 handshake", []State{StateLogin}, StateHandshake},
		{"play 回退 login", []State{StateLogin, StatePlay}, StateLogin},
		{"play 回退 handshake", []State{StateLogin, StatePlay}, StateHandshake},
		{"status 进 play", []State{StateStatus}, StatePlay},
	}
	for _, c := range cases {
		m := NewStateMachine()
		for _, s := range c.path {
			if err := m.Transition(s); err != nil {
				t.Fatalf("%s: 路径迁移失败: %v", c.name, err)
			}
		}
		before := m.Current()
		if err := m.Transition(c.to); err == nil {
			t.Errorf("%s: 迁移到 %s 应判错", c.name, c.to)
		} else if _, ok := err.(*IllegalTransitionError); !ok {
			t.Errorf("%s: 错误类型应为 IllegalTransitionError, 得到 %T", c.name, err)
		}
		if m.Current() != before {
			t.Errorf("%s: 非法迁移后状态被改变", c.name)
		}
	}
}

func TestStateString(t *testing.T) {
	if StatePlay.String() != "play" {
		t.Error("StatePlay.String() 应为 play")
	}
}
