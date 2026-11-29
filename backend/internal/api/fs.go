package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/ety001/multitune/internal/fsutil"
	"github.com/ety001/multitune/internal/model"
	"github.com/gin-gonic/gin"
)

// error codes for fs API
const (
	ErrCodeStorageSourceNotFound = 4001
	ErrCodePathNotAccessible     = 4002
	ErrCodeUserNotIdentified     = 4005
)

// ListStorageSources GET /api/fs/sources
// 懒猫部署时按当前登录用户返回可用存储源：远程挂载（仅自己的目录）、
// USB 挂载（共享）与该用户自己的文档目录（/lzcapp/document/<username>）。
func (h *Handler) ListStorageSources(c *gin.Context) {
	sources, err := h.FSStorageSources(h.lazycatUsername(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, model.APIResponse{
			Code:    ErrCodeUserNotIdentified,
			Message: "无法识别当前用户，拒绝访问文件系统",
		})
		return
	}

	c.JSON(http.StatusOK, model.APIResponse{
		Code:    0,
		Message: "ok",
		Data: model.ListResponse{
			Items: sources,
			Total: len(sources),
		},
	})
}

// ListDirectory GET /api/fs/list
// path 为空时默认列出根目录。懒猫部署时仅允许访问当前用户的文档目录与媒体目录。
func (h *Handler) ListDirectory(c *gin.Context) {
	path := c.Query("path")
	if path == "" {
		path = "/"
	}

	result, err := h.FSListDirectory(path, h.lazycatUsername(c))
	if err != nil {
		if errors.Is(err, fsutil.ErrInvalidUsername) {
			c.JSON(http.StatusUnauthorized, model.APIResponse{
				Code:    ErrCodeUserNotIdentified,
				Message: "无法识别当前用户，拒绝访问文件系统",
			})
			return
		}
		if errors.Is(err, fsutil.ErrPathNotFound) || errors.Is(err, fsutil.ErrNotADirectory) || errors.Is(err, ErrPathNotAccessible) {
			c.JSON(http.StatusBadRequest, model.APIResponse{
				Code:    ErrCodePathNotAccessible,
				Message: err.Error(),
			})
			return
		}
		slog.Error("列出目录失败", "error", err, "path", path)
		c.JSON(http.StatusInternalServerError, model.APIResponse{
			Code:    9001,
			Message: "内部错误",
		})
		return
	}

	c.JSON(http.StatusOK, model.APIResponse{
		Code:    0,
		Message: "ok",
		Data:    result,
	})
}

// SearchSongs GET /api/fs/search
func (h *Handler) SearchSongs(c *gin.Context) {
	// 复用 /api/songs 的搜索能力
	h.ListSongs(c)
}

// lazycatUsername 取当前懒猫登录用户名。
// LAZYCAT_USERNAME 仅用于开发机直连调试时模拟用户；生产流量经 lzc-ingress，
// 其注入的 X-HC-User-ID 可信（ingress 会先清空客户端伪造的 X-HC-* 再注入）。
func (h *Handler) lazycatUsername(c *gin.Context) string {
	if h.cfg.LazyCatUsername != "" {
		return h.cfg.LazyCatUsername
	}
	return c.GetHeader("X-HC-User-ID")
}

// lazycatRemoteFSUserRoot 懒猫 enable_media_access 把远程文件系统挂载到
// <媒体根>/RemoteFS，其下按用户名一目录一用户；返回当前用户的目录。
func (h *Handler) lazycatRemoteFSUserRoot(username string) string {
	return filepath.Join(h.cfg.LazyCatMediaRoot, "RemoteFS", username)
}

// lazycatUSBRoot USB 直连存储挂载在 <媒体根>/media，全体用户共享
func (h *Handler) lazycatUSBRoot() string {
	return filepath.Join(h.cfg.LazyCatMediaRoot, "media")
}

// lazycatAllowedRoots 返回当前用户允许访问的根目录集合：
// 远程挂载（仅自己目录）+ USB 挂载（共享）+ 自己的文档目录。
// 用户名缺失或含路径成分时拒绝。
func (h *Handler) lazycatAllowedRoots(c *gin.Context) ([]string, error) {
	username := h.lazycatUsername(c)
	if !fsutil.ValidateUsername(username) {
		slog.Warn("拒绝无法识别的懒猫用户", "username", username)
		return nil, fsutil.ErrInvalidUsername
	}
	docRoot := filepath.Join(h.cfg.LazyCatDocumentRoot, username)
	return []string{h.lazycatRemoteFSUserRoot(username), h.lazycatUSBRoot(), docRoot}, nil
}

// ErrPathNotAccessible 路径越出当前用户允许范围
var ErrPathNotAccessible = errors.New("无权限访问该路径")

// FSContext 目录与任务工具的请求级上下文
type FSContext struct {
	LazyCat  bool
	Username string
	Roots    []string
}

// MCPFSContext 按 username 构建目录与任务所需的懒猫上下文（不依赖 gin.Context）。
// 非懒猫部署直接返回非懒猫上下文（Roots 为 nil，表示不做路径限制）。
func (h *Handler) MCPFSContext(username string) (*FSContext, error) {
	if !h.cfg.LazyCatDeploy {
		return &FSContext{LazyCat: false}, nil
	}
	if !fsutil.ValidateUsername(username) {
		slog.Warn("拒绝无法识别的懒猫用户", "username", username)
		return nil, fsutil.ErrInvalidUsername
	}
	docRoot := filepath.Join(h.cfg.LazyCatDocumentRoot, username)
	roots := []string{h.lazycatRemoteFSUserRoot(username), h.lazycatUSBRoot(), docRoot}
	return &FSContext{LazyCat: true, Username: username, Roots: roots}, nil
}

// FSStorageSources 按 username 返回当前用户可见的存储源列表（懒猫部署按用户隔离）
func (h *Handler) FSStorageSources(username string) ([]map[string]interface{}, error) {
	ctx, err := h.MCPFSContext(username)
	if err != nil {
		return nil, err
	}
	if !ctx.LazyCat {
		return []map[string]interface{}{
			{
				"id":        "root",
				"name":      "根目录",
				"path":      "/",
				"available": true,
			},
		}, nil
	}
	remote := h.lazycatRemoteFSUserRoot(ctx.Username)
	usb := h.lazycatUSBRoot()
	doc := filepath.Join(h.cfg.LazyCatDocumentRoot, ctx.Username)
	return []map[string]interface{}{
		{
			"id":        "remotefs",
			"name":      "远程挂载",
			"path":      remote,
			"available": fsutil.IsDirReadable(remote),
		},
		{
			"id":        "usb",
			"name":      "USB 挂载",
			"path":      usb,
			"available": fsutil.IsDirReadable(usb),
		},
		{
			"id":        "document",
			"name":      "我的文档",
			"path":      doc,
			"available": fsutil.IsDirReadable(doc),
		},
	}, nil
}

// FSListDirectory 按 username 列出目录内容，返回 {path, parent, items}。
// 懒猫部署下 path 为空时默认列出第一个允许根（远程挂载的用户目录），
// path 越出允许范围返回 ErrPathNotAccessible。
func (h *Handler) FSListDirectory(path, username string) (map[string]interface{}, error) {
	ctx, err := h.MCPFSContext(username)
	if err != nil {
		return nil, err
	}
	if path == "" {
		path = "/"
	}
	if ctx.LazyCat {
		if path == "/" {
			path = ctx.Roots[0]
		}
		if !fsutil.IsPathAllowed(path, ctx.Roots) {
			return nil, ErrPathNotAccessible
		}
	}

	items, err := fsutil.ListDirectory(path)
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(path)
	if parent == path || parent == "" {
		parent = path
	}
	// 懒猫部署下上级目录若越出允许范围，则停在当前目录（前端据此禁用"上级"按钮）
	if ctx.LazyCat && !fsutil.IsPathAllowed(parent, ctx.Roots) {
		parent = path
	}
	return map[string]interface{}{
		"path":   path,
		"parent": parent,
		"items":  items,
	}, nil
}

// FSAuthorizePaths 校验路径是否在当前用户允许范围内（懒猫部署下）
func (h *Handler) FSAuthorizePaths(paths []string, username string) error {
	ctx, err := h.MCPFSContext(username)
	if err != nil {
		return err
	}
	if !ctx.LazyCat {
		return nil
	}
	for _, p := range paths {
		if !fsutil.IsPathAllowed(p, ctx.Roots) {
			return fmt.Errorf("无权限访问该路径: %s: %w", p, ErrPathNotAccessible)
		}
	}
	return nil
}
