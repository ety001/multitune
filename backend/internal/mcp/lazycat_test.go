package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ety001/multitune/internal/api"
	"github.com/ety001/multitune/internal/config"
	"github.com/ety001/multitune/internal/db"
)

// 懒猫部署测试环境：文档根与媒体根指向临时目录
func newLazycatTestHandler(t *testing.T) (*api.Handler, *gin.Engine, string, string) {
	t.Helper()

	base := t.TempDir()
	docRoot := filepath.Join(base, "document")
	mediaRoot := filepath.Join(base, "media")
	for _, dir := range []string{
		filepath.Join(docRoot, "alice", "music"),
		filepath.Join(docRoot, "bob", "music"),
		filepath.Join(mediaRoot, "media", "music"),
		filepath.Join(mediaRoot, "RemoteFS", "alice", "music"),
		filepath.Join(mediaRoot, "RemoteFS", "bob", "music"),
	} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(docRoot, "alice", "music", "a.mp3"),
		filepath.Join(mediaRoot, "media", "music", "u.mp3"),
		filepath.Join(mediaRoot, "RemoteFS", "alice", "music", "r.mp3"),
	} {
		if err := os.WriteFile(f, []byte("audio"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{
		DataPath:                t.TempDir(),
		CachePath:               filepath.Join(t.TempDir(), "cache"),
		DatabaseName:            "test.db",
		MaxIdentities:           20,
		MaxPlaylistsPerIdentity: 50,
		MaxSongsPerPlaylist:     1000,
		ScanFormats:             []string{"mp3", "flac", "m4a", "aac", "ogg", "wav"},
		GINMode:                 gin.TestMode,
		StaticPath:              "/nonexistent",
		LazyCatDeploy:           true,
		LazyCatDocumentRoot:     docRoot,
		LazyCatMediaRoot:        mediaRoot,
	}

	database, err := db.New(cfg)
	if err != nil {
		t.Fatalf("创建测试数据库失败: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	h := api.NewHandler(cfg, database)
	h.SetMCPHandler(NewHandler(cfg, h))
	devDepsFn = func() api.Dependencies { return h.Dependencies() }

	return h, h.SetupRouter(), docRoot, mediaRoot
}

// 未携带 X-HC-User-ID：目录与存储源工具应返回「无法识别当前用户」
// （list_storage_sources 与 list_directory 共享同一错误措辞，与 REST 对齐）
func TestMCP_LazyCat_NoUsername(t *testing.T) {
	_, r, _, _ := newLazycatTestHandler(t)

	// list_storage_sources
	_, resp := rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_storage_sources",
		"arguments": map[string]any{},
	}, "", nil)
	result, _ := resp["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("期望 isError，实际: %v", result)
	}
	text := responseText(t, result)
	if text != "无法识别当前用户，拒绝访问文件系统" {
		t.Fatalf("错误消息不符: %s", text)
	}

	// list_directory：路径为空也应报同样的错误
	_, resp = rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_directory",
		"arguments": map[string]any{},
	}, "", nil)
	result, _ = resp["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("期望 isError，实际: %v", result)
	}
	text = responseText(t, result)
	if text != "无法识别当前用户，拒绝访问文件系统" {
		t.Fatalf("错误消息不符: %s", text)
	}
}

// 带 X-HC-User-ID=alice：目录与存储源按用户作用域
func TestMCP_LazyCat_WithUsername(t *testing.T) {
	_, r, _, mediaRoot := newLazycatTestHandler(t)
	username := map[string]string{"X-HC-User-ID": "alice"}

	// list_storage_sources：3 个根
	code, resp := rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_storage_sources",
		"arguments": map[string]any{},
	}, "", username)
	if code != 200 {
		t.Fatalf("list_storage_sources: 期望 200，实际 %d", code)
	}
	result, _ := resp["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("list_storage_sources: 意外错误: %v", result)
	}
	text := responseText(t, result)
	// 3 个根：usb / remotefs / document
	for _, want := range []string{"usb", "remotefs", "document"} {
		if !containsJSONKey(text, want) {
			t.Fatalf("缺少存储源 %s: %s", want, text)
		}
	}

	// list_directory：默认列出当前用户的远程挂载目录
	code, resp = rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_directory",
		"arguments": map[string]any{},
	}, "", username)
	if code != 200 {
		t.Fatalf("list_directory: 期望 200，实际 %d", code)
	}
	result, _ = resp["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("list_directory: 意外错误: %v", result)
	}
	text = responseText(t, result)
	// 默认目录 = alice 的远程挂载根，其直接子项是 music 目录
	if !containsJSONKey(text, "music") {
		t.Fatalf("期望 alice 远程挂载根中的 music 目录: %s", text)
	}

	// 显式路径：alice 的 music 目录包含 r.mp3
	code, resp = rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_directory",
		"arguments": map[string]any{"path": filepath.Join(mediaRoot, "RemoteFS", "alice", "music")},
	}, "", username)
	result, _ = resp["result"].(map[string]any)
	if v, ok := result["isError"].(bool); ok && v {
		t.Fatalf("期望非错误，实际: %v", result)
	}
	text = responseText(t, result)
	if !containsJSONKey(text, "r.mp3") {
		t.Fatalf("期望 alice 远程挂载 music 目录中的 r.mp3: %s", text)
	}

	// list_directory：无权限路径（bob 的文档目录）
	code, resp = rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "list_directory",
		"arguments": map[string]any{"path": "/root/document/bob/music"},
	}, "", username)
	result, _ = resp["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("期望无权限错误，实际: %v", result)
	}
	text = responseText(t, result)
	if text != "无权限访问该路径" {
		t.Fatalf("错误消息不符: %s", text)
	}
}

// 带 X-HC-User-ID=alice：create_scan_job 建任务并轮询至 done
func TestMCP_LazyCat_ScanJob(t *testing.T) {
	_, r, _, mediaRoot := newLazycatTestHandler(t)
	username := map[string]string{"X-HC-User-ID": "alice"}

	deps := devDeps(t)
	identity, err := deps.Identities.Create("懒猫身份", "#000000", 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := deps.Playlists.Create(identity.ID, "懒猫歌单", 0)
	if err != nil {
		t.Fatal(err)
	}

	// alice 的 music 目录内的文件（实际根目录由 handler 的 cfg 决定）
	code, resp := rpcHeaders(t, r, "tools/call", map[string]any{
		"name":      "create_scan_job",
		"arguments": map[string]any{"paths": []string{filepath.Join(mediaRoot, "RemoteFS", "alice", "music")}, "playlist_id": p.ID},
	}, "", username)
	if code != 200 {
		t.Fatalf("create_scan_job: 期望 200，实际 %d: %v", code, resp)
	}
	result, _ := resp["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("create_scan_job 失败: %s", responseText(t, result))
	}
	sc, _ := result["structuredContent"].(map[string]any)
	if sc == nil {
		t.Fatalf("期望 structuredContent: %v", result)
	}
	jobID, _ := sc["id"].(string)
	if jobID == "" {
		t.Fatalf("期望任务 id: %v", sc)
	}
	// 非存在路径：扫描任务应在轮询后进入 done（无匹配文件）或 error，
	// 但必须非 pending 且非 scanning
	deadline := time.Now().Add(20 * time.Second)
	status := ""
	for time.Now().Before(deadline) {
		_, resp = rpcHeaders(t, r, "tools/call", map[string]any{
			"name":      "get_scan_job",
			"arguments": map[string]any{"job_id": jobID},
		}, "", username)
		result, _ = resp["result"].(map[string]any)
		sc, _ = result["structuredContent"].(map[string]any)
		status, _ = sc["status"].(string)
		if status == "done" || status == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status != "done" {
		t.Fatalf("期望 done 或 error，实际 %s", status)
	}
}

// responseText 提取工具响应的第一个文本内容
func responseText(t *testing.T, result map[string]any) string {
	t.Helper()
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return ""
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	return text
}

// containsJSONKey 判断文本是否包含某个 key 或值（简化版子串匹配）
func containsJSONKey(text, key string) bool {
	return strings.Contains(text, key)
}
