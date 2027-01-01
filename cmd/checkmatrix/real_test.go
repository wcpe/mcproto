//go:build realvanilla

package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"io"
	"os"
	"testing"

	"github.com/wcpe/mcproto/data"
)

// TestRealVanillaMatrix 只核对当前开发程序与外部原版服记录。
// 这里允许本地协议模块联调，不会生成发布摘要，也不会执行传入的二进制。
func TestRealVanillaMatrix(t *testing.T) {
	dir, cli := os.Getenv("MCBOT_MATRIX_DIR"), os.Getenv("MCBOT_MATRIX_CLI")
	if dir == "" || cli == "" {
		t.Fatal("请提供 MCBOT_MATRIX_DIR 和 MCBOT_MATRIX_CLI")
	}
	info, err := buildinfo.ReadFile(cli)
	if err != nil || info.Path != "github.com/wcpe/mcbot/cmd/mcbot" {
		t.Fatal("需要 mcbot CLI 制品")
	}
	f, err := os.Open(cli)
	if err != nil {
		t.Fatal("无法读取 CLI")
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal("无法读取 CLI 摘要")
	}
	results := loadResults(dir)
	if !verify(results, hex.EncodeToString(h.Sum(nil)), os.Stderr) {
		t.Fatal("开发矩阵证据不完整")
	}
	for name, result := range results {
		if !result.Consumers["mcproto"] {
			t.Errorf("缺少 %s 的独立协议会话", name)
		}
	}
	t.Logf("已核对 %d 个正式版、%d 个协议的开发记录。正式模块另行验证。", len(results), len(data.Versions))
}
