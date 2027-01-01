package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

// 数值来自测试夹具，只用于检查发布判定的接受与拒绝条件。
func exampleMatrix(t *testing.T) summary {
	t.Helper()
	var lock struct{ Protocols map[int32]release }
	raw, err := data.Protos.ReadFile("sources.json")
	if err != nil || json.Unmarshal(raw, &lock) != nil {
		t.Fatal("无法装载来源")
	}
	s := summary{Format: 1, Module: "v0.0.0-example", ModuleSum: "h1:" + base64.StdEncoding.EncodeToString(make([]byte, 32)), CLIHash: strings.Repeat("a", 64), BotRevision: strings.Repeat("b", 40), Results: map[string]evidence{}}
	for name, p := range version.Releases() {
		zero, bad, after := 0, false, 6.5
		caps, _ := version.Describe(p)
		src := lock.Protocols[p]
		jar := src.ServerSHA1
		if src.GameVersion != name {
			jar = src.AliasServerSHA1[name]
		}
		e := evidence{
			Version: name, Server: name, Protocol: p, Ping: p, Jar: jar, CLIHash: s.CLIHash, Java: fmt.Sprint(src.Java), Status: "PASS", Started: "2026-01-01T00:00:00Z", Observed: 31, Chat: true, Join: true, Left: true, Closed: true, Response: true, Compression: p > 5,
			Bad: &bad, BotExit: &zero, ServerExit: &zero, Before: 8, After: &after, BlockRemoved: true, SlotSwapped: true, GameVersion: caps.GameVersion, GameAliases: caps.GameAliases, ServerJavaMajor: caps.ServerJavaMajor, GameProtocolStatus: "stable", Features: caps.Features,
			Frames:    map[string]int{"login": 1, "spawn": 1, "move": 1, "slot": 1, "heartbeat": 1, "payload": 1, "command": 1, "attack": 1, "swing": 1, "dig": 2, "window_click": 1},
			Seen:      map[string]int{"map_chunk": 1, "window_items": 1, "spawn_entity": 1},
			Saved:     map[string]bool{"position": true, "rotation": true, "selected": true, "inventory": true},
			Consumers: map[string]bool{"resolve": true, "cli": true, "ipc": true, "worker": true, "grpc": true, "mcproto": true},
			Actions:   map[string]string{"attack": "use_entity", "swing": "arm_animation", "dig": "block_dig", "chat": "chat_message", "command": "chat_command", "use_item": "use_item", "switch_item": "held_item_slot", "move": "position", "interact_entity": "use_entity"},
		}
		if p < 755 {
			e.Frames["inventory_accepted"] = 1
		}
		if p < 107 {
			e.Actions["use_item"] = "block_place"
		} else {
			e.Frames["teleport"] = 1
		}
		if p < 759 {
			e.Actions["chat"] = "chat"
			e.Actions["command"] = "chat"
		}
		if p >= 764 {
			e.Frames["configuration"] = 1
		}
		if p >= 766 {
			e.Frames["known_packs"] = 1
		}
		if p >= 775 {
			e.Actions["attack"] = "attack"
		}
		if p >= 777 {
			e.Actions["swing"] = "punch"
		}
		s.Results[name] = e
	}
	return s
}

func TestReleaseSummary(t *testing.T) {
	s := exampleMatrix(t)
	if !verify(s.Results, s.CLIHash, os.Stderr) {
		t.Fatal("完整的测试矩阵被拒绝")
	}
	e := s.Results["1.7.2"]
	e.Java = "1.8.0-example-only"
	e.Frames["example-only"] = 123
	e.Actions["example-only"] = "example-only"
	e.Features["example-only"] = version.Unverified
	s.Results["1.7.2"] = e
	var packed bytes.Buffer
	if err := exportSummary(s, &packed); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(packed.String())
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := io.ReadAll(r)
	if err != nil || bytes.Contains(doc, []byte("example-only")) {
		t.Fatal("摘要携带额外字段")
	}
	r.Close()
	path := filepath.Join(t.TempDir(), "module.json")
	save := func(ver, sum string) {
		data, _ := json.Marshal(map[string]string{"Path": "github.com/wcpe/mcproto", "Version": ver, "Sum": sum})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func() error { return verifyInput(bytes.NewReader(packed.Bytes()), path) }
	save(s.Module, s.ModuleSum)
	if err := check(); err != nil {
		t.Fatal(err)
	}
	save(s.Module, "h1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if check() == nil {
		t.Fatal("模块内容不匹配仍被接受")
	}
	save("v0.0.0-other", s.ModuleSum)
	if check() == nil {
		t.Fatal("模块版本不匹配仍被接受")
	}
	save(s.Module, s.ModuleSum)
	delete(s.Results, "1.7.3")
	packed.Reset()
	if err := exportSummary(s, &packed); err != nil {
		t.Fatal(err)
	}
	if check() == nil {
		t.Fatal("同协议补丁版缺项没有阻断发布")
	}
}

func TestInvalidReleaseInput(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(make([]byte, maxDecoded+1))
	z.Close()
	for _, bad := range []string{"", "not base64", strings.Repeat("a", maxEncoded+2), base64.StdEncoding.EncodeToString(buf.Bytes())} {
		if _, err := readSummary(strings.NewReader(bad)); err == nil {
			t.Fatal("错误摘要没有被拒绝")
		}
	}
}
