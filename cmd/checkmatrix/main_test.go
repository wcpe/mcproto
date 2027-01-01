package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/version"
)

func TestMatrixRequiresEveryAlias(t *testing.T) {
	var out bytes.Buffer
	if verify(loadResults(t.TempDir()), "unused", &out) {
		t.Fatal("空目录不能通过")
	}
	if strings.Count(out.String(), "缺少可读结果") != len(version.Releases()) || !strings.Contains(out.String(), "1.7.3 (4)") || !strings.Contains(out.String(), "26.4.1 (779)") {
		t.Fatal("同协议的补丁版本被遗漏")
	}
}

func TestRejectStaleOrIncompleteEvidence(t *testing.T) {
	src := release{GameVersion: "26.4.1", ServerSHA1: "jar", Java: 25}
	reg := version.NewRegistry()
	pass := func() evidence {
		zero, bad, after := 0, false, 7.0
		caps, _ := version.Describe(779)
		return evidence{Version: "26.4.1", Server: "26.4.1", Protocol: 779, Ping: 779, Jar: "jar", CLIHash: "cli", Java: "25.0.2", Status: "PASS",
			Started: "2026-01-01T00:00:00Z", Observed: 31, Chat: true, Join: true, Left: true, Closed: true, Response: true, Compression: true,
			Bad: &bad, BotExit: &zero, ServerExit: &zero, Before: 8, After: &after, BlockRemoved: true, SlotSwapped: true, GameVersion: caps.GameVersion, GameAliases: caps.GameAliases, ServerJavaMajor: caps.ServerJavaMajor, GameProtocolStatus: "stable", Features: caps.Features,
			Frames:    map[string]int{"login": 1, "spawn": 1, "configuration": 1, "known_packs": 1, "teleport": 1, "move": 1, "slot": 1, "heartbeat": 1, "payload": 1, "command": 1, "attack": 1, "swing": 1, "dig": 2, "window_click": 1},
			Seen:      map[string]int{"map_chunk": 1, "window_items": 1, "spawn_entity": 1},
			Saved:     map[string]bool{"position": true, "rotation": true, "selected": true, "inventory": true},
			Consumers: map[string]bool{"resolve": true, "cli": true, "ipc": true, "worker": true, "grpc": true, "mcproto": true},
			Actions:   map[string]string{"attack": "attack", "swing": "punch", "dig": "block_dig", "chat": "chat_message", "command": "chat_command", "use_item": "use_item", "switch_item": "held_item_slot", "move": "position", "interact_entity": "use_entity"},
		}
	}
	if err := pass().check("26.4.1", 779, "cli", src, reg); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*evidence){
		"version":        func(e *evidence) { e.Server = "26.4" },
		"binary":         func(e *evidence) { e.CLIHash = "old" },
		"java":           func(e *evidence) { e.Java = "21" },
		"inventory":      func(e *evidence) { delete(e.Saved, "inventory") },
		"inventory_ack":  func(e *evidence) { e.Frames["inventory_accepted"] = 1 },
		"inventory_swap": func(e *evidence) { e.SlotSwapped = false },
		"reported_java":  func(e *evidence) { e.ServerJavaMajor = 8 },
		"status":         func(e *evidence) { e.GameProtocolStatus = "pending" },
		"alias":          func(e *evidence) { e.GameAliases = []string{"other"} },
		"known_packs":    func(e *evidence) { delete(e.Frames, "known_packs") },
		"online":         func(e *evidence) { e.Observed = 29.9 },
		"exit":           func(e *evidence) { e.ServerExit = nil },
		"effect":         func(e *evidence) { e.Before = *e.After },
		"worker":         func(e *evidence) { delete(e.Consumers, "worker") },
		"capability":     func(e *evidence) { e.Features["entity"] = version.Unsupported },
		"action":         func(e *evidence) { e.Actions["swing"] = "arm_animation" },
	} {
		e := pass()
		modify(&e)
		if e.check("26.4.1", 779, "cli", src, reg) == nil {
			t.Errorf("错误接纳 %s", name)
		}
	}
}
