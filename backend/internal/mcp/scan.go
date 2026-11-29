package mcp

import (
	"context"
	"errors"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ety001/multitune/internal/api"
	"github.com/ety001/multitune/internal/fsutil"
	"github.com/ety001/multitune/internal/model"
)

type createScanJobInput struct {
	Paths      []string `json:"paths" jsonschema:"要扫描的路径列表（必填，至少 1 个）"`
	PlaylistID string   `json:"playlist_id" jsonschema:"目标歌单 ID（必填）"`
}

type getScanJobInput struct {
	JobID string `json:"job_id" jsonschema:"扫描任务 ID"`
}

type listScanJobsInput struct {
	Limit *int `json:"limit,omitempty" jsonschema:"返回任务数（默认 20）"`
}

type listScanJobsOutput struct {
	Items []model.ScanJobWithPlaylist `json:"items"`
	Total int                         `json:"total"`
}

func registerScanTools(s *mcpsdk.Server, c *toolContext) {
	addTool(s, "create_scan_job", "异步创建扫描任务：后台遍历路径并把歌曲写入目标歌单。返回 task（不等扫描结束）；轮询 get_scan_job 观察状态",
		&mcpsdk.ToolAnnotations{},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in createScanJobInput) (*mcpsdk.CallToolResult, model.ScanJob, error) {
			deps := c.deps()
			if len(in.Paths) == 0 {
				return nil, model.ScanJob{}, errors.New("paths 不能为空")
			}
			if err := c.h.FSAuthorizePaths(in.Paths, c.username); err != nil {
				if errors.Is(err, api.ErrPathNotAccessible) {
					return nil, model.ScanJob{}, errors.New("无权限访问该路径")
				}
				if errors.Is(err, fsutil.ErrInvalidUsername) {
					return nil, model.ScanJob{}, errors.New("无法识别当前用户，拒绝访问文件系统")
				}
				return nil, model.ScanJob{}, errLog("校验路径失败", err)
			}
			playlist, err := deps.Playlists.GetByID(in.PlaylistID)
			if err != nil {
				return nil, model.ScanJob{}, errLog("查询歌单失败", err, "playlist_id", in.PlaylistID)
			}
			if playlist == nil {
				return nil, model.ScanJob{}, errors.New("歌单不存在")
			}
			job, err := deps.ScanJobs.Create(in.PlaylistID, in.Paths)
			if err != nil {
				return nil, model.ScanJob{}, errLog("创建扫描任务失败", err, "playlist_id", in.PlaylistID)
			}
			// 先拷贝 job 快照再启动后台任务：runScanJob 会写 job 字段（Status/Current/...），
			// 与 SDK 序列化本结果并发会构成数据竞争
			snapshot := *job
			c.h.StartScanJob(job, in.Paths)
			return nil, snapshot, nil
		})

	addTool(s, "get_scan_job", "查询扫描任务状态（pending/counting/scanning/done/error）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in getScanJobInput) (*mcpsdk.CallToolResult, model.ScanJob, error) {
			deps := c.deps()
			job, err := deps.ScanJobs.GetByID(in.JobID)
			if err != nil {
				return nil, model.ScanJob{}, errLog("查询扫描任务失败", err, "job_id", in.JobID)
			}
			if job == nil {
				return nil, model.ScanJob{}, errors.New("扫描任务不存在")
			}
			return nil, *job, nil
		})

	addTool(s, "list_scan_jobs", "列出最近的扫描任务（含目标歌单名）",
		&mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in listScanJobsInput) (*mcpsdk.CallToolResult, listScanJobsOutput, error) {
			deps := c.deps()
			limit := 20
			if in.Limit != nil {
				limit = *in.Limit
			}
			jobs, err := deps.ScanJobs.List(limit)
			if err != nil {
				return nil, listScanJobsOutput{}, errLog("查询扫描任务列表失败", err)
			}
			return nil, listScanJobsOutput{Items: jobs, Total: len(jobs)}, nil
		})
}
