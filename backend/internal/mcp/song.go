package mcp

import (
	"context"
	"errors"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/model"
)

type searchSongsInput struct {
	Q      *string `json:"q,omitempty" jsonschema:"搜索关键词（标题/艺术家/专辑，不区分大小写，可选）"`
	Source *string `json:"source,omitempty" jsonschema:"来源过滤（local/remote，可选）"`
	Limit  *int    `json:"limit,omitempty" jsonschema:"每页数量（默认 20，最大 200）"`
	Offset *int    `json:"offset,omitempty" jsonschema:"偏移量（默认 0）"`
}

type searchSongsOutput struct {
	Items []model.Song `json:"items"`
	Total int          `json:"total"`
}

type getSongInput struct {
	SongID string `json:"song_id" jsonschema:"歌曲 ID"`
}

func registerSongTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "search_songs", "搜索歌曲（标题/艺术家/专辑；可按来源过滤）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in searchSongsInput) (*mcpsdk.CallToolResult, searchSongsOutput, error) {
			deps := c.deps()
			limit, offset := 20, 0
			if in.Limit != nil {
				limit = *in.Limit
			}
			if limit <= 0 || limit > 200 {
				limit = 20
			}
			if in.Offset != nil {
				offset = *in.Offset
			}
			if offset < 0 {
				offset = 0
			}
			var query, source string
			if in.Q != nil {
				query = *in.Q
			}
			if in.Source != nil {
				source = *in.Source
			}
			songs, total, err := deps.Songs.List(query, source, limit, offset)
			if err != nil {
				return nil, searchSongsOutput{}, errLog("搜索歌曲失败", err)
			}
			return nil, searchSongsOutput{Items: songs, Total: total}, nil
		})

	addTool(s, "get_song", "查询单曲详情",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getSongInput) (*mcpsdk.CallToolResult, model.Song, error) {
			deps := c.deps()
			song, err := deps.Songs.GetByID(in.SongID)
			if err != nil {
				return nil, model.Song{}, errLog("查询歌曲失败", err, "id", in.SongID)
			}
			if song == nil {
				return nil, model.Song{}, errors.New("歌曲不存在")
			}
			return nil, *song, nil
		})
}
