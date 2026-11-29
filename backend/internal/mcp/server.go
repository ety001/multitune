// Package mcp 为多音盒提供 MCP (Model Context Protocol) 支持。
//
// 设计依据：docs/mcp-design.md
// - 单收 /mcp（Streamable HTTP，stateless + JSONResponse）
// - 工具直接调用 repository/scanner 层，不走 HTTP 回环
// - 懒猫部署下复用路径白名单与 X-HC-User-ID 用户上下文
package mcp

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/api"
	"github.com/ety001/multitune/internal/config"
)

// Version 是 MCP server 报告的版本号，默认为 "dev"。
// 发布构建通过 -ldflags "-X github.com/ety001/multitune/internal/mcp.Version=<tag>"
// 注入（例如 "0.0.10"）；未注入时保持 "dev"。版本号由发布流程决定，不在此臆造。
var Version = "dev"

var sharedSchemaCache = mcpsdk.NewSchemaCache()

// NewHandler 构建 /mcp 端点的 HTTP handler。
// cfg 决定是否启用 Bearer 认证；h 提供 MCP 需要的依赖（复用 HTTP handler 的同源依赖）。
func NewHandler(cfg *config.Config, h *api.Handler) http.Handler {
	base := mcpsdk.NewStreamableHTTPHandler(
		func(r *http.Request) *mcpsdk.Server {
			return buildServer(h, usernameFor(r, cfg))
		},
		&mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	if cfg.MCPAPIKey == "" {
		return base
	}
	return bearerMiddleware(cfg.MCPAPIKey, base)
}

// usernameFor 读取当前请求的懒猫用户：优先 cfg.LazyCatUsername（开发机调试兜底），
// 否则读 ingress 注入的 X-HC-User-ID 头（可信，不可伪造）。
func usernameFor(r *http.Request, cfg *config.Config) string {
	if cfg.LazyCatUsername != "" {
		return cfg.LazyCatUsername
	}
	return r.Header.Get("X-HC-User-ID")
}

// bearerMiddleware 要求请求携带 Authorization: Bearer <MCP_API_KEY>。
func bearerMiddleware(key string, inner http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(auth, "Bearer ")
		if !found || subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintln(w, `{"code":401,"message":"无效的认证凭证"}`)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// buildServer 构建绑定当前请求上下文的 MCP server（Stateless 模式，每请求构建一次）。
func buildServer(h *api.Handler, username string) *mcpsdk.Server {
	s := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "multitune", Version: Version},
		&mcpsdk.ServerOptions{
			SchemaCache:  sharedSchemaCache,
			Instructions: "多音盒 MultiTune：车机多身份音乐播放器。可管理身份、歌单、歌曲与播放状态。",
		},
	)
	c := &toolContext{h: h, username: username}
	registerIdentityTools(s, c)
	registerPlaylistTools(s, c)
	registerSongTools(s, c)
	registerPlaybackTools(s, c)
	registerFSTools(s, c)
	registerScanTools(s, c)
	return s
}

// toolContext 封装单次请求的运行时上下文
type toolContext struct {
	h        *api.Handler
	username string
}

// deps 取共享依赖（repository/scanner 与 HTTP handler 同源，避免 scanner 互斥锁分裂）
func (c *toolContext) deps() api.Dependencies {
	return c.h.Dependencies()
}

// errLog 记录内部错误并返回可读的中文文本错误（不透堆栈/底层类型）
func errLog(msg string, err error, args ...any) error {
	args = append(args, "error", err)
	slog.Error(msg, args...)
	return errors.New("内部错误")
}
