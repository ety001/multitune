# AGENTS.md — MCP 集成（internal/mcp）

给工作在 `/mcp` 接口的 agent 看。设计依据：`docs/mcp-design.md`（架构、工具全清单、错误语义、安全、测试计划）——本文件是它的快速索引，冲突时以设计文档与代码为准。

## 核心事实（不要猜）

- 单一端点 `/mcp`（Streamable HTTP，`Stateless: true` + `JSONResponse: true`，GET/DELETE 返回 405），挂载在 `api/router.go` 的 NoRoute 之前
- 24 个工具（12 读 + 12 写），注册在 `internal/mcp/{identity,playlist,song,playback,fs,scan}.go`
- 工具**直接调用 repository 层**，不走 HTTP 回环；只读依赖由 `api.Handler.Dependencies()` 提供（共享 scanner 与 DB）
- 懒猫部署：`usernameFor` 先读 `cfg.LazyCatUsername`（开发机兜底），没有再读 `X-HC-User-ID`（ingress 注入）；路径约束与 `fsutil` 严格前缀匹配一致（远程挂载 + USB + 文档目录三个根）
- 写操作打 `DestructiveHint: boolp(true)`；幂等写打 `IdempotentHint: true`；读打 `ReadOnlyHint: true`
- `internal/mcp.Version` 默认 `"dev"`；发布构建经 `--build-arg VERSION=<tag>`（Dockerfile 转 `-ldflags -X ...Version=`）注入
- `/mcp` 为懒猫网关 `public_path`（无需登录）；未登录请求网关会清空 `X-HC-User-ID` → fs/目录/任务工具返回「无法识别当前用户，拒绝访问文件系统」（与 REST 一致）
- `MCP_ENABLED=false` 跳过挂载；`MCP_API_KEY` 设置时要求 `Authorization: Bearer <key>`（`subtle.ConstantTimeCompare` 常量时间比较），空则不启用认证；Bearer 失败返回 401 + JSON 错误体
- 总览：tools 输出**领域数据本身**（不包 `{code,message,data}`）；列表 `{items,total}`，`list_playlists` 附 `window_threshold`（取 `PlaylistWindowThreshold`，默认 36，**不是** `MaxPlaylistsPerIdentity`）

## 错误语义（一致即可，不要引入新模式）

| 层 | 处理 |
|---|---|
| 参数缺失/schema 不满足 | 由 SDK 自动返回 `isError: true` |
| 显式校验失败（空名称、数组为空、越权、不存在等） | `errors.New(中文消息)`，不 `slog.Error` |
| 内部错误（repo/IO/扫描失败） | `errLog("...", err, ...)` → `slog.Error` + 返回「内部错误」 |

不要向 LLM 透传底层错误类型/堆栈。

## 改动约定

- 新增工具：在对应文件里 `addTool(s, "name", "中文描述", annotations, handler)`，handler 签名 `func(ctx context.Context, req *mcpsdk.CallToolRequest, in In) (*mcpsdk.CallToolResult, Out, error)`
- 可选字段一律 `*T` + `json:"x,omitempty"`（jsonschema-go 的可选推断规则；否则被推断为 required）
- 新工具：smoke_test.go 的工具清单断言（当前 24 个）+ tools_test.go 的成功/错误路径（见 `TestMCP_ListPlaylists_WindowThreshold` 等）
- 同步 REST 行为：错误文案、列表排序、限额裁剪（`get_playlist` ≤200/`search_songs` ≤200/`list_scan_jobs` >50→20）与 REST handler 保持一致
- `create_scan_job` 必须返回 `*job` 快照再 `c.h.StartScanJob(job, paths)`（runScanJob 写 job 字段与 SDK 序列化竞争）
- 提交前：`go vet ./...` + `gofmt -l .` + `go test -race ./...`

## 易踩的坑

- 扫描状态枚举：`pending → counting → scanning → done / error`
- `search_songs` 的 q **不** TrimSpace（与 REST `ListSongs` 一致）；`list_playlists` 才 TrimSpace（与 REST 一致）
- 列表 Items 一律非 nil（`make([]T, 0)`），不要返回 nil slice（SDK 会渲染为 `null`）
- 不自行改 `package.yml` 的 version（规则：仅实机部署测试时写入，版本号由用户给出）

## 验证入口

- 本地：`go test ./internal/mcp/`（成功/错误路径 + 懒猫有/无 `X-HC-User-ID`）
- 线上：未认证请求直接 `POST /mcp` 应 200（无需登录）；未登录 fs/目录/任务工具应返回「无法识别当前用户」错误（不泄露路径）
- 构建后：二进制内嵌版本号（`-X` 注入）→ `POST /mcp` 的 `initialize` 应返回 `serverInfo.version` 等于注入值；`GET /mcp` 返回 405（stateless）
- PR 合并前：同步 `docs/mcp-design.md` 的工具/配置/测试计划（它是本文件的源头）
