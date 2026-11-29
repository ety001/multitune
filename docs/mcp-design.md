# 多音盒 MultiTune — MCP 集成设计

> 文档版本：v1.0
> 关联文档：`multitune-api-db-design.md`（API 错误码）、`AGENTS.md`（后端规范）、`development-plan.md`
> 更新时间：2026-11-29

---

## 一、背景与目标

## 1.1 背景

多音盒当前是面向车机场景的纯 Web 应用，车机前端/完整版前端全部通过 `/api/*` 访问后端。车内多人切换身份、管理歌单的操作局限于应用内 UI。

## 1.2 目标

为多音盒增加 **MCP (Model Context Protocol) 支持**，让 AI agent（如 Claude Desktop / Cursor / Hermes）通过 MCP 协议直接读取和操作多音盒——主要用于**让 AI agent 帮我整理歌单**：建身份与歌单、补录/移除曲目、重排顺序、查看播放状态、按关键词搜索音乐。

## 1.3 目标用户与场景

- AI agent（本机/局域网）替代驾驶者做歌单整理类操作；
- 车内实际使用仍走网页 UI，MCP 不替代 Web 前端。

## 1.4 边界

- **不**引入 Web 前端改动、Dockerfile 改动或懒猫打包改动。
- **不**引入用户体系/鉴权（沿用应用「无账号定位」，见 README）。
- **不**做资源（resources）/提示词（prompts）——Phase 1 只做 tools。
- **不**做 stdio（只做 `/mcp` HTTP，已确认）。

---

## 二、形态与协议

### 2.1 形态

**单一端点 `POST /mcp`，Streamable HTTP 传输。**

- 与现有 `/api/*` REST 路由完全并列，不影响前端；
- 懒猫部署与本地部署共用同一路由，零额外容器。

### 2.2 传输模式

`Stateless: true` + `JSONResponse: true`：

- 每个请求独立初始化/清理，无 session id 管理（应用是单租户、无状态语义）；
- 统一 `application/json` 响应（非 SSE 流式），降低客户端兼容风险；
- 代价：Stateless 模式下 GET/DELETE 返回 405（放弃 SSE 长连接）。本应用无需订阅能力，可接受。

### 2.3 协议与版本

- 官方 go-sdk v1.7.0 默认启用最新稳定版 MCP spec（2026-07-28）；
- Server Info：`name: "multitune"`，`version` 按以下优先级取值：
  1. **构建期注入的版本**（`internal/mcp.Version`；Dockerfile / release 构建时用 `-ldflags -X github.com/ety001/multitune/internal/mcp.Version=<tag>` 注入，当前 release 版本为 `0.0.10`，对应 git tag `v0.0.10`（当前 HEAD，CHANGELOG.md 最新条目一致））；
  2. 未注入的本地构建（`go run`、无 tag 构建）：回退 `"dev"`。
- **版本号注入是唯一可靠的接线方式**：Go 二进制本身没有版本来源（代码里无版本常量，`Dockerfile` 的 ldflags 只有 `-s -w`、无 `-X`；项目版本号只存在于 `package.yml`、CHANGELOG.md 和 git tag，与构建产物解耦）。
- **注意一致性缺口**：git tag / CHANGELOG 最新皆为 `v0.0.10`，但 `package.yml` 仍为 `0.0.9`。是否把 `package.yml` 的 `version` 同步为 `0.0.10` 属于发布流程的版本号决策（本项目按规则由用户决定），由发布时确认后处理，MCP 集成不替用户改 `package.yml`。

---

## 三、SDK 选型

**官方 `github.com/modelcontextprotocol/go-sdk`（v1.7.0）**：

- 与协议同步演进，支持 Streamable HTTP（`NewStreamableHTTPHandler`）、Stateless、JSONResponse；
- 泛型 `AddTool[In, Out]`：参数由泛型 struct + `jsonschema` tag 自动生成 JSON Schema，输出 struct 自动序列化；
- Stateless 部署特性：`ServerOptions.SchemaCache` 可跨请求共享，避免逐请求重复反射计算。

备选：`github.com/mark3labs/mcp-go`（社区最成熟、文档多）。选官方 SDK 是因为与协议保持同步演进、新代码优先官方实现；若后续遇到官方 SDK 的缺陷，可平滑切换。

---

## 四、架构与装配

### 4.1 组件

```
cmd/server/main.go
   └── api.NewHandler(cfg, db)            # 已存在的 Handler（cfg + repos + scanner）
        └── SetupRouter()
             ├── /api/*（现有 REST 路由，不变）
             └── /mcp  →  mcp.NewStreamableHTTPHandler(...)
                            └── internal/mcp：按请求构建 *mcp.Server
                                 └── 24 个 tools，直接调用 repository 层
```

### 4.2 包结构

- **`internal/mcp/`**（新增）：独立 MCP 模块。
  - `New(h *api.Handler) *mcp.Server`：构造共享 server（含工具注册），供每次 HTTP 请求复用模板；
  - 实际挂载时：`mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {...}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})`，
    每次请求经工厂函数构建**请求级 server**，闭包捕获 `*http.Request`（供工具读取懒猫用户 header 等）。
- 注册的 server 与路由注册在 `api.Handler.SetupRouter()` 内，增量少、零外溢。
- 路由挂载：`r.Any("/mcp", gin.WrapH(mcpHandler))`（必须放在 `NoRoute` 之前，否则被 404 兜底拦截）。

### 4.3 为什么不走 HTTP 自调用

工具 handler **直接调用 repository/scanner 层**，不经由 HTTP 回环（`http.Post("/api/...")`）：

- 无网络往返、无序列化开销；
- 错误处理路径与 REST 共享（同一 repo 错误码/sentinel error）；
- 懒猫用户上下文（header）直接经闭包传入，不依赖 REST 的 gin 上下文。

### 4.4 懒猫用户上下文

懒猫部署下目录与任务工具需要当前用户（`X-HC-User-ID`，ingress 注入、客户端不可伪造）。请求级闭包在工厂函数里读取：

```go
func(r *http.Request) *mcp.Server {
    username := r.Header.Get("X-HC-User-ID")
    if cfg.LazyCatUsername != "" {
        username = cfg.LazyCatUsername  // 开发机调试兜底
    }
    return mcp.New(h, username)
}
```

- 无有效用户时目录与任务工具返回文本错误（与 REST `401 + ErrCodeUserNotIdentified` 语义对齐）；
- 路径校验复用 `fsutil.IsPathAllowed` 严格前缀匹配（懒猫部署下三个根：远程挂载/USB/文档目录）。

### 4.5 请求隔离与并发

- 请求级 server 是轻量对象（每次请求构建 1 个），注册 24 个工具，实际构建开销由**共享的 `SchemaCache`** 摊平；
- SQLite 是文件级单写者锁，仓库层已自带并发安全；MCP 与 REST 走同一数据库实例，无需额外锁；
- 每个工具的执行是独立的同步调用链，无共享可变状态（除共享的 repo 实例）。

---

## 五、工具集（完整清单）

命名规则：英文 snake_case，匹配 MCP 工具名约束（`^[a-zA-Z0-9_-]{1,64}$`）。
**破坏式操作**在描述中明确标注「会删除/移除何物，不可恢复」。

### 5.1 读（12 个）

| # | 工具 | 描述 | 参数 | 对应 REST |
|---|---|---|---|---|
| R1 | `list_identities` | 列出全部身份（含默认标记、颜色、排序） | 无 | `GET /api/identities` |
| R2 | `get_identity` | 身份详情，附该身份的歌单摘要（id/name/song_count） | `identity_id` 必填 | `GET /api/identities/:id` |
| R3 | `list_playlists` | 列出某身份下的歌单（可关键词过滤） | `identity_id` 必填；`q` 可选 | `GET /api/identities/:id/playlists` |
| R4 | `get_playlist` | 歌单详情：songs（分页）+ 全量 song_ids + 总数 | `playlist_id` 必填；`limit`/`offset` 可选 | `GET /api/playlists/:id` |
| R5 | `search_songs` | 按关键词搜索歌曲（title/artist/album），空 q 列出全部 | `q` 可选；`source` 可选；`limit`(默认20，最大200) 可选；`offset` 可选 | `GET /api/songs` / `GET /api/fs/search` |
| R6 | `get_song` | 单曲详情（标题/艺术家/专辑/时长/路径） | `song_id` 必填 | `GET /api/songs/:id` |
| R7 | `get_playback_state` | 某身份当前播放状态（歌单/歌曲/位置/模式） | `identity_id` 必填 | `GET /api/playback/:identityId` |
| R8 | `get_playlist_progress` | 某歌单播放记忆点（上次播放到哪首、几秒、模式） | `playlist_id` 必填 | `GET /api/playlists/:id/progress` |
| R9 | `list_storage_sources` | 列出存储源（懒猫部署下为当前用户可访问目录） | 无 | `GET /api/fs/sources` |
| R10 | `list_directory` | 列出目录内容 | `path` 可选（默认列出根目录/当前用户远程挂载目录） | `GET /api/fs/list` |
| R11 | `get_scan_job` | 查询单个扫描任务的状态（pending→counting→scanning→done/error） | `job_id` 必填 | `GET /api/scan/jobs/:id` |
| R12 | `list_scan_jobs` | 列出最近扫描任务（按创建时间倒序） | `limit` 可选（默认20） | `GET /api/scan/jobs` |

### 5.2 写（12 个）

| # | 工具 | 描述 | 参数 | 对应 REST / repo |
|---|---|---|---|---|
| W1 | `create_identity` | 新建身份 | `name` 必填；`avatar_color` 可选；`sort_order` 可选 | `POST /api/identities` |
| W2 | `update_identity` | 更新身份（仅改传入字段） | `identity_id` 必填；`name`/`avatar_color`/`sort_order` 可选 | `PUT /api/identities/:id` |
| W3 | `delete_identity` | **会删除身份及其全部歌单与播放状态，不可恢复** | `identity_id` 必填 | `DELETE /api/identities/:id` |
| W4 | `set_default_identity` | 将某身份设为默认身份 | `identity_id` 必填 | `POST /api/identities/:id/default` |
| W5 | `create_playlist` | 新建歌单 | `identity_id` 必填；`name` 必填；`sort_order` 可选 | `POST /api/identities/:id/playlists` |
| W6 | `update_playlist` | 更新歌单（仅改传入字段） | `playlist_id` 必填；`name`/`cover_url`/`sort_order` 可选 | `PUT /api/playlists/:id` |
| W7 | `delete_playlist` | **会删除歌单及其歌曲关联，不可恢复** | `playlist_id` 必填 | `DELETE /api/playlists/:id` |
| W8 | `add_songs_to_playlist` | 把歌曲追加到歌单 | `playlist_id` 必填；`song_ids` 必填（数组） | `POST /api/playlists/:id/songs` |
| W9 | `remove_song_from_playlist` | **会从歌单移除该歌曲** | `playlist_id` 必填；`song_id` 必填 | `DELETE /api/playlists/:id/songs/:songId` |
| W10 | `update_playlist_song_order` | 按传入顺序重排歌单内歌曲 | `playlist_id` 必填；`song_ids` 必填（数组，全量有序列表） | `PUT /api/playlists/:id/songs/order` |
| W11 | `create_scan_job` | 异步扫描路径：建任务后台执行（解析 文件名/ID3 入库并自动加入目标歌单），返回任务对象 | `paths` 必填（数组）；`playlist_id` 必填 | `POST /api/scan/jobs` |
| W12 | `save_playback_state` | 保存某身份的播放状态（部分字段合并，未传入的保留现有值） | `identity_id` 必填；`playlist_id`/`song_id`/`position`/`mode` 可选 | `POST /api/playback/:identityId` |

**共 24 个工具**（12 读 + 12 写）。

**核心调用链**（AI agent 帮用户整理歌单）：

```
search_songs(q) → get_song(id) → add_songs_to_playlist(pid, ids)
list_playlists(pid) → get_playlist(pid) → create_scan_job(paths, pid) → get_scan_job(job_id) 轮询至 done → update_playlist_song_order(pid, ids)
```

### 5.3 不放入 Phase 1 的工具

| 工具 | 原因 |
|---|---|
| `batch_get_songs` | `get_playlist` 已返回 songs，冗余 |
| `get_identity` 以外的设备日志系列 | 非整理歌单场景 |

> 同步 `scan_songs` 已被异步 `create_scan_job` 收录（见 5.1/5.2）：扫描是长耗时任务
> （万级文件目录需数秒至数十秒），agent 用任务进度轮询替代同步阻塞，并发扫描互斥由 scanner 内部保证。

### 5.4 Agent 接口设计

工具的描述（`description`）与参数（`jsonschema` tag）都写中文——与应用内中文语境一致，也利于 agent 理解；参数描述短而精确，不写 REST 文档习惯的「id 必填」这类废话。

---

## 六、输出与错误语义

### 6.1 输出

- 输出为**领域数据本身**，不包 `{code, message, data}` 外壳（REST 格式对 agent 是噪声）：
  - 单个对象：直接返回对象；
  - 列表：`{"items": [...], "total": N}`（list_playlists 附带 `window_threshold`）；
  - R5 search_songs 与 R4 get_playlist 同上。
- go-sdk 自动把 `Out` struct 序列化为 JSON 文本内容（或 `structuredContent`，按 spec 处理）；
- 空列表返回 `{"items": [], "total": 0}`（非 null）。

### 6.2 错误

- **参数校验不通过**（schema 不满足、必填缺失）→ SDK 自动返回 `isError: true` + 校验失败信息；
- **业务错误**（找不到身份/歌单/歌曲、歌单/身份数量超限、歌曲不在歌单中、模式不合法、扫描中等）→ 工具 handler 返回 `isError: true` + 中文业务消息（与 REST 错误码对应的消息保持一致，复用现有 sentinel error / 错误码表）；
- **内部错误**（IO、DB）→ 记录 `slog.Error`，返回 `isError: true` + 「内部错误」；
- **不向 LLM 透出堆栈/底层错误类型**：只返回文本消息。

### 6.3 幂等特性

- `save_playback_state`：部分字段合并 upsert（与 REST 相同原子 CASE WHEN 语义）；
- `add_songs_to_playlist`：重复添加同一歌曲时跳过（`added` 小于请求数），与 REST `AddSongsToPlaylist` 行为一致；
- `create_scan_job`：后台任务，按路径 upsert（重复扫描幂等），并发扫描互斥（内部锁）；并发建任务时执行中的任务返回 `status=error` + 「扫描任务正在进行中」，界面可观测于 `get_scan_job`。

---

## 七、安全与访问控制

### 7.1 访问控制定位

- 应用**本身无鉴权**（README 明确：家庭/私有网络定位，懒猫微服网关或外部代理是访问控制的责任方）；
- MCP 端点 `/mcp` **接受相同的访问控制姿态**，不额外引入账号体系。

### 7.1.1 网关公共路径（public_path）

- 懒猫网关对 `/mcp` 关闭登录拦截（`application.public_path: [/mcp]`），其余 `/` 接口（UI/API）仍需登录；
- 已登录请求网关透传 `X-HC-User-ID`（此时 fs/目录/任务工具按该用户做标准作用域校验）；
- 未登录请求网关清空 `X-HC-User-ID` → fs/目录/任务工具返回「无法识别当前用户，拒绝访问文件系统」，不泄露文件路径；
- 身份/歌单/歌曲等维护类工具为共享数据（单租户运行），公开访问无权限差异。

### 7.1.2 MCP provider 注册（官方 Skill/MCP 规范）

- 本应用通过 `lzc-build.yml` 的 `resource_exports` 声明 MCP provider（`resources/mcp-providers/multitune/mcp.yml`，`endpoint: /mcp`）与 Skill（`resources/skills/multitune/SKILL.md`）；
- AI agent（如小龙猫）通过系统内置 `lazycat-local-resource` skill 发现本应用的 MCP provider，按 `.lzcx` 应用间访问规则连接 `http://app.<pkg-id>.lzcx/mcp`（`app.ink.akawa.ety001.multitune.lzcx`）。此内部入口由网关注入身份（`X-HC-User-ID`），fs/目录/任务工具直接可用；
- `public_path: [/mcp]` 只保证外部域名直连不被登录拦截（避免 302 跳登录页），**不注入身份**——外部直连未登录时 fs/目录/任务工具仍会返回「无法识别当前用户」；
- 外部直连请求由网关鉴权失败时，同样清空 `X-HC-User-ID`；同源调用内部入口才会带身份。

### 7.2 可选 Bearer Token（`MCP_API_KEY`）

- 环境变量 `MCP_API_KEY`，**默认空 = 不启用认证**（与当前无鉴权行为一致，仅懒猫内网内的 AI agent 可访问）；
- 设置后：`/mcp` 请求必须带 `Authorization: Bearer <key>` 头，否则 401；
- 与懒猫 ingress 注入的 `X-HC-User-ID` 正交，不影响 REST API；
- 不引入外部 OAuth/OIDC：单租户内网部署，静态 bearer token 是合适的简洁方案。

### 7.3 路径安全

- `list_directory` / `create_scan_job`：懒猫部署下只允许访问三个受限根（远程挂载/USB/文档目录），与 REST 一致；
- 非懒猫部署：与 REST 一致（容器文件系统内任意路径）；
- 无有效用户：目录与任务工具返回文本错误（不返回 401，MCP 工具无法表达 HTTP 状态码，用错误文本替代）。

### 7.4 破坏式操作

`delete_identity` / `delete_playlist` / `remove_song_from_playlist` 在工具描述中标注不可恢复。**不**做删除反悔机制（无 tombstone 设计），文档明示。

---

## 八、配置项

新增到 `internal/config`：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `MCP_ENABLED` | `true` | 是否挂载 `/mcp`（设为 `false` 关闭，不挂载路由） |
| `MCP_API_KEY` | （空） | 可选；设置后 `/mcp` 要求 Bearer token |

不新增端口/路径环境变量——`/mcp` 是固定路径，避免配置碎片化。

---

## 九、实现计划

### 阶段 1（本设计范围，单期交付）

1. `internal/mcp/` 新包：构造 server、注册 24 个工具（泛型 struct + `jsonschema`）；
   同包内定义 `var Version = "dev"`（供 ldflags 注入的版本来源），并在 server info 中使用；
2. `api.Handler` 增加 `mcpServer` 字段（惰性构建），`router.go` 挂载 `/mcp`；
3. `config.go` 增加 `MCP_ENABLED` / `MCP_API_KEY`；
4. Bearer 认证中间件（仅 `/mcp` 命中）；
5. 阶段 1 实现时由用户确认是否顺手在 Dockerfile 的 `ldflags` 里加 `-X ...Version=<当前tag>` 注入（已确认：Dockerfile 增加 `ARG VERSION=dev`，构建时 `--build-arg VERSION=<tag>` 注入，默认 dev）；
6. README 增加「MCP 集成」小节（含版本注入方式）；
7. 单元测试（工具 handler 成功/错误路径 + `/mcp` HTTP 冒烟测试）；
8. `go vet` + `gofmt` + `go test -race ./...` 通过。

### 阶段 2（不在本设计范围，记录备查）

- resources（`multitune://identity/{id}` 等只读视图）；
- prompts（如「整理通勤歌单」场景提示词）；
- 前端 MCP 测试按钮（可选，非必需）。

---

## 十、测试计划

### 10.1 单元测试（`internal/mcp` 包）

- 每个工具各跑成功路径 + 错误路径：
  - 成功：用 `t.TempDir()` 临时 DB，插入少量 fixture；
  - 错误：不存在资源 → `isError: true` + 业务消息；
  - 参数校验：缺必填参数 → SDK 拒绝（自动 isError）。
- 懒猫上下文：目录与任务工具在有/无 `X-HC-User-ID` 时分别覆盖。

### 10.2 HTTP 冒烟测试（`internal/api` 或 `internal/mcp`）

- 直接 `httptest` 起一个 `/mcp`：
  - `initialize` → `tools/list`（确认 24 个工具 + 正确描述）；
  - `tools/call`（读操作如 `list_identities`，确认 200 + 结构）；
  - `MCP_API_KEY` 设置后：无 token 401 / 正确 token 200。

### 10.3 并发

- `go test -race -count=1 ./...` 通过；SQLite 并发由仓库层保证（既有实现）。

---

## 十一、AGENTS.md 合规性

MCP 工具 handler 与 REST handler 遵循同一套规范：

- 所有 500 分支必须有 `slog.Error`（含错误类型 + context）；
- List 方法返回 `make([]T, 0)`，不返回 nil slice；
- Update 操作不做 read-modify-write 全字段写入（`save_playback_state` 走 CASE WHEN 原子合并）；
- 业务错误用 sentinel error + `errors.Is`；
- 无字符串错误比较（如 `err.Error() == "..."`）；
- `add_songs_to_playlist` 等跨资源批量校验用 `CountByIDs`（单条 SQL，避免 N+1）；
- 跨资源写入必须校验关联关系（如保存播放状态时校验歌曲属于生效歌单）。

---

## 十二、风险与缓解

| 风险 | 缓解 |
|---|---|
| 工具 schema 占用过多 token（24 个工具 × 描述 + 参数） | 描述控制在 1 句话；参数描述短而精确；list 类工具返回 items 而非全量 |
| 异步扫描需轮询状态 | agent 建任务后以 `get_scan_job` 轮询至 `done`/`error`；任务结束即自动把歌曲加入目标歌单；同步阻塞已不存在 |
| Stateless 放弃 SSE 流式 | 本应用无订阅能力需求，接受 |
| SDK 升级 breaking change | 锁定 v1.7.0，锁文件提交，CI 兜底 |
| 写操作误删数据 | 破坏式工具描述明确标注；无 tombstone 机制，依赖工具描述 + agent 自觉 |
