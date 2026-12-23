package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionServerAuthenticatorJoin(t *testing.T) {
	var got map[string]string
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	var profile [16]byte
	for i := range profile {
		profile[i] = byte(0xa0 + i)
	}
	auth := &SessionServerAuthenticator{
		AccessToken:     "token-123",
		SelectedProfile: profile,
		Endpoint:        srv.URL + "/session/minecraft/join",
	}
	if err := auth.JoinServer("-1a2b3c"); err != nil {
		t.Fatalf("join 失败: %v", err)
	}
	if path != "/session/minecraft/join" {
		t.Errorf("路径 %q", path)
	}
	if got["accessToken"] != "token-123" || got["serverId"] != "-1a2b3c" {
		t.Errorf("请求体不符: %v", got)
	}
	if want := "a0a1a2a3a4a5a6a7a8a9aaabacadaeaf"; got["selectedProfile"] != want {
		t.Errorf("selectedProfile=%q 期望无连字符小写 %q", got["selectedProfile"], want)
	}
}

func TestSessionServerAuthenticatorRejects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"ForbiddenOperationException","errorMessage":"Invalid token"}`))
	}))
	defer srv.Close()

	auth := &SessionServerAuthenticator{AccessToken: "bad", Endpoint: srv.URL}
	err := auth.JoinServer("hash")
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "Invalid token") {
		t.Fatalf("期望带状态码与原因的拒绝错误，得到 %v", err)
	}
}

func TestSessionServerAuthenticatorMissingToken(t *testing.T) {
	auth := &SessionServerAuthenticator{}
	if err := auth.JoinServer("hash"); err == nil || !strings.Contains(err.Error(), "accessToken") {
		t.Fatalf("期望缺少令牌错误，得到 %v", err)
	}
}
