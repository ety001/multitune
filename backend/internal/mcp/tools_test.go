package mcp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ety001/multitune/internal/api"
	"github.com/gin-gonic/gin"
)

// --- 测试数据准备 -------------------------------------------------------

// createIdentityViaTool 通过 MCP 工具新建身份并返回其 ID
func createIdentityViaTool(t *testing.T, r *gin.Engine, name string) string {
	t.Helper()
	isError, sc, text := callTool(t, r, "create_identity", map[string]any{"name": name})
	if isError {
		t.Fatalf("create_identity 失败: %s", text)
	}
	id, _ := sc["id"].(string)
	if id == "" {
		t.Fatalf("create_identity 返回空 ID: %v", sc)
	}
	return id
}

// createPlaylistViaTool 通过 MCP 工具新建歌单并返回其 ID
func createPlaylistViaTool(t *testing.T, r *gin.Engine, identityID, name string) string {
	t.Helper()
	isError, sc, text := callTool(t, r, "create_playlist", map[string]any{"identity_id": identityID, "name": name})
	if isError {
		t.Fatalf("create_playlist 失败: %s", text)
	}
	id, _ := sc["id"].(string)
	if id == "" {
		t.Fatalf("create_playlist 返回空 ID: %v", sc)
	}
	return id
}

// devDepsFn 由 setupMCP 注入，供测试直接访问 repository
var devDepsFn func() api.Dependencies

func devDeps(t *testing.T) api.Dependencies {
	t.Helper()
	if devDepsFn == nil {
		t.Fatal("devDepsFn 未初始化")
	}
	return devDepsFn()
}

// --- 身份工具 -----------------------------------------------------------

func TestMCP_ListIdentities_Empty(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, sc, _ := callTool(t, r, "list_identities", map[string]any{})
	if isError {
		t.Fatalf("list_identities 失败: %v", sc)
	}
	if total, _ := sc["total"].(float64); total != 0 {
		t.Errorf("空库 total 应为 0, got %v", sc["total"])
	}
}

func TestMCP_CreateAndGetIdentity(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "测试身份")

	isError, sc, text := callTool(t, r, "get_identity", map[string]any{"identity_id": id})
	if isError {
		t.Fatalf("get_identity 失败: %s", text)
	}
	if sc["name"] != "测试身份" {
		t.Errorf("身份名称错误: got %v", sc["name"])
	}
}

func TestMCP_GetIdentity_NotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, text := callTool(t, r, "get_identity", map[string]any{"identity_id": "not-exist"})
	if !isError {
		t.Error("get_identity(不存在) 应返回 isError")
	}
	if text == "" {
		t.Error("错误消息为空")
	}
}

func TestMCP_CreateIdentity_EmptyName(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, text := callTool(t, r, "create_identity", map[string]any{"name": ""})
	if !isError {
		t.Error("空名称应返回 isError")
	}
	if text == "" {
		t.Error("错误消息为空")
	}
}

func TestMCP_UpdateIdentity(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "旧名字")
	isError, sc, text := callTool(t, r, "update_identity", map[string]any{"identity_id": id, "name": "新名字"})
	if isError {
		t.Fatalf("update_identity 失败: %s", text)
	}
	if sc["name"] != "新名字" {
		t.Errorf("名称未更新: got %v", sc["name"])
	}
}

func TestMCP_DeleteIdentity(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "待删身份")
	isError, sc, text := callTool(t, r, "delete_identity", map[string]any{"identity_id": id})
	if isError {
		t.Fatalf("delete_identity 失败: %s", text)
	}
	if sc["deleted"] != true {
		t.Errorf("deleted 应为 true: got %v", sc["deleted"])
	}
	// 删除后再查 → 错误
	isError, _, _ = callTool(t, r, "get_identity", map[string]any{"identity_id": id})
	if !isError {
		t.Error("删除后 get_identity 应返回 isError")
	}
}

func TestMCP_SetDefaultIdentity(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "默认目标")
	isError, sc, text := callTool(t, r, "set_default_identity", map[string]any{"identity_id": id})
	if isError {
		t.Fatalf("set_default_identity 失败: %s", text)
	}
	if sc["is_default"] != true {
		t.Errorf("is_default 应为 true: got %v", sc["is_default"])
	}
}

// --- 歌单工具 -----------------------------------------------------------

func TestMCP_ListPlaylists_WindowThreshold(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "阈值身份")
	createPlaylistViaTool(t, r, id, "阈值歌单")

	isError, sc, text := callTool(t, r, "list_playlists", map[string]any{"identity_id": id})
	if isError {
		t.Fatalf("list_playlists 失败: %s", text)
	}
	// window_threshold 应等于配置的 PlaylistWindowThreshold（默认 36，而 MaxPlaylistsPerIdentity 为 50）
	if sc["window_threshold"] != float64(36) {
		t.Errorf("window_threshold 应为 36, got %v", sc["window_threshold"])
	}
}

func TestMCP_ListPlaylists_IdentityNotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, _ := callTool(t, r, "list_playlists", map[string]any{"identity_id": "nope"})
	if !isError {
		t.Error("identity_id 不存在应返回 isError")
	}
}

func TestMCP_CreateAndGetPlaylist(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "歌单身份")
	pid := createPlaylistViaTool(t, r, id, "我的歌单")

	isError, sc, text := callTool(t, r, "get_playlist", map[string]any{"playlist_id": pid})
	if isError {
		t.Fatalf("get_playlist 失败: %s", text)
	}
	if sc["name"] != "我的歌单" {
		t.Errorf("歌单名称错误: got %v", sc["name"])
	}
	songs, ok := sc["songs"].([]any)
	if !ok || len(songs) != 0 {
		t.Errorf("新歌单应为空: got %v", sc["songs"])
	}
}

func TestMCP_CreatePlaylist_EmptyName(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "名称身份")
	isError, _, _ := callTool(t, r, "create_playlist", map[string]any{"identity_id": id, "name": ""})
	if !isError {
		t.Error("空名称应返回 isError")
	}
}

func TestMCP_AddSongsAndOrder(t *testing.T) {
	_, _, r := setupMCP(t)
	deps := devDeps(t)
	id := createIdentityViaTool(t, r, "加歌身份")
	pid := createPlaylistViaTool(t, r, id, "加歌歌单")

	// 直接经 repository 创建歌曲
	tmp := t.TempDir()
	f1 := filepath.Join(tmp, "a.mp3")
	os.WriteFile(f1, []byte("audio"), 0644)
	f2 := filepath.Join(tmp, "b.mp3")
	os.WriteFile(f2, []byte("audio"), 0644)
	s1, err := deps.Songs.Upsert(f1, "local", "歌曲A", "", "", 100)
	if err != nil {
		t.Fatalf("创建歌曲A失败: %v", err)
	}
	s2, err := deps.Songs.Upsert(f2, "local", "歌曲B", "", "", 100)
	if err != nil {
		t.Fatalf("创建歌曲B失败: %v", err)
	}

	isError, sc, text := callTool(t, r, "add_songs_to_playlist", map[string]any{"playlist_id": pid, "song_ids": []any{s1.Song.ID, s2.Song.ID}})
	if isError {
		t.Fatalf("add_songs_to_playlist 失败: %s", text)
	}
	if added, _ := sc["added"].(float64); added != 2 {
		t.Errorf("added 应为 2: got %v", sc["added"])
	}

	// 查询确认
	isError, sc, _ = callTool(t, r, "get_playlist", map[string]any{"playlist_id": pid})
	if isError {
		t.Fatalf("get_playlist 失败")
	}
	songIDs, _ := sc["song_ids"].([]any)
	if len(songIDs) != 2 {
		t.Errorf("song_ids 长度应为 2: got %v", songIDs)
	}

	// 调整顺序：B, A
	isError, _, text = callTool(t, r, "update_playlist_song_order", map[string]any{"playlist_id": pid, "song_ids": []any{s2.Song.ID, s1.Song.ID}})
	if isError {
		t.Fatalf("update_playlist_song_order 失败: %s", text)
	}
	isError, sc, _ = callTool(t, r, "get_playlist", map[string]any{"playlist_id": pid})
	if isError {
		t.Fatalf("get_playlist 失败")
	}
	songIDs, _ = sc["song_ids"].([]any)
	if len(songIDs) != 2 || songIDs[0] != s2.Song.ID || songIDs[1] != s1.Song.ID {
		t.Errorf("顺序未更新: got %v", songIDs)
	}

	// 移除一首
	isError, sc, _ = callTool(t, r, "remove_song_from_playlist", map[string]any{"playlist_id": pid, "song_id": s1.Song.ID})
	if isError {
		t.Fatalf("remove_song_from_playlist 失败")
	}
	if sc["deleted"] != true {
		t.Errorf("deleted 应为 true: got %v", sc["deleted"])
	}

	// 移除后仅剩一首
	isError, sc, _ = callTool(t, r, "get_playlist", map[string]any{"playlist_id": pid})
	if isError {
		t.Fatalf("get_playlist 失败")
	}
	songIDs, _ = sc["song_ids"].([]any)
	if len(songIDs) != 1 || songIDs[0] != s2.Song.ID {
		t.Errorf("移除后 song_ids 应为 [B]: got %v", songIDs)
	}
}

func TestMCP_UpdatePlaylistSongOrder_SongNotInPlaylist(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "顺序身份")
	pid := createPlaylistViaTool(t, r, id, "顺序歌单")
	isError, _, _ := callTool(t, r, "update_playlist_song_order", map[string]any{"playlist_id": pid, "song_ids": []any{"not-exist"}})
	if !isError {
		t.Error("歌曲不在歌单中应返回 isError")
	}
}

func TestMCP_AddSongs_PlaylistNotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, text := callTool(t, r, "add_songs_to_playlist", map[string]any{"playlist_id": "nope", "song_ids": []any{"x"}})
	if !isError {
		t.Error("歌单不存在应返回 isError")
	}
	if text == "" {
		t.Error("错误消息为空")
	}
}

// --- 歌曲工具 -----------------------------------------------------------

func TestMCP_SearchSongs_Empty(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, sc, _ := callTool(t, r, "search_songs", map[string]any{})
	if isError {
		t.Fatalf("search_songs 失败: %v", sc)
	}
	if total, _ := sc["total"].(float64); total != 0 {
		t.Errorf("空库 total 应为 0: got %v", sc["total"])
	}
}

func TestMCP_GetSong_NotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, _ := callTool(t, r, "get_song", map[string]any{"song_id": "nope"})
	if !isError {
		t.Error("歌曲不存在应返回 isError")
	}
}

// --- 播放状态 -----------------------------------------------------------

func TestMCP_GetPlaybackState_Default(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "播放身份")
	isError, sc, text := callTool(t, r, "get_playback_state", map[string]any{"identity_id": id})
	if isError {
		t.Fatalf("get_playback_state 失败: %s", text)
	}
	if sc["identity_id"] != id {
		t.Errorf("identity_id 错误: got %v", sc["identity_id"])
	}
	if sc["position"] != float64(0) {
		t.Errorf("默认 position 应为 0: got %v", sc["position"])
	}
	if sc["mode"] != "order" {
		t.Errorf("默认 mode 应为 order: got %v", sc["mode"])
	}
}

func TestMCP_SavePlaybackState(t *testing.T) {
	_, _, r := setupMCP(t)
	deps := devDeps(t)
	id := createIdentityViaTool(t, r, "保存身份")
	pid := createPlaylistViaTool(t, r, id, "保存歌单")

	tmp := t.TempDir()
	f := filepath.Join(tmp, "x.mp3")
	os.WriteFile(f, []byte("a"), 0644)
	s, err := deps.Songs.Upsert(f, "local", "歌曲X", "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	callTool(t, r, "add_songs_to_playlist", map[string]any{"playlist_id": pid, "song_ids": []any{s.Song.ID}})

	isError, sc, text := callTool(t, r, "save_playback_state", map[string]any{
		"identity_id": id,
		"playlist_id": pid,
		"song_id":     s.Song.ID,
		"position":    42,
		"mode":        "random",
	})
	if isError {
		t.Fatalf("save_playback_state 失败: %s", text)
	}
	if sc["position"] != float64(42) {
		t.Errorf("position 应为 42: got %v", sc["position"])
	}
	if sc["mode"] != "random" {
		t.Errorf("mode 应为 random: got %v", sc["mode"])
	}

	// 负位置 → 错误
	isError, _, _ = callTool(t, r, "save_playback_state", map[string]any{"identity_id": id, "position": -1})
	if !isError {
		t.Error("负位置应返回 isError")
	}
	// 非法模式 → 错误
	isError, _, _ = callTool(t, r, "save_playback_state", map[string]any{"identity_id": id, "mode": "wave"})
	if !isError {
		t.Error("非法模式应返回 isError")
	}
}

func TestMCP_GetPlaylistProgress_Default(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "进度身份")
	pid := createPlaylistViaTool(t, r, id, "进度歌单")
	isError, sc, text := callTool(t, r, "get_playlist_progress", map[string]any{"playlist_id": pid})
	if isError {
		t.Fatalf("get_playlist_progress 失败: %s", text)
	}
	if sc["playlist_id"] != pid {
		t.Errorf("playlist_id 错误: got %v", sc["playlist_id"])
	}
	if sc["position"] != float64(0) {
		t.Errorf("默认 position 应为 0: got %v", sc["position"])
	}
}

// --- 存储与目录 ---------------------------------------------------------

func TestMCP_ListStorageSources(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, sc, text := callTool(t, r, "list_storage_sources", map[string]any{})
	if isError {
		t.Fatalf("list_storage_sources 失败: %s", text)
	}
	items, _ := sc["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("非懒猫部署应返回 1 个存储源: got %v", items)
	}
	first, _ := items[0].(map[string]any)
	if first["id"] != "root" {
		t.Errorf("id 应为 root: got %v", first["id"])
	}
}

func TestMCP_ListDirectory(t *testing.T) {
	_, _, r := setupMCP(t)
	tmp := t.TempDir()
	filepath.Join(tmp, "a.mp3")
	os.WriteFile(filepath.Join(tmp, "a.mp3"), []byte("audio"), 0644)

	isError, sc, text := callTool(t, r, "list_directory", map[string]any{"path": tmp})
	if isError {
		t.Fatalf("list_directory 失败: %s", text)
	}
	if sc["path"] != tmp {
		t.Errorf("path 错误: got %v want %v", sc["path"], tmp)
	}
	items, _ := sc["items"].([]any)
	if len(items) != 1 {
		t.Errorf("items 长度应为 1: got %v", items)
	}
}

func TestMCP_ListDirectory_NotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, _ := callTool(t, r, "list_directory", map[string]any{"path": "/nonexistent/definitely/not/here"})
	if !isError {
		t.Error("不存在的路径应返回 isError")
	}
}

// --- 扫描任务 -----------------------------------------------------------

func TestMCP_CreateAndPollScanJob(t *testing.T) {
	_, _, r := setupMCP(t)
	deps := devDeps(t)
	id := createIdentityViaTool(t, r, "扫描身份")
	pid := createPlaylistViaTool(t, r, id, "扫描歌单")

	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "x.mp3"), []byte("audio"), 0644)

	isError, sc, text := callTool(t, r, "create_scan_job", map[string]any{"paths": []any{tmp}, "playlist_id": pid})
	if isError {
		t.Fatalf("create_scan_job 失败: %s", text)
	}
	jobID, _ := sc["id"].(string)
	if jobID == "" {
		t.Fatalf("create_scan_job 返回空 ID: %v", sc)
	}

	// 轮询直到 done
	deadline := time.Now().Add(10 * time.Second)
	for {
		isError, sc, _ := callTool(t, r, "get_scan_job", map[string]any{"job_id": jobID})
		if isError {
			t.Fatalf("get_scan_job 失败")
		}
		status, _ := sc["status"].(string)
		if status == "done" || status == "error" {
			if status == "error" {
				t.Fatalf("扫描失败: %v", sc["message"])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("扫描超时")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 确认歌曲入库
	songID, err := deps.Songs.GetByPath(filepath.Join(tmp, "x.mp3"))
	if err != nil {
		t.Fatalf("查询歌曲失败: %v", err)
	}
	if songID == nil {
		t.Fatal("扫描后歌曲未入库")
	}
}

func TestMCP_CreateScanJob_EmptyPaths(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "空路径身份")
	pid := createPlaylistViaTool(t, r, id, "空路径歌单")
	isError, _, _ := callTool(t, r, "create_scan_job", map[string]any{"paths": []any{}, "playlist_id": pid})
	if !isError {
		t.Error("paths 为空应返回 isError")
	}
}

func TestMCP_CreateScanJob_PlaylistNotFound(t *testing.T) {
	_, _, r := setupMCP(t)
	isError, _, _ := callTool(t, r, "create_scan_job", map[string]any{"paths": []any{"/tmp"}, "playlist_id": "nope"})
	if !isError {
		t.Error("歌单不存在应返回 isError")
	}
}

func TestMCP_ListScanJobs(t *testing.T) {
	_, _, r := setupMCP(t)
	id := createIdentityViaTool(t, r, "列表身份")
	pid := createPlaylistViaTool(t, r, id, "列表歌单")
	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "x.mp3"), []byte("a"), 0644)
	callTool(t, r, "create_scan_job", map[string]any{"paths": []any{tmp}, "playlist_id": pid})

	isError, sc, text := callTool(t, r, "list_scan_jobs", map[string]any{})
	if isError {
		t.Fatalf("list_scan_jobs 失败: %s", text)
	}
	items, _ := sc["items"].([]any)
	if len(items) < 1 {
		t.Errorf("list_scan_jobs 应返回 >=1 个任务: got %v", items)
	}
	if total, _ := sc["total"].(float64); total < 1 {
		t.Errorf("total 应>=1: got %v", sc["total"])
	}
}

// --- 辅助 ---------------------------------------------------------------
