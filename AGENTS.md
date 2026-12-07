# Repository Guidelines

AgentDock 通过 MCP 把 ChatGPT / Claude / Codex 接到真实设备。改动前先读 `docs/` 中的设计基线，尤其是 `release-distribution.md`、`runtime-access-and-recovery.md`、`self-evolution-architecture.md`。

## Project Structure & Module Organization

```text
cmd/            agentdock(核心) · arbiter(更新仲裁) · shim/tray(Windows) · wsl-helper
internal/       app(ToolSpec 注册表 + Runtime) · tool/<capability> · mcp · httpx · auth
                httpx/dashboard(只读 Web 控制台静态页与 API 代理) · acp · plugin · skill
                taskstate · evolution · nexusbridge · installer · updateengine · selfupdate
core-skills/    随包分发的内置 Skill
desktop/        macOS(SwiftUI+AppKit) · Windows(WinUI3/.NET8 + Go tray)
                web-dashboard(React19+Tailwind4，只读控制台前端源码)
scripts/        install/ 公开安装入口 · test/ 脚本与 UI 回归 · governance/ 脚本清单
```

- 一个 capability 一个包；测试与被测代码同目录（`*_test.go`）。
- 平台差异用构建标签文件（`*_windows.go`、`*_unix.go`、`*_other.go`），不要写运行时 `GOOS` 分支。
- 工具 Schema 归 capability 包或 `agentdock-protocol/mcpcontract` 所有，注册只改 `internal/app/specs_<capability>.go`。

## Build, Test, and Development Commands

| 命令 | 作用 |
| --- | --- |
| `make check` | CI 等价：gofmt 校验 → 单测 → 脚本治理 → vet → build |
| `make build` | 产出 `bin/agentdock`，带 version/commit ldflags |
| `make dashboard` | pnpm 构建只读 Web 仪表盘并把 dist 同步到 go:embed 目录；前端改动后必跑 |
| `make run` | 本地起服务，默认 `127.0.0.1:8765` |
| `go test ./internal/app -run TestName` | 单包定位调试 |
| `make race` | `go test -race ./...`，CI 在 Linux 执行 |
| `make test-scripts` | shell/PowerShell 语法与 `scripts/test` 治理测试 |
| `packaging/macos/build-local.sh [版本] [--build-only]` | 一键构建 macOS App：校验 → 载荷 → `.app/.zip/.dmg` → 安装 → 启动 Core 与 App |
| `make docker-build` | 构建 runtime 镜像（另有 `dev`/`browser` target） |

浏览器集成测试需真实 Chrome：`go test -race -tags browser_integration ./internal/tool/browser ./internal/app`。

### macOS 本地构建

`packaging/macos/build-local.sh` 是本地改完桌面端后的唯一推荐入口（CI 仍走 `build-app.sh` + Release 载荷）：i18n 与 `swiftc -typecheck` 先失败 → `build-dashboard.sh` 构建 Web 仪表盘 → 编译 Core 与 core-skills 载荷 → `build-app.sh` 产出 `.app/.zip/.dmg` → 安装到 `/Applications` → 加载 Core → 启动 App。用 `--build-only` 只出包不安装。仪表盘 dist 不入库，脚本里的 `build-dashboard.sh` 是产物唯一来源；不装 Node 时设 `AGENTDOCK_SKIP_DASHBOARD=1` 会直接跳过构建，此时沿用 `dist/` 里已有的产物（裸 clone 后为空，控制台 404）。

只有 Command Line Tools、没有完整 Xcode 时：

- 当前 SDK 的 SwiftUI `@State` 由 `SwiftUIMacros` 宏实现，该插件只随 Xcode 分发。脚本会自动回退到仍用 `propertyWrapper` 的旧 SDK；也可用 `AGENTDOCK_MACOS_SDK_PATH` 指定。
- ad-hoc 签名每次重建都会改变 cdhash，SMAppService 记录的 LWCR 不匹配时 launchd 会以 `OS_REASON_CODESIGNING` 拒绝启动 Core。脚本用 `launchctl bootstrap` 直接加载 Core 绕过该约束；**机器重启后必须重跑一次脚本**。要彻底去掉这层绕过，配置稳定的代码签名身份即可（`AGENTDOCK_CODESIGN_IDENTITY`，自签名证书也满足 LWCR）。
- 桌面端保存配置只写入 `agentdock.env`，**不自动重启 Core**：避免打断正在运行的任务，新配置在下次 Core 启动时生效。

### 桌面端界面约定

- 侧栏只承载页面导航。工具/Skill/规则/插件这类目录内容走「能力 → 目录 → 可搜索列表 → 详情」三级，不要把条目平铺到侧栏。
- 分栏列表用 `.listStyle(.inset)`；`.listStyle(.sidebar)` 只给主侧栏，否则内容区会被染成侧栏灰底。
- 每个页面正文保留 `.padding(.top, 16)`（`TestMacOSPagesUseConsistentCompactTopSpacing` 会断言数量与页数一致）。
- 窗口尺寸由代码控制（`hosting.sizingOptions = []` + 显式 `setFrame`/`minSize`）。不要放开 SwiftUI 内容驱动窗口尺寸，带 `List`/`ScrollView` 的页面会把窗口拉到屏幕高度。
- 服务控制类按钮不要顺带重启 Core；重启必须是用户显式动作。

### 调用追踪契约

- 读取：`GET /internal/runtime/traces?view=summary|full`，以及 `GET /internal/runtime/traces/detail?id=`。列表默认走 `summary`（只带 `command.summary` 与字节数），详情按需拉完整记录。
- 全文旁路：仅当预览会被截断时，`Record` 同步把脱敏全文（单侧上限 256 KiB，超限打 `full_truncated`）写进 `<trace root>/full/YYYY-MM-DD.jsonl`，保留期与清理跟预览同步。`GET /internal/runtime/traces/detail?id=<id>&full=1` 按需回读；副本缺失时 `full_available=false`，UI 降级为预览。全文不进内存环、不进 summary、不进 CSV 导出。
- 写入：`Arguments`/`Result`/`command.command`/`stdout`/`stderr` 统一在 `observability.TraceStore.Record` 处先脱敏（16 KiB 扫描窗口）再截断到 8 KiB，超限打 `truncated` 标记。不要在采集侧另开截断点。
- 改 trace 字段必须同步三处：Swift 解码（`TraceRenderView.swift` / `ServiceController.swift`）、CSV 导出列、`runtime_trace*_test.go` 的字段断言。
- `intent` 是模型写的「为什么调这个工具」（仅 `bash` / `file_edit` / `run_code`，可选、≤280 字符）。它属索引信息不属正文，所以 `TraceRecord.Summary()` 保留它；写入前在 `observability.IntentFromArgs` 统一脱敏并按 rune 截断。**它只在 Web 控制台渲染**，Swift 侧刻意不声明该字段，原生界面不显示。

### 只读 Web 仪表盘契约

- 前端源码在 `desktop/web-dashboard`（pnpm + React 19 + Tailwind 4 + Solid Glass）。数据页面只读；唯一具备写入能力的页面是「配置」与「远程访问」，其余页面一律不做写操作。`make dashboard` 产出 dist 并同步到 `internal/httpx/dashboard/dist`，由 `go:embed` 打进 Core。**该 dist 不入库**（哈希文件名每次构建都变，入库只制造噪音），仓库只保留 `dist/.gitkeep` 占位——`go:embed` 遇到空目录会编译失败，所以 embed 指令用 `all:dashboard/dist` 让点开头的占位文件也算作可嵌入内容。裸 clone 后必须先跑 `make dashboard` 才有控制台，否则 `/dashboard/` 返回 404。
- 浏览器访问 `http://127.0.0.1:<port>/dashboard/`（托盘右键菜单「打开 Web 仪表盘」，端口读 `agentdock.env` 的 `AGENTDOCK_PORT`，缺省 8765）。所有数据请求走同形前缀 `/dashboard/api/*`，**不要**让前端直连 `/internal/runtime/*`：
  - 生产由 `internal/httpx/dashboard.go` 的 loopback-only 代理把 `/dashboard/api/*` 重写成 `/internal/runtime/*`，服务端注入 `AGENTDOCK_AUTH_TOKEN`；开发由 `vite.config.ts` 的同形中间件代理。token 绝不进前端代码或 dist。
  - 代理对所有非 SSE 响应 JSON 递归脱敏（Authorization/Cookie/token/password 等）；SSE 事件流是摘要投影，流式透传不清头。直连 `/internal/runtime/*` 的 Bearer/OAuth 鉴权边界不变。
  - 静态页用 `ServeContent` 直出并做 SPA 回退 index.html；**不要用 `http.FileServer`**（会把 `/index.html` 301 到 `./`，在 `/dashboard/` 前缀下形成跳转循环）。CSP 为 `default-src 'self'`。
- Vite `base` 由 `command` 决定：build 用 `/dashboard/`，dev 用 `/`。改前端路由或静态资源路径时，务必同时验证 dev（`:5173`）和 embedded（`:8765/dashboard/`）两种模式。
- 数据接口约定：`/dashboard/api` 映射到 `/internal/runtime`，因此前端 `api.ts` 的 path 与 runtime 路由一一对应。新增 runtime 接口后，仪表盘要接入就在 `api.ts` 加类型与方法，不要另开后端通道。
- 配置页：`GET/POST /internal/runtime/config`、`POST /internal/runtime/config/restart`（`ConfigRuntime` 可选能力，`internal/app/runtime_config.go`）。只暴露 `editableConfigKeys` 白名单（host/port/log_level/mcp_apps_mode/browser*/acp*/trace*/network_capture*），token/OAuth/设备身份**绝不回显或可改**；`init()` 会断言白名单不含敏感 key。写入用 `envstore.ParseFile` + `atomicfile.Write(0600)` 保留未知 key；校验失败返回 400 `CONFIG_INVALID`。重启走 `agentdock service restart --runtime-root`，只有 launchd/SMAppService 管理的实例可重启，手动启动的实例返回明确错误而不是杀掉后拉不回来。
- 远程访问页：`GET /internal/runtime/remote` + `POST /internal/runtime/remote/{token,nexus/pair,tunnel}`（`RemoteAccessRuntime` 可选能力，`internal/app/runtime_remote_access.go`）。凭据类写入不进 `editableConfigKeys`，走独立端点各自校验：token 轮换原子写 env；Nexus 配对与 Tunnel 配置经独立 CLI 子进程（`agentdock nexus pair/status`、`agentdock tunnel configure`）执行，与桌面端同一条路径。信任边界不变：代理仅接受本机直连（隧道流量 403），密钥值任何情况下不回显（token 只报 configured）。
- 前端改动后必跑 `make dashboard` 重生成并提交 embed dist，否则发布出去的 Core 仍是旧页面。

## Coding Style & Naming Conventions

- 必须 `gofmt`（`make fmt`），`go vet` 零告警；无 golangci-lint。
- 包名小写单词；导出符号必须有注释；错误用 `fmt.Errorf("verb subject: %w", err)` 保留链。
- 注释解释**为什么**（协议约束、失败模式、历史包袱），不描述代码做了什么。
- 单函数只做一件事；边界处校验并 fail fast，不做防御性冗余分支。

## Testing Guidelines

- 标准库 `testing`，无断言库；优先表驱动与 `t.Helper()`。
- 契约不可漂移：改 Input/Output Schema 必须同步跑 `contract_drift_test`、`output_contract_coverage_test`。
- CI 覆盖 Linux/macOS/Windows；Windows 测试后**工作树必须干净**，测试不得残留临时文件。
- 新增脚本须登记 `scripts/governance/inventory.yaml`；超过 300 行需写 `oversize_justification`。
- 桌面端改动至少跑 `go test ./scripts/test`（侧栏、间距、i18n、应用菜单等静态断言都在这里）与 `python3 scripts/test/check-macos-i18n.py`。

## Commit & Pull Request Guidelines

- Commit messages are written in English: `type(scope): English description`, e.g. `fix(windows): restore tunnel after service restart`.
- Do not include `(#PR)` in local commit messages; add the PR number only when the commit is squashed into a PR title.
- `type` 用 `feat|fix|refactor|perf|chore|docs`；`scope` 用平台或模块：`windows`、`macos`、`release`、`mcp`、`desktop`、`installer`、`tunnel`、`skill`。
- PR 必须通过 `make check`；只改了单平台时明确写出未验证平台。
- 改动更新/安装链路时，说明 rollback 路径；不要提交新的版本号特判。

## Security & Configuration Tips

- 不提交 token、配对码、设备身份；配置样例只改 `.env.example`。
- 调用追踪会把 `bash` 的命令与 stdout/stderr 落盘（默认脱敏 `KEY=value`、`Authorization:`/`X-Api-Key:`、JSON token、URL 内嵌凭据），但仍可能残留自由文本里的密钥：不要把 trace 内容原样贴到公开 issue/PR。
- `/internal/runtime/*` 未启用认证时仅允许回环访问；公网必须 Bearer 或 OAuth。
- 不可信路径用 `os.OpenRoot` 约束；权限校验用 `internal/fs/securepath`，写入用 `internal/fs/atomicfile`，不要手工拼接后直接 `os.ReadFile`。
- 自进化裁决只属本地 AgentDock；Nexus 侧只存储 Recall/Workflow，不要在 Core 加模型 Provider 调用。
