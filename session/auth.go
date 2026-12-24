package session

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OnlineModeAuthenticator 正版验证挂点：服务器要求验证时，
// 客户端须先向 session server 声明加入，再发送加密应答。
// 离线压测不配置（nil）时收到加密请求即报错。
type OnlineModeAuthenticator interface {
	JoinServer(serverHash string) error
}

// SessionServerAuthenticator 基于 Mojang session server 的默认实现。
// AccessToken/SelectedProfile 来自微软登录链（authlib 等价物）。
type SessionServerAuthenticator struct {
	AccessToken     string
	SelectedProfile [16]byte
	// Endpoint 为空时用官方 join 地址；测试可指向 httptest。
	Endpoint string
	// HTTPClient 为空时用带超时的默认客户端。
	HTTPClient *http.Client
}

const defaultSessionJoinEndpoint = "https://sessionserver.mojang.com/session/minecraft/join"

// JoinServer 向 session server 声明加入 serverHash 对应的服务器。
func (a *SessionServerAuthenticator) JoinServer(serverHash string) error {
	if a == nil {
		return fmt.Errorf("session 验证器为空")
	}
	if strings.TrimSpace(a.AccessToken) == "" {
		return fmt.Errorf("缺少正版访问令牌（accessToken）")
	}
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = defaultSessionJoinEndpoint
	}
	body, err := json.Marshal(map[string]string{
		"accessToken":     a.AccessToken,
		"selectedProfile": hex.EncodeToString(a.SelectedProfile[:]),
		"serverId":        serverHash,
	})
	if err != nil {
		return fmt.Errorf("编码 session join 请求失败: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造 session join 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := a.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("session join 请求失败: %w", err)
	}
	defer resp.Body.Close()
	// 成功为 204 No Content；失败体是 JSON 错误说明。
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
		return nil
	}
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("session join 被拒绝: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(detail)))
}
