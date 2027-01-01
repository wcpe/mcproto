package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/wcpe/mcproto/version"
)

// 摘要仅携带逐版本判定所需的字段。触发者必须先用干净制品完成本地检查。
// Actions 根据所选提交重新下载模块，不接受由摘要自己指定下载地址或修订。
type summary struct {
	Format                                  int
	CLIHash, BotRevision, Module, ModuleSum string
	Results                                 map[string]evidence
}

const (
	maxEncoded = 60 << 10
	maxDecoded = 1 << 20
)

func validSum(sum string) bool {
	if !strings.HasPrefix(sum, "h1:") {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(sum[3:])
	return err == nil && len(b) == 32 && len(sum) == 47
}

func hexValue(s string, n int) bool {
	if len(s) != n {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func selectKeys[T any](src map[string]T, names ...string) map[string]T {
	out := make(map[string]T, len(names))
	for _, name := range names {
		if v, ok := src[name]; ok {
			out[name] = v
		}
	}
	return out
}

func (e evidence) sanitized() evidence {
	// 不透传扩展字典。版本与字段值已经过 check 验证，仅保留验收所用的键。
	e.Frames = selectKeys(e.Frames, "login", "spawn", "move", "slot", "heartbeat", "payload", "command", "attack", "swing", "teleport", "configuration", "known_packs", "dig", "inventory_accepted", "inventory_rejected", "window_click")
	e.Seen = selectKeys(e.Seen, "window_items", "map_chunk", "map_chunk_bulk", "spawn_entity", "spawn_entity_living")
	e.Saved = selectKeys(e.Saved, "position", "rotation", "selected", "inventory")
	e.Consumers = selectKeys(e.Consumers, "resolve", "cli", "ipc", "worker", "grpc", "mcproto")
	features := make(map[string]version.Support)
	caps, _ := version.Describe(e.Protocol)
	for name := range caps.Features {
		features[name] = e.Features[name]
	}
	e.Features = features
	actions := make(map[string]string)
	for name := range actionPackets {
		actions[name] = e.Actions[name]
	}
	e.Actions = actions
	e.Java, _, _ = strings.Cut(strings.TrimPrefix(e.Java, "1."), ".")
	start, _ := time.Parse(time.RFC3339, e.Started)
	e.Started = start.UTC().Format(time.RFC3339)
	return e
}

func exportSummary(s summary, out io.Writer) error {
	for k, e := range s.Results {
		s.Results[k] = e.sanitized()
	}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if err := json.NewEncoder(z).Encode(s); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	if len(encoded) > maxEncoded {
		return errors.New("验收摘要超过工作流输入预算")
	}
	_, err := io.WriteString(out, encoded)
	return err
}

var invalidSummary = errors.New("验收摘要格式错误、内容不完整或与目标提交不匹配")

func readSummary(in io.Reader) (summary, error) {
	var s summary
	input, err := io.ReadAll(io.LimitReader(in, maxEncoded+2))
	if err != nil || len(input) > maxEncoded+1 {
		return s, invalidSummary
	}
	encoded := strings.TrimSpace(string(input))
	if len(encoded) > maxEncoded {
		return s, invalidSummary
	}
	compressed, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return s, invalidSummary
	}
	source := bytes.NewReader(compressed)
	r, err := gzip.NewReader(source)
	if err != nil {
		return s, invalidSummary
	}
	r.Multistream(false)
	raw, err := io.ReadAll(io.LimitReader(r, maxDecoded+1))
	closed := r.Close()
	if err != nil || closed != nil || source.Len() != 0 || len(raw) > maxDecoded || json.Unmarshal(raw, &s) != nil {
		return summary{}, invalidSummary
	}
	if s.Format != 1 || !hexValue(s.BotRevision, 40) || !hexValue(s.CLIHash, 64) || !validSum(s.ModuleSum) {
		return summary{}, invalidSummary
	}
	return s, nil
}

func verifyInput(in io.Reader, path string) error {
	raw, err := os.ReadFile(path)
	var mod struct{ Path, Version, Sum, Error string }
	if err != nil || json.Unmarshal(raw, &mod) != nil || mod.Error != "" || mod.Path != "github.com/wcpe/mcproto" || !strings.HasPrefix(mod.Version, "v") || !validSum(mod.Sum) {
		return errors.New("无法核实当前提交的 Go 模块")
	}
	s, err := readSummary(in)
	if err != nil || s.Module != mod.Version || s.ModuleSum != mod.Sum {
		return invalidSummary
	}
	if !verify(s.Results, s.CLIHash, os.Stderr) {
		return invalidSummary
	}
	fmt.Fprintf(os.Stderr, "已复核 %d 个正式版，mcbot 提交 %s\n", len(s.Results), s.BotRevision)
	return nil
}
