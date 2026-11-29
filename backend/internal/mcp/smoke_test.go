package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ety001/multitune/internal/api"
	"github.com/ety001/multitune/internal/config"
	"github.com/ety001/multitune/internal/db"
	"github.com/gin-gonic/gin"
)

// newTestHandler 构造临时数据库的测试 handler（非懒猫部署）
func newTestHandler(t *testing.T) (*api.Handler, *config.Config) {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{
		DataPath:                filepath.Join(tmp, "data"),
		CachePath:               filepath.Join(tmp, "cache"),
		DatabaseName:            "test.db",
		MaxIdentities:           20,
		MaxPlaylistsPerIdentity: 50,
		MaxSongsPerPlaylist:     1000,
		ScanFormats:             []string{"mp3", "flac"},
		GINMode:                 gin.TestMode,
		StaticPath:              "/nonexistent",
	}
	database, err := db.New(cfg)
	if err != nil {
		t.Fatalf("创建测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	gin.DefaultWriter = os.NewFile(0, os.DevNull)
	return api.NewHandler(cfg, database), cfg
}

// setupMCP 挂载 MCP handler 并构建路由
func setupMCP(t *testing.T) (*api.Handler, *config.Config, *gin.Engine) {
	t.Helper()
	h, cfg := newTestHandler(t)
	h.SetMCPHandler(NewHandler(cfg, h))
	devDepsFn = func() api.Dependencies { return h.Dependencies() }
	return h, cfg, h.SetupRouter()
}

// rpc 发起单次 JSON-RPC 请求
func rpc(t *testing.T, r *gin.Engine, method string, params any, key string) (int, map[string]any) {
	t.Helper()
	return rpcHeaders(t, r, method, params, key, nil)
}

// rpcHeaders 发起单次 JSON-RPC 请求并附加自定义头（如 X-HC-User-ID）
func rpcHeaders(t *testing.T, r *gin.Engine, method string, params any, key string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body.String())
	}
	return w.Code, resp
}

// callTool 调用工具并返回 (isError, structuredContent, textContent)
func callTool(t *testing.T, r *gin.Engine, name string, args map[string]any) (bool, map[string]any, string) {
	t.Helper()
	return callToolHeaders(t, r, name, args, nil)
}

// callToolHeaders 带额外头部调用工具
func callToolHeaders(t *testing.T, r *gin.Engine, name string, args map[string]any, headers map[string]string) (bool, map[string]any, string) {
	t.Helper()
	code, resp := rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	}, "", headers)
	if code != 200 {
		t.Fatalf("tools/call %s 返回 HTTP %d: %v", name, code, resp)
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("tools/call %s 无 result: %v", name, resp)
	}
	isError, _ := result["isError"].(bool)
	sc, _ := result["structuredContent"].(map[string]any)
	text := ""
	if content, ok := result["content"].([]any); ok && len(content) > 0 {
		if first, ok := content[0].(map[string]any); ok {
			text, _ = first["text"].(string)
		}
	}
	return isError, sc, text
}

func TestMCP_Initialize(t *testing.T) {
	_, _, r := setupMCP(t)
	code, resp := rpc(t, r, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "0.0.0"},
	}, "")
	if code != 200 {
		t.Fatalf("initialize 返回 HTTP %d: %v", code, resp)
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize 无 result: %v", resp)
	}
	if result["protocolVersion"] != "2025-06-18" {
		t.Errorf("协议版本错误: %v", result["protocolVersion"])
	}
	serverInfo, ok := result["serverInfo"].(map[string]any)
	if !ok {
		t.Fatalf("initialize 无 serverInfo: %v", resp)
	}
	if serverInfo["name"] != "multitune" {
		t.Errorf("serverInfo.name 错误: %v", serverInfo["name"])
	}
	if serverInfo["version"] != Version {
		t.Errorf("serverInfo.version 应为 %s，got %v", Version, serverInfo["version"])
	}
}

func TestMCP_ToolsList(t *testing.T) {
	_, _, r := setupMCP(t)
	code, resp := rpc(t, r, "tools/list", map[string]any{}, "")
	if code != 200 {
		t.Fatalf("tools/list 返回 HTTP %d: %v", code, resp)
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("tools/list 无 result: %v", resp)
	}
	tools, ok := result["tools"].([]any)
	if !ok {
		t.Fatalf("tools/list 无 tools: %v", resp)
	}
	if len(tools) != 24 {
		t.Fatalf("工具数量错误: got %d, want 24", len(tools))
	}
	want := map[string]bool{
		"list_identities": false, "get_identity": false, "create_identity": false,
		"update_identity": false, "delete_identity": false, "set_default_identity": false,
		"list_playlists": false, "get_playlist": false, "create_playlist": false,
		"update_playlist": false, "delete_playlist": false, "add_songs_to_playlist": false,
		"remove_song_from_playlist": false, "update_playlist_song_order": false,
		"search_songs": false, "get_song": false,
		"get_playback_state": false, "get_playlist_progress": false, "save_playback_state": false,
		"list_storage_sources": false, "list_directory": false,
		"create_scan_job": false, "get_scan_job": false, "list_scan_jobs": false,
	}
	for _, tool := range tools {
		name, _ := tool.(map[string]any)["name"].(string)
		if _, ok := want[name]; !ok {
			t.Errorf("未知工具: %s", name)
			continue
		}
		want[name] = true
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("缺少工具: %s", name)
		}
	}
}

func TestMCP_APIKeyAuth(t *testing.T) {
	h, cfg := newTestHandler(t)
	cfg.MCPAPIKey = "test-secret-key"
	h.SetMCPHandler(NewHandler(cfg, h))
	r := h.SetupRouter()

	// 无凭证 → 401
	code, _ := rpc(t, r, "tools/list", map[string]any{}, "")
	if code != http.StatusUnauthorized {
		t.Errorf("无凭证应返回 401, got %d", code)
	}

	// 错误凭证 → 401
	code, _ = rpc(t, r, "tools/list", map[string]any{}, "wrong-key")
	if code != http.StatusUnauthorized {
		t.Errorf("错误凭证应返回 401, got %d", code)
	}

	// 正确凭证 → 200
	code, _ = rpc(t, r, "tools/list", map[string]any{}, "test-secret-key")
	if code != http.StatusOK {
		t.Errorf("正确凭证应返回 200, got %d", code)
	}
}

func TestMCP_DisabledRoutes(t *testing.T) {
	h, _ := newTestHandler(t)
	// 未挂载 MCP handler：/mcp 不存在 → 404（由 NoRoute 兜底）
	r := h.SetupRouter()
	code, _ := rpc(t, r, "tools/list", map[string]any{}, "")
	if code != http.StatusNotFound {
		t.Errorf("未挂载 MCP 时 /mcp 应返回 404, got %d", code)
	}
}
