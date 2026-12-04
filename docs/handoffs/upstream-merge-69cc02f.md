# 任务交底：上游 `69cc02f` 合入（给 pi agent）

> 归档说明：本文是交给编码代理的原始任务交底，2026-12-04 由仓库根目录收入 `docs/handoffs/`。
> 合入已完成：`69cc02f` 已在本地历史中，`go.mod` 的 go-sdk 已是 `v1.8.1-0.20261113120057-0fa5e8407aa3`。
> 下文保留交底原文，不再维护。

## 目标

把上游 `origin/main` 的 4 个新提交合入本地分支。**手动挡**：逐文件解冲突，不自动 cherry-pick，不整体 merge。合完跑 `go build ./...` + 全量 `go test ./...`，绿了再 commit（或按要求留给用户）。

## 背景

- 项目：/Users/dengwenyu/Dev/AI/agentdock (Go)
- 本地 main 领先 fork/main 1，工作区有大量未提交改动（**别 stash、别整体 commit、别碰 UI/desktop 那些改动**）。
- `origin` = uvwt/agentdock 官方，`fork` = Dwsy/agentdock，`upstream` = fork/main。
- 我已 `git fetch --all`，4 个上游提交在本地可见。

## 4 个上游提交

1. `5e8fae4` fix(file): 倒序 read range 防 panic (#263) — text.go/text_test.go
2. `f28fb55` fix(file): unified patch 保留路径 (#259) — diff_parse.go/diff_parse_test.go
3. `238afee` fix(file): 搜索到上限保留 context (#260) — search.go/search_cap_test.go/wslfilehelper
4. `69cc02f` batch: #256/#257 + Linux nexus pair restart — 24 文件（安全边界/MCP SDK升级/Linux服务）

## ★ 关键结论（已完成调研，直接采信，别重复）

- **前 3 个 file fix 不要合**：本地 42 个独立提交已等价覆盖（text.go 有 `startLine > total || startLine > endLine` 倒序防护且重写了字节切片；search.go 有 cap 逻辑；diff_parse.go 有路径保留）。`git apply --check` 三个全 CONFLICT，属于"两边做了同一件事"，合进去是纯负担。**跳过它们。**
- **只合 69cc02f**。合并基准：`git merge-base HEAD origin/main` = `43b80c72`。

## 69cc02f 逐文件冲突情况（我已 apply --check 预演）

- **17 个能干净应用**：cmd/agentdock/server.go, core-skills/.../linux.md, docs/runtime-access-and-recovery.md, go.sum, internal/desktopruntime/* (4个,新增), internal/httpx/runtime_access_test.go, internal/httpx/runtime_analytics_access.go, internal/httpx/runtime_mcp_api_test.go, internal/mcp/client/protocol.go, internal/mcp/stdio_test.go, internal/nexusbridge/identity.go, internal/nexusbridge/identity_unix.go(新增), internal/nexusbridge/identity_windows.go(新增), scripts/install/install.sh
- **7 个冲突需手工解**：
  - `go.mod`：本地 go-sdk v1.7.0，上游升到 v1.8.1-0.20261113120057-0fa5e8407aa3（go.sum 已含新版本 hash）。直接把版本号改掉即可。
  - `cmd/agentdock/command_nexus.go`：本地也改过 nexus 命令；需把上游的 `nexusPairJSONOutput`/`--no-restart`/`--json`/自动重启服务逻辑手工融合进本地版本。
  - `cmd/agentdock/main_test.go`：配合上面加测试。
  - `internal/httpx/runtime_api.go`：★最复杂。本地工作区正加 `/internal/runtime/remote/*` 端点 + remote tunnel 的 2 分钟 timeout + `runtimeRequestBody` 的 remote 路径白名单；上游加安全边界（Host/Origin 校验、POST Content-Type 强制、AUTH_REQUIRED_FOR_PUBLIC_EXPOSURE）。两边都改了 `runtimeAPIHandler` 和 `runtimeRequestBody`，必须手工合并——保留本地 remote 逻辑 + 叠加上游安全检查。注意 `runtimeRequiresJSONContentType` 新函数要把本地新增的 POST 路径（config/manual-llm/remote 等）也纳入考虑。
  - `internal/httpx/server.go`：本地改过，叠加上游的启动 warning（Quick Tunnel tokenless）。
  - `internal/mcp/server_test.go`：配合 protocol.go 的测试。
  - `internal/nexusbridge/identity_test.go`：配合 identity.go 的测试。

## 69cc02f 内容速览

- **#256 MCP**：go-sdk v1.7.0→v1.8.1，修 protocol version fallback 继承头问题；protocol.go 加 sending middleware 检查 null tool + wrapSDKError 保留 MCPError。
- **#257 安全**：runtime_api.go 加 `validateRuntimeRequestOriginAndHost`（DNS rebinding 防护）、公网暴露无认证直接拒、POST Content-Type 强制 application/json；runtime_analytics_access.go 重构 loopback/origin 判断 + X-Forwarded-Proto。
- **Linux pair restart**：nexus pair 后自动重启 systemd/OpenRC 服务、继承服务目录 uid:gid、`--no-restart`/`--json`、errors.Is(err, os.ErrNotExist) 修 wrapped 错误。

## 操作建议

1. `git diff 69cc02f^ 69cc02f` 看每个冲突文件的上游改动。
2. 干净文件可以先 `git show 69cc02f -- <file> | git apply` 落盘。
3. 冲突文件手工编辑融合，重点是 runtime_api.go（本地 remote 逻辑必须保留）。
4. go.mod 版本号手动改（go.sum 已就绪）。
5. 验证：`TMPDIR=/tmp go build ./... && TMPDIR=/tmp go test ./...`（本机 home 有 package.json，TMPDIR=/tmp 避开 traceProjectRoot 测试的环境性失败；shell 默认已是 bash）。
6. 别碰工作区原有的 UI/desktop/我这轮的 token 优化改动。

## 注意

- 我（Alma）刚才试过应用 17 个干净文件又全部回滚了，工作区现在是干净的原始状态，你可以重新开始。
- 不要在没验证的情况下 commit。
