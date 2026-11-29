package mcp

import (
	"context"
	"errors"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/api"
	"github.com/ety001/multitune/internal/fsutil"
)

type listStorageSourcesInput struct{}

type listStorageSourcesOutput struct {
	Items []map[string]interface{} `json:"items"`
	Total int                      `json:"total"`
}

type listDirectoryInput struct {
	Path string `json:"path,omitempty" jsonschema:"目录路径（懒猫部署下默认列出远程挂载的用户目录）"`
}

func registerFSTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "list_storage_sources", "列出当前可用的存储源（懒猫部署下按用户隔离）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in listStorageSourcesInput) (*mcpsdk.CallToolResult, listStorageSourcesOutput, error) {
			sources, err := c.h.FSStorageSources(c.username)
			if err != nil {
				if errors.Is(err, fsutil.ErrInvalidUsername) {
					return nil, listStorageSourcesOutput{}, errors.New("无法识别当前用户，拒绝访问文件系统")
				}
				return nil, listStorageSourcesOutput{}, errLog("列出存储源失败", err)
			}
			return nil, listStorageSourcesOutput{Items: sources, Total: len(sources)}, nil
		})

	addTool(s, "list_directory", "列出目录内容（懒猫部署下仅允许访问当前用户允许范围内的路径）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in listDirectoryInput) (*mcpsdk.CallToolResult, map[string]interface{}, error) {
			result, err := c.h.FSListDirectory(in.Path, c.username)
			if err != nil {
				if errors.Is(err, fsutil.ErrPathNotFound) || errors.Is(err, fsutil.ErrNotADirectory) {
					return nil, nil, err
				}
				if errors.Is(err, fsutil.ErrInvalidUsername) {
					return nil, nil, errors.New("无法识别当前用户，拒绝访问文件系统")
				}
				if errors.Is(err, api.ErrPathNotAccessible) {
					return nil, nil, errors.New("无权限访问该路径")
				}
				return nil, nil, errLog("列出目录失败", err, "path", in.Path)
			}
			return nil, result, nil
		})
}
