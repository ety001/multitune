package mcp

import (
	"context"
	"errors"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/model"
)

type listIdentitiesInput struct{}

type listIdentitiesOutput struct {
	Items []model.Identity `json:"items"`
	Total int              `json:"total"`
}

type getIdentityInput struct {
	IdentityID string `json:"identity_id" jsonschema:"身份 ID"`
}

type identityPlaylist struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SongCount int    `json:"song_count"`
}

type getIdentityOutput struct {
	model.Identity
	Playlists []identityPlaylist `json:"playlists"`
}

type createIdentityInput struct {
	Name        string  `json:"name" jsonschema:"身份名称（必填）"`
	AvatarColor *string `json:"avatar_color,omitempty" jsonschema:"身份卡片颜色（HEX，默认 #6366f1）"`
	SortOrder   *int    `json:"sort_order,omitempty" jsonschema:"排序权重（默认 0）"`
}

type updateIdentityInput struct {
	IdentityID  string  `json:"identity_id" jsonschema:"身份 ID"`
	Name        *string `json:"name,omitempty" jsonschema:"新身份名称"`
	AvatarColor *string `json:"avatar_color,omitempty" jsonschema:"新身份卡片颜色（HEX）"`
	SortOrder   *int    `json:"sort_order,omitempty" jsonschema:"新排序权重"`
}

type deleteIdentityInput struct {
	IdentityID string `json:"identity_id" jsonschema:"身份 ID"`
}

type setDefaultInput struct {
	IdentityID string `json:"identity_id" jsonschema:"身份 ID"`
}

type setDefaultOutput struct {
	ID        string `json:"id"`
	IsDefault bool   `json:"is_default"`
}

func registerIdentityTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "list_identities", "列出全部身份（名称、颜色、默认标记、排序）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in listIdentitiesInput) (*mcpsdk.CallToolResult, listIdentitiesOutput, error) {
			deps := c.deps()
			identities, err := deps.Identities.List()
			if err != nil {
				return nil, listIdentitiesOutput{}, errLog("查询身份列表失败", err)
			}
			return nil, listIdentitiesOutput{Items: identities, Total: len(identities)}, nil
		})

	addTool(s, "get_identity", "查询单个身份详情，附该身份的歌单摘要",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getIdentityInput) (*mcpsdk.CallToolResult, getIdentityOutput, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, getIdentityOutput{}, errLog("查询身份失败", err, "id", in.IdentityID)
			}
			if identity == nil {
				return nil, getIdentityOutput{}, errors.New("身份不存在")
			}
			playlists, err := deps.Playlists.ListByIdentity(in.IdentityID)
			if err != nil {
				return nil, getIdentityOutput{}, errLog("查询身份歌单列表失败", err, "identity_id", in.IdentityID)
			}
			items := make([]identityPlaylist, 0, len(playlists))
			for _, p := range playlists {
				items = append(items, identityPlaylist{ID: p.ID, Name: p.Name, SongCount: p.SongCount})
			}
			return nil, getIdentityOutput{Identity: *identity, Playlists: items}, nil
		})

	addTool(s, "create_identity", "新建身份",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in createIdentityInput) (*mcpsdk.CallToolResult, model.Identity, error) {
			deps := c.deps()
			name := in.Name
			if name == "" {
				return nil, model.Identity{}, errors.New("身份名称不能为空")
			}
			color := "#6366f1"
			if in.AvatarColor != nil && *in.AvatarColor != "" {
				color = *in.AvatarColor
			}
			sortOrder := 0
			if in.SortOrder != nil {
				sortOrder = *in.SortOrder
			}
			count, err := deps.Identities.Count()
			if err != nil {
				return nil, model.Identity{}, errLog("统计身份数量失败", err)
			}
			if count >= deps.Config.MaxIdentities {
				return nil, model.Identity{}, errors.New("身份数量超过上限")
			}
			identity, err := deps.Identities.Create(name, color, sortOrder)
			if err != nil {
				return nil, model.Identity{}, errLog("创建身份失败", err, "name", name)
			}
			return nil, *identity, nil
		})

	addTool(s, "update_identity", "更新身份（仅修改传入的字段）",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in updateIdentityInput) (*mcpsdk.CallToolResult, model.Identity, error) {
			deps := c.deps()
			if in.Name != nil && *in.Name == "" {
				return nil, model.Identity{}, errors.New("身份名称不能为空")
			}
			identity, err := deps.Identities.Update(in.IdentityID, in.Name, in.AvatarColor, in.SortOrder)
			if err != nil {
				return nil, model.Identity{}, errLog("更新身份失败", err, "id", in.IdentityID)
			}
			if identity == nil {
				return nil, model.Identity{}, errors.New("身份不存在")
			}
			return nil, *identity, nil
		})

	addTool(s, "delete_identity", "会删除身份及其全部歌单与播放状态（不能恢复）。仅删除该身份，不删除其它身份",
		&mcpsdk.ToolAnnotations{DestructiveHint: boolp(true)},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in deleteIdentityInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
			deps := c.deps()
			identity, err := deps.Identities.GetByID(in.IdentityID)
			if err != nil {
				return nil, deleteOutput{}, errLog("查询身份失败", err, "id", in.IdentityID)
			}
			if identity == nil {
				return nil, deleteOutput{}, errors.New("身份不存在")
			}
			if err := deps.Identities.Delete(in.IdentityID); err != nil {
				return nil, deleteOutput{}, errLog("删除身份失败", err, "id", in.IdentityID)
			}
			return nil, deleteOutput{ID: in.IdentityID, Deleted: true}, nil
		})

	addTool(s, "set_default_identity", "将某身份设为默认身份（其它身份的默认标记自动取消）",
		&mcpsdk.ToolAnnotations{IdempotentHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in setDefaultInput) (*mcpsdk.CallToolResult, setDefaultOutput, error) {
			deps := c.deps()
			identity, err := deps.Identities.SetDefault(in.IdentityID)
			if err != nil {
				return nil, setDefaultOutput{}, errLog("设置默认身份失败", err, "id", in.IdentityID)
			}
			if identity == nil {
				return nil, setDefaultOutput{}, errors.New("身份不存在")
			}
			return nil, setDefaultOutput{ID: identity.ID, IsDefault: identity.IsDefault}, nil
		})
}
