package mcp

import (
	"context"
	"errors"
	"strings"

	"github.com/ety001/multitune/internal/config"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/model"
	"github.com/ety001/multitune/internal/repository"
)

type listPlaylistsInput struct {
	IdentityID string  `json:"identity_id" jsonschema:"身份 ID"`
	Q          *string `json:"q,omitempty" jsonschema:"搜索关键词（匹配歌单名称，可选）"`
}

type listPlaylistsOutput struct {
	Items           []model.Playlist `json:"items"`
	Total           int              `json:"total"`
	WindowThreshold int              `json:"window_threshold"`
}

type getPlaylistInput struct {
	PlaylistID string `json:"playlist_id" jsonschema:"歌单 ID"`
	Limit      *int   `json:"limit,omitempty" jsonschema:"每页歌曲数（默认 50，最大 200）"`
	Offset     *int   `json:"offset,omitempty" jsonschema:"偏移量（默认 0）"`
}

type getPlaylistOutput struct {
	model.Playlist
	Songs []model.Song `json:"songs"`
}

type createPlaylistInput struct {
	IdentityID string `json:"identity_id" jsonschema:"身份 ID"`
	Name       string `json:"name" jsonschema:"歌单名称（必填）"`
	SortOrder  *int   `json:"sort_order,omitempty" jsonschema:"排序权重（默认 0）"`
}

type updatePlaylistInput struct {
	PlaylistID string  `json:"playlist_id" jsonschema:"歌单 ID"`
	Name       *string `json:"name,omitempty" jsonschema:"新歌单名称"`
	CoverURL   *string `json:"cover_url,omitempty" jsonschema:"封面图 URL"`
	SortOrder  *int    `json:"sort_order,omitempty" jsonschema:"新排序权重"`
}

type deletePlaylistInput struct {
	PlaylistID string `json:"playlist_id" jsonschema:"歌单 ID"`
}

type addSongsInput struct {
	PlaylistID string   `json:"playlist_id" jsonschema:"歌单 ID"`
	SongIDs    []string `json:"song_ids" jsonschema:"歌曲 ID 列表（必填，至少 1 个）"`
}

type addSongsOutput struct {
	Added int `json:"added"`
}

type removeSongInput struct {
	PlaylistID string `json:"playlist_id" jsonschema:"歌单 ID"`
	SongID     string `json:"song_id" jsonschema:"歌曲 ID"`
}

type updateOrderInput struct {
	PlaylistID string   `json:"playlist_id" jsonschema:"歌单 ID"`
	SongIDs    []string `json:"song_ids" jsonschema:"全量歌曲 ID 列表（按新顺序排列，必须覆盖歌单内全部歌曲）"`
}

func registerPlaylistTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "list_playlists", "列出某个身份下的歌单，可按名称搜索",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in listPlaylistsInput) (*mcpsdk.CallToolResult, listPlaylistsOutput, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, listPlaylistsOutput{}, errLog("查询身份失败", err, "identity_id", in.IdentityID)
			}
			if identity == nil {
				return nil, listPlaylistsOutput{}, errors.New("身份不存在")
			}
			var playlists []model.Playlist
			keyword := ""
			if in.Q != nil {
				keyword = strings.TrimSpace(*in.Q)
			}
			if keyword != "" {
				playlists, err = deps.Playlists.SearchByIdentity(in.IdentityID, keyword)
			} else {
				playlists, err = deps.Playlists.ListByIdentity(in.IdentityID)
			}
			if err != nil {
				return nil, listPlaylistsOutput{}, errLog("查询歌单列表失败", err, "identity_id", in.IdentityID)
			}
			threshold := deps.Config.PlaylistWindowThreshold
			if threshold <= 0 {
				threshold = config.DefaultPlaylistWindowThreshold
			}
			return nil, listPlaylistsOutput{
				Items:           playlists,
				Total:           len(playlists),
				WindowThreshold: threshold,
			}, nil
		})

	addTool(s, "get_playlist", "查询单个歌单详情，附歌曲列表与总数（分页）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getPlaylistInput) (*mcpsdk.CallToolResult, getPlaylistOutput, error) {
			deps := c.deps()
			playlist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, getPlaylistOutput{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if playlist == nil {
				return nil, getPlaylistOutput{}, errors.New("歌单不存在")
			}
			limit, offset := 50, 0
			if in.Limit != nil {
				limit = *in.Limit
			}
			if limit > 200 {
				limit = 200
			}
			if limit <= 0 {
				limit = 50
			}
			if in.Offset != nil {
				offset = *in.Offset
			}
			if offset < 0 {
				offset = 0
			}
			songs, total, err := deps.Playlists.ListSongs(in.PlaylistID, limit, offset)
			if err != nil {
				return nil, getPlaylistOutput{}, errLog("查询歌单歌曲失败", err, "playlist_id", in.PlaylistID)
			}
			songIDs, err := deps.Playlists.ListSongIDs(in.PlaylistID)
			if err != nil {
				return nil, getPlaylistOutput{}, errLog("查询歌单歌曲 ID 失败", err, "playlist_id", in.PlaylistID)
			}
			playlist.SongIDs = songIDs
			playlist.SongCount = total
			return nil, getPlaylistOutput{Playlist: *playlist, Songs: songs}, nil
		})

	addTool(s, "create_playlist", "新建歌单",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in createPlaylistInput) (*mcpsdk.CallToolResult, model.Playlist, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, model.Playlist{}, errLog("查询身份失败", err, "identity_id", in.IdentityID)
			}
			if identity == nil {
				return nil, model.Playlist{}, errors.New("身份不存在")
			}
			name := in.Name
			if name == "" {
				return nil, model.Playlist{}, errors.New("歌单名称不能为空")
			}
			sortOrder := 0
			if in.SortOrder != nil {
				sortOrder = *in.SortOrder
			}
			count, err := deps.Playlists.CountByIdentity(in.IdentityID)
			if err != nil {
				return nil, model.Playlist{}, errLog("统计歌单数量失败", err, "identity_id", in.IdentityID)
			}
			if count >= deps.Config.MaxPlaylistsPerIdentity {
				return nil, model.Playlist{}, errors.New("歌单数量超过上限")
			}
			playlist, err := deps.Playlists.Create(in.IdentityID, name, sortOrder)
			if err != nil {
				return nil, model.Playlist{}, errLog("创建歌单失败", err, "identity_id", in.IdentityID, "name", name)
			}
			return nil, *playlist, nil
		})

	addTool(s, "update_playlist", "更新歌单（仅修改传入的字段）",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in updatePlaylistInput) (*mcpsdk.CallToolResult, model.Playlist, error) {
			deps := c.deps()
			if in.Name != nil && *in.Name == "" {
				return nil, model.Playlist{}, errors.New("歌单名称不能为空")
			}
			playlist, err := deps.Playlists.Update(in.PlaylistID, in.Name, in.CoverURL, in.SortOrder)
			if err != nil {
				return nil, model.Playlist{}, errLog("更新歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if playlist == nil {
				return nil, model.Playlist{}, errors.New("歌单不存在")
			}
			return nil, *playlist, nil
		})

	addTool(s, "delete_playlist", "删除歌单（其内歌曲不受影响）",
		&mcpsdk.ToolAnnotations{DestructiveHint: boolp(true)},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in deletePlaylistInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
			deps := c.deps()
			deleted, err := deps.Playlists.Delete(in.PlaylistID)
			if err != nil {
				return nil, deleteOutput{}, errLog("删除歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if !deleted {
				return nil, deleteOutput{}, errors.New("歌单不存在")
			}
			return nil, deleteOutput{ID: in.PlaylistID, Deleted: true}, nil
		})

	addTool(s, "add_songs_to_playlist", "将歌曲添加到歌单（已在歌单中则跳过）",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in addSongsInput) (*mcpsdk.CallToolResult, addSongsOutput, error) {
			deps := c.deps()
			polist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, addSongsOutput{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if polist == nil {
				return nil, addSongsOutput{}, errors.New("歌单不存在")
			}
			if len(in.SongIDs) == 0 {
				return nil, addSongsOutput{}, errors.New("song_ids 不能为空")
			}
			count, err := deps.Songs.CountByIDs(in.SongIDs)
			if err != nil {
				return nil, addSongsOutput{}, errLog("统计歌曲数量失败", err)
			}
			if count != len(in.SongIDs) {
				return nil, addSongsOutput{}, errors.New("部分歌曲不存在")
			}
			existing, err := deps.Playlists.CountSongs(in.PlaylistID)
			if err != nil {
				return nil, addSongsOutput{}, errLog("统计歌单歌曲失败", err, "playlist_id", in.PlaylistID)
			}
			if existing+len(in.SongIDs) > deps.Config.MaxSongsPerPlaylist {
				return nil, addSongsOutput{}, errors.New("歌单歌曲数量超过上限")
			}
			added, err := deps.Playlists.AddSongs(in.PlaylistID, in.SongIDs)
			if err != nil {
				return nil, addSongsOutput{}, errLog("添加歌曲失败", err, "playlist_id", in.PlaylistID)
			}
			return nil, addSongsOutput{Added: added}, nil
		})

	addTool(s, "remove_song_from_playlist", "将歌曲从歌单移除",
		&mcpsdk.ToolAnnotations{DestructiveHint: boolp(true)},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in removeSongInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
			deps := c.deps()
			polist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, deleteOutput{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if polist == nil {
				return nil, deleteOutput{}, errors.New("歌单不存在")
			}
			if err := deps.Playlists.RemoveSong(in.PlaylistID, in.SongID); err != nil {
				return nil, deleteOutput{}, errLog("移除歌曲失败", err, "playlist_id", in.PlaylistID, "song_id", in.SongID)
			}
			return nil, deleteOutput{ID: in.SongID, Deleted: true}, nil
		})

	addTool(s, "update_playlist_song_order", "调整歌单内歌曲顺序（传入全量 song_ids 列表，按新顺序排列；歌单内存在但未传入的歌曲会被忽略——请传入全量）",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in updateOrderInput) (*mcpsdk.CallToolResult, orderOutput, error) {
			deps := c.deps()
			polist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, orderOutput{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if polist == nil {
				return nil, orderOutput{}, errors.New("歌单不存在")
			}
			if len(in.SongIDs) == 0 {
				return nil, orderOutput{}, errors.New("song_ids 不能为空")
			}
			if err := deps.Playlists.UpdateSongOrder(in.PlaylistID, in.SongIDs); err != nil {
				if errors.Is(err, repository.ErrSongNotInPlaylist) {
					return nil, orderOutput{}, err
				}
				return nil, orderOutput{}, errLog("更新歌曲顺序失败", err, "playlist_id", in.PlaylistID)
			}
			return nil, orderOutput{PlaylistID: in.PlaylistID, SongIDs: in.SongIDs}, nil
		})
}

type orderOutput struct {
	PlaylistID string   `json:"playlist_id"`
	SongIDs    []string `json:"song_ids"`
}
