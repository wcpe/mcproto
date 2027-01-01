// checkmatrix 在发布前读取外部生成的 mcbot 真服结果。只报告缺项和版本名，
// 不输出本机路径、服务端日志、聊天内容或角色信息。
package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/version"
)

type release struct {
	GameVersion, ServerSHA1 string
	AliasServerSHA1         map[string]string
	Java                    int
}

type evidence struct {
	SlotSwapped                                     bool     `json:"slot_swapped"`
	ServerJavaMajor                                 int      `json:"server_java_major"`
	GameProtocolStatus                              string   `json:"game_protocol_status"`
	GameVersion                                     string   `json:"game_version"`
	GameAliases                                     []string `json:"game_version_aliases"`
	Version, Server, Jar, Java, Status, Started     string
	CLIHash                                         string `json:"cli_sha256"`
	Protocol, Ping                                  int32
	Join, Chat, Left, Closed, Response, Compression bool
	Bad                                             *bool
	BotExit                                         *int     `json:"bot_exit"`
	ServerExit                                      *int     `json:"server_exit"`
	Observed                                        float64  `json:"observed_s"`
	Before                                          float64  `json:"hp_before"`
	After                                           *float64 `json:"hp_after"`
	BlockRemoved                                    bool     `json:"block_removed"`
	Frames, Seen                                    map[string]int
	Saved, Consumers                                map[string]bool
	Features                                        map[string]version.Support
	Actions                                         map[string]string
}

func main() {
	dir := flag.String("dir", "", "逐版本验收结果目录")
	cli := flag.String("cli", "", "参与验收的 mcbot 可执行文件")
	module := flag.String("mcproto", "", "验收时锁定的 mcproto 模块版本")
	export := flag.Bool("export", false, "将脱敏验收摘要写入标准输出，供手动发布校验")
	download := flag.String("verify-input", "", "从标准输入复核摘要，并与指定的 Go 模块下载记录核对")
	flag.Parse()
	if *download != "" && *dir == "" && *cli == "" && *module == "" && !*export && flag.NArg() == 0 {
		if err := verifyInput(os.Stdin, *download); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *dir == "" || *cli == "" || *module == "" || *download != "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	meta, err := consumer(*cli, *module)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	meta.Results = loadResults(*dir)
	if !verify(meta.Results, meta.CLIHash, os.Stderr) {
		os.Exit(1)
	}
	if *export {
		if err := exportSummary(meta, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Printf("通过 %d 个正式版、%d 个协议，mcbot %s，mcproto %s\n", len(meta.Results), len(data.Versions), meta.BotRevision, *module)
}

// 版本取自实际构建信息，不接受本地路径替换、开发占位版本或脏工作区构建。
func consumer(path, want string) (summary, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil || info.Path != "github.com/wcpe/mcbot/cmd/mcbot" {
		return summary{}, fmt.Errorf("不是 mcbot 命令行制品")
	}
	revision := ""
	clean := false
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			revision = s.Value
		}
		if s.Key == "vcs.modified" {
			clean = s.Value == "false"
		}
	}
	for _, d := range info.Deps {
		if d.Path != "github.com/wcpe/mcproto" {
			continue
		}
		if !clean || d.Replace != nil || d.Version != want || !strings.HasPrefix(want, "v") || !validSum(d.Sum) || !hexValue(revision, 40) {
			break
		}
		file, err := os.Open(path)
		if err != nil {
			break
		}
		defer file.Close()
		h := sha256.New()
		if _, err = io.Copy(h, file); err != nil {
			break
		}
		return summary{Format: 1, CLIHash: hex.EncodeToString(h.Sum(nil)), BotRevision: revision, Module: d.Version, ModuleSum: d.Sum}, nil
	}
	return summary{}, fmt.Errorf("无法确认消费端提交或锁定的 mcproto 模块版本与校验和")
}

func loadResults(dir string) map[string]evidence {
	results := make(map[string]evidence)
	for name := range version.Releases() {
		path := filepath.Join(dir, name, "check.json")
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		raw, err := os.ReadFile(path)
		var e evidence
		if err == nil && json.Unmarshal(raw, &e) == nil {
			results[name] = e
		}
	}
	return results
}

func verify(results map[string]evidence, digest string, out io.Writer) bool {
	raw, err := data.Protos.ReadFile("sources.json")
	var lock struct{ Protocols map[int32]release }
	if err != nil || json.Unmarshal(raw, &lock) != nil {
		fmt.Fprintln(out, "无法读取版本来源")
		return false
	}
	all := version.Releases()
	names := make([]string, 0, len(all))
	for name := range all {
		names = append(names, name)
	}
	sort.Strings(names)
	valid := len(names) > 0 && len(results) == len(names)
	reg := version.NewRegistry()
	for _, name := range names {
		p := all[name]
		e, ok := results[name]
		if !ok {
			fmt.Fprintf(out, "%s (%d) 缺少可读结果\n", name, p)
			valid = false
			continue
		}
		if err := e.check(name, p, digest, lock.Protocols[p], reg); err != nil {
			fmt.Fprintf(out, "%s (%d) %v\n", name, p, err)
			valid = false
		}
	}
	return valid
}

func (e evidence) check(name string, p int32, digest string, src release, reg *version.Registry) error {
	jar := src.ServerSHA1
	if src.GameVersion != name {
		jar = src.AliasServerSHA1[name]
	}
	java, _, _ := strings.Cut(strings.TrimPrefix(e.Java, "1."), ".")
	if e.Status != "PASS" || e.Version != name || e.Server != name || e.Protocol != p || e.Ping != p || jar == "" || jar != e.Jar || java != strconv.Itoa(src.Java) || e.CLIHash != digest {
		return fmt.Errorf("版本、制品或运行时不匹配")
	}
	if _, err := time.Parse(time.RFC3339, e.Started); err != nil || e.Observed < 30 {
		return fmt.Errorf("缺少时间或在线不足 30 秒")
	}
	if !e.Join || !e.Chat || !e.Response || !e.Left || !e.Closed || e.Bad == nil || *e.Bad || e.BotExit == nil || *e.BotExit != 0 || e.ServerExit == nil || *e.ServerExit != 0 {
		return fmt.Errorf("服务器会话或收尾失败")
	}
	caps, ok := version.Describe(p)
	if !ok || e.Compression != caps.Layout.Compression {
		return fmt.Errorf("压缩协商与协议不符")
	}
	for _, k := range []string{"login", "spawn", "move", "slot", "heartbeat", "payload", "command", "attack", "swing"} {
		if e.Frames[k] <= 0 {
			return fmt.Errorf("缺少线上帧 %s", k)
		}
	}
	for key, needed := range map[string]bool{"teleport": caps.Layout.TeleportID, "configuration": caps.Layout.Configuration, "known_packs": caps.Layout.KnownPacks} {
		if (e.Frames[key] > 0) != needed {
			return fmt.Errorf("握手步骤不符 %s", key)
		}
	}
	if !e.BlockRemoved || e.Frames["dig"] < 2 || e.After == nil || *e.After < 0 || *e.After >= e.Before || e.Seen["window_items"] < 1 || e.Seen["map_chunk"]+e.Seen["map_chunk_bulk"] < 1 || e.Seen["spawn_entity"]+e.Seen["spawn_entity_living"] < 1 {
		return fmt.Errorf("缺少背包、区块或服务端动作结果")
	}
	if e.GameProtocolStatus != "stable" || e.GameVersion != caps.GameVersion || e.ServerJavaMajor != caps.ServerJavaMajor || !slices.Equal(e.GameAliases, caps.GameAliases) {
		return fmt.Errorf("消费端的版本名、别名、运行时或准入状态不符")
	}
	if !e.SlotSwapped || e.Frames["window_click"] != 1 || e.Frames["inventory_rejected"] != 0 ||
		caps.Layout.Transaction && e.Frames["inventory_accepted"] != 1 ||
		!caps.Layout.Transaction && e.Frames["inventory_accepted"] != 0 {
		return fmt.Errorf("缺少换槽或交易确认，或交易被拒绝")
	}
	for _, key := range []string{"position", "rotation", "selected", "inventory"} {
		if !e.Saved[key] {
			return fmt.Errorf("存档缺少 %s", key)
		}
	}
	for _, key := range []string{"resolve", "cli", "ipc", "worker", "grpc", "mcproto"} {
		if !e.Consumers[key] {
			return fmt.Errorf("未验证入口 %s", key)
		}
	}
	for feature, status := range caps.Features {
		if e.Features[feature] != status {
			return fmt.Errorf("能力不符 %s", feature)
		}
	}
	r, err := reg.Load(p)
	if err != nil {
		return fmt.Errorf("协议表不可用")
	}
	for action, packet := range actionPackets {
		expected := caps.Layout.ActionPacket(action, packet)
		if _, ok := r.PacketID("play", "toServer", expected); !ok || e.Actions[action] != expected {
			return fmt.Errorf("动作与上行包表不符 %s", action)
		}
	}
	return nil
}

var actionPackets = map[string]string{"attack": "use_entity", "swing": "arm_animation", "dig": "block_dig", "chat": "chat_message", "command": "chat_command", "use_item": "use_item", "switch_item": "held_item_slot", "move": "position", "interact_entity": "use_entity"}
