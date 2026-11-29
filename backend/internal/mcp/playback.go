package mcp

import (
	"context"
	"errors"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/model"
)

type getPlaybackStateInput struct {
	IdentityID string `json:"identity_id" jsonschema:"身份 ID"`
}

type getPlaylistProgressInput struct {
	PlaylistID string `json:"playlist_id" jsonschema:"歌单 ID"`
}

type savePlaybackStateInput struct {
	IdentityID string  `json:"identity_id" jsonschema:"身份 ID（必填）"`
	PlaylistID *string `json:"playlist_id,omitempty" jsonschema:"当前播放歌单 ID"`
	SongID     *string `json:"song_id,omitempty" jsonschema:"当前播放歌曲 ID"`
	Position   *int    `json:"position,omitempty" jsonschema:"播放位置（秒，必须为 0 或更大）"`
	Mode       *string `json:"mode,omitempty" jsonschema:"播放模式：order / random / single-loop"`
}

// validPlaybackModes 合法的播放模式（与 REST savePlaybackRequest 一致）
var validPlaybackModes = map[string]bool{
	"order":       true,
	"random":      true,
	"single-loop": true,
}

func registerPlaybackTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "get_playback_state", "查询某个身份的当前播放状态（歌单/歌曲/进度/模式）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getPlaybackStateInput) (*mcpsdk.CallToolResult, model.PlaybackState, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, model.PlaybackState{}, errLog("查询身份失败", err, "identity_id", in.IdentityID)
			}
			if identity == nil {
				return nil, model.PlaybackState{}, errors.New("身份不存在")
			}
			state, err := deps.Playback.GetByIdentity(in.IdentityID)
			if err != nil {
				return nil, model.PlaybackState{}, errLog("查询播放状态失败", err, "identity_id", in.IdentityID)
			}
			if state == nil {
				return nil, model.PlaybackState{
					IdentityID: in.IdentityID,
					Position:   0,
					Mode:       "order",
				}, nil
			}
			return nil, *state, nil
		})

	addTool(s, "get_playlist_progress", "查询某个歌单的播放记忆点（最后播放的歌曲、进度与播放模式）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getPlaylistProgressInput) (*mcpsdk.CallToolResult, model.PlaylistState, error) {
			deps := c.deps()
			playlist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, model.PlaylistState{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if playlist == nil {
				return nil, model.PlaylistState{}, errors.New("歌单不存在")
			}
			state, err := deps.Playback.GetPlaylistState(in.PlaylistID)
			if err != nil {
				return nil, model.PlaylistState{}, errLog("查询歌单记忆点失败", err, "playlist_id", in.PlaylistID)
			}
			if state == nil {
				return nil, model.PlaylistState{
					PlaylistID: in.PlaylistID,
					Position:   0,
				}, nil
			}
			return nil, *state, nil
		})

	addTool(s, "save_playback_state", "保存某个身份的播放状态（可省略字段，不传即保留现值）",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in savePlaybackStateInput) (*mcpsdk.CallToolResult, model.PlaybackState, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, model.PlaybackState{}, errLog("查询身份失败", err, "identity_id", in.IdentityID)
			}
			if identity == nil {
				return nil, model.PlaybackState{}, errors.New("身份不存在")
			}
			if in.Position != nil && *in.Position < 0 {
				return nil, model.PlaybackState{}, errors.New("播放位置不能为负数")
			}
			if in.Mode != nil && !validPlaybackModes[*in.Mode] {
				return nil, model.PlaybackState{}, errors.New("播放模式不合法")
			}
			if in.PlaylistID != nil && *in.PlaylistID != "" {
				playlist, err := deps.Playlists.GetByID(*in.PlaylistID)
				if err != nil {
					return nil, model.PlaybackState{}, errLog("校验歌单失败", err, "playlist_id", *in.PlaylistID)
				}
				if playlist == nil {
					return nil, model.PlaybackState{}, errors.New("歌单不存在")
				}
			}
			if in.SongID != nil && *in.SongID != "" {
				song, err := deps.Songs.GetByID(*in.SongID)
				if err != nil {
					return nil, model.PlaybackState{}, errLog("校验歌曲失败", err, "song_id", *in.SongID)
				}
				if song == nil {
					return nil, model.PlaybackState{}, errors.New("歌曲不存在")
				}
			}
			// 联合校验：合并后的 playlist_id/song_id 须成对存在
			// （仅用于校验；写入本身由 repo 层原子 upsert 完成，不依赖这里读到的值）
			effPlaylistID, effSongID := "", ""
			if in.PlaylistID == nil || in.SongID == nil {
				current, err := deps.Playback.GetByIdentity(in.IdentityID)
				if err != nil {
					return nil, model.PlaybackState{}, errLog("查询当前播放状态失败", err, "identity_id", in.IdentityID)
				}
				if current != nil {
					effPlaylistID = current.PlaylistID
					effSongID = current.SongID
				}
			}
			if in.PlaylistID != nil {
				effPlaylistID = *in.PlaylistID
			}
			if in.SongID != nil {
				effSongID = *in.SongID
			}
			if effPlaylistID != "" && effSongID != "" {
				inPlaylist, err := deps.Playlists.ContainsSong(effPlaylistID, effSongID)
				if err != nil {
					return nil, model.PlaybackState{}, errLog("校验歌曲与歌单关系失败", err, "playlist_id", effPlaylistID, "song_id", effSongID)
				}
				if !inPlaylist {
					return nil, model.PlaybackState{}, errors.New("歌曲不在歌单中")
				}
			}
			state, err := deps.Playback.SaveWithProgress(
				in.IdentityID,
				in.PlaylistID,
				in.SongID,
				in.Position,
				in.Mode,
			)
			if err != nil {
				return nil, model.PlaybackState{}, errLog("保存播放状态失败", err, "identity_id", in.IdentityID)
			}
			return nil, *state, nil
		})
}
