# 多音盒 MultiTune

一个面向车机场景的多身份音乐播放器，专为懒猫微服 LPK 环境设计。

## 简介

多音盒解决车内多人用车时的音乐切换痛点：每个使用者可以拥有独立的身份，每个身份下可管理多个歌单，播放进度、播放模式等状态按身份隔离。上车后一键切换身份即可继续上次的音乐。

## 核心功能

- **多身份快速切换**：自定义身份名称和颜色，车机首页大卡片一触切换。
- **按身份隔离歌单**：每个身份拥有独立歌单列表与播放记忆。
- **文件索引式歌单**：不复制音乐文件，歌单仅保存文件路径索引。
- **多存储源支持**：可同时访问懒猫主目录、USB 存储、SMB 共享等挂载目录。
- **双前端版本**：
  - 完整版：Vue 3，面向新版浏览器/PC 管理场景。
  - 车机版：jQuery + ES5，兼容 Chrome/WebView ≤ 74（如比亚迪车机）。
- **极简播放器**：播放/暂停、上下曲、进度条、播放列表、顺序/随机/单曲循环。
- **MCP 集成**：AI agent 经单收 `/mcp` 端点直接操作身份/歌单/歌曲/播放状态/存储目录/异步扫描任务。
- **播放记忆**：记住每个身份最后播放的歌单、歌曲与进度；播放模式（顺序/随机/单曲循环）按歌单记忆——每个歌单独立记住上次的模式，续播时歌单记忆优先、身份级作为兜底。

## 技术栈

- **后端**：Go 1.23+、Gin、SQLite（modernc.org/sqlite）
- **完整前端**：Vue 3、Vite、Pinia
- **车机前端**：jQuery + HTML + ES5
- **部署**：Docker、懒猫微服 LPK

## 快速开始

### Docker 运行（推荐）

```bash
cd ~/workspace/multitune

# 创建本地数据目录
mkdir -p data

# 构建并启动（首次构建会编译前端与后端）
docker compose up -d --build

# 访问
open http://localhost:8080
```

音乐文件请按实际路径挂载到容器内任意目录，例如：

```yaml
# docker-compose.yml 中 volumes 示例
- /home/user/music:/music:ro
- /mnt/usb:/usb:ro
```

### 本地开发运行

```bash
cd ~/workspace/multitune

# 后端（指定静态文件目录为 web/）
cd backend
go mod download
STATIC_PATH=../web go run ./cmd/server

# 完整版前端（开发模式）
cd ../frontend
pnpm install
pnpm dev

# 车机版前端为纯静态页面，已放在 web/car/，由后端统一托管
```

入口页 `web/index.html` 会自动检测浏览器版本：
- Chrome/WebView ≤ 74 跳转至 `/car/`
- 其他现代浏览器跳转至 `/full/`
- 可通过 `?v=car` 或 `?v=full` 强制指定版本（兼容旧 `?v=simple` / `?v=modern`）

## ⚠️ 重要提示

**本应用不设计用户系统、登录认证或权限管理。**

多音盒定位为家庭/私有网络环境下的车机音乐播放器，应用本身不内置账号体系和访问控制。若部署在公网或多人共享且需要隔离访问的场景，**搭建者需自行配置外部保护措施**，例如：

- 通过懒猫微服网关或反向代理配置访问控制；
- 使用防火墙、VPN 等网络层隔离；
- 在需要时自行增加认证中间件。

## 项目结构

```
multitune/
├── backend/            # Go + Gin + SQLite 后端
├── frontend/           # Vue 3 完整版前端源码（构建后输出到 web/full/）
├── web/                # 静态文件目录，由后端统一托管
│   ├── index.html      # 入口检测页
│   ├── favicon.png     # 应用图标
│   ├── logo.png        # 应用 Logo
│   ├── car/            # 车机版前端（jQuery + ES5）
│   └── full/           # 完整版前端构建产物
├── docs/               # 项目文档
│   ├── car-music-multi-identity-prd.md
│   └── multitune-api-db-design.md
├── docker/             # Dockerfile 与构建脚本
├── Dockerfile          # 多阶段构建镜像
├── docker-compose.yml  # 本地运行示例
└── README.md
```

## MCP 集成

服务端通过单收 `/mcp` 端点（Streamable HTTP，`Stateless` + `JSONResponse`）暴露 [Model Context Protocol](https://modelcontextprotocol.io) 能力，让 AI agent 直接操作身份/歌单/歌曲/播放状态，是「让 AI agent 帮用户整理歌单」的入口。

- **传输**：POST `/mcp`（`Content-Type: application/json`，`Accept: application/json, text/event-stream`）。每个请求自包含，不依赖会话。
- **工具集**：24 个（12 读 + 12 写），覆盖身份/歌单/歌曲/播放状态/存储与目录/异步扫描任务。详细清单与调用链见 [docs/mcp-design.md](docs/mcp-design.md)。
- **配置**：
  - `MCP_ENABLED`：是否挂载 `/mcp`（默认 `true`，设为 `false` 返回 404）。
  - `MCP_API_KEY`：可选 Bearer token（默认空=不启用认证）。设置后，请求必须携带 `Authorization: Bearer <MCP_API_KEY>`。
- **版本号**：`internal/mcp.Version` 变量，默认值 `dev`。发布构建通过容器构建参数注入：
  `docker build --build-arg VERSION=v0.0.11 -t ... .`
  （Dockerfile 将其转为 `-ldflags "-X ...Version=${VERSION}"`；等价本地方式：`go build -ldflags "-X github.com/ety001/multitune/internal/mcp.Version=v0.0.11" ./cmd/server`）
  注入的版本会作为 `serverInfo.version` 暴露给 MCP 客户端；未注入时保持 `dev`。版本号由发布流程决定，不在代码中臆造。
- **错误语义**：业务错误返回 `isError: true` + 中文消息；内部错误（DB/文件系统异常）记 `slog.Error` 后返回「内部错误」。未授权路径（懒猫环境越权）返回「无权限访问该路径」。
- **用户上下文**：懒猫部署下复用 `X-HC-User-ID`（ingress 注入；已登录请求由 gateway 透传，未登录请求会被 ingress 清空 header），开发机可用 `LAZYCAT_USERNAME` 兜底；fs/目录/任务工具按该用户做路径白名单校验。
- **公开访问与权限一致性**：懒猫网关对 `/mcp` 关闭登录拦截（`public_path: [/mcp]`，其余 `/` 接口仍需登录）。未登录请求（无 `X-HC-User-ID`）下 fs/目录/任务工具返回「无法识别当前用户，拒绝访问文件系统」，不暴露文件路径；已登录请求按当前用户作用域（远程挂载/USB/文档目录三根），与网页文件浏览器完全一致。身份/歌单/歌曲等维护类工具为共享数据，公开访问无差异。
- **只读与只写约束**：写操作工具在 description 中标注（如删除会删身份及其全部歌单/状态，不可恢复）；工具声明 `readOnlyHint`/`destructiveHint` 供客户端识别。

## 文档

- [需求文档](docs/car-music-multi-identity-prd.md)
- [API 与数据库设计](docs/multitune-api-db-design.md)
- [MCP 集成设计](docs/mcp-design.md)

## 许可证

MIT
