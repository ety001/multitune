package api

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/ety001/multitune/internal/config"
	"github.com/ety001/multitune/internal/db"
	"github.com/ety001/multitune/internal/model"
	"github.com/ety001/multitune/internal/repository"
	"github.com/ety001/multitune/internal/scanner"
)

// Handler API 处理器
type Handler struct {
	cfg           *config.Config
	db            *db.DB
	identityRepo  *repository.IdentityRepo
	playlistRepo  *repository.PlaylistRepo
	songRepo      *repository.SongRepo
	playbackRepo  *repository.PlaybackRepo
	deviceLogRepo *repository.DeviceLogRepo
	scanJobRepo   *repository.ScanJobRepo
	scanner       *scanner.Scanner
	mcpHandler    http.Handler
}

// SetMCPHandler 挂载 MCP 事件（传入 HTTP handler 后路由表注册 /mcp）
func (h *Handler) SetMCPHandler(handler http.Handler) {
	h.mcpHandler = handler
}

// NewHandler 创建处理器
func NewHandler(cfg *config.Config, db *db.DB) *Handler {
	songRepo := repository.NewSongRepo(db)
	// 封面缩略图缓存目录；创建失败不阻止启动，缩略图请求会降级返回原图
	if err := os.MkdirAll(cfg.CachePath, 0755); err != nil {
		slog.Error("创建缓存目录失败，封面缩略图将降级为原图", "error", err, "path", cfg.CachePath)
	}
	return &Handler{
		cfg:           cfg,
		db:            db,
		identityRepo:  repository.NewIdentityRepo(db),
		playlistRepo:  repository.NewPlaylistRepo(db),
		songRepo:      songRepo,
		playbackRepo:  repository.NewPlaybackRepo(db),
		deviceLogRepo: repository.NewDeviceLogRepo(db),
		scanJobRepo:   repository.NewScanJobRepo(db),
		scanner:       scanner.New(songRepo, cfg.ScanFormats),
	}
}

// Dependencies MCP 模块依赖注入
type Dependencies struct {
	Config     *config.Config
	Identities *repository.IdentityRepo
	Playlists  *repository.PlaylistRepo
	Songs      *repository.SongRepo
	Playback   *repository.PlaybackRepo
	ScanJobs   *repository.ScanJobRepo
	Scanner    *scanner.Scanner
}

// Dependencies 返回 MCP 所需全部依赖（与 HTTP handler 同源，只读）
func (h *Handler) Dependencies() Dependencies {
	return Dependencies{
		Config:     h.cfg,
		Identities: h.identityRepo,
		Playlists:  h.playlistRepo,
		Songs:      h.songRepo,
		Playback:   h.playbackRepo,
		ScanJobs:   h.scanJobRepo,
		Scanner:    h.scanner,
	}
}

// StartScanJob 在后台启动扫描任务，与 REST CreateScanJob 使用同一 goroutine 模型
func (h *Handler) StartScanJob(job *model.ScanJob, paths []string) {
	go h.runScanJob(job, paths)
}
