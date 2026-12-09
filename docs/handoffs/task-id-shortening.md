# 任务：task ID 瘦身 —— 从 1 开始自增、62 进制短 ID

> 交底时间：2026-12-08 09:56（Asia/Shanghai）
>
> 本文是交给编码代理的原始任务交底，保留下达时的判断、取舍预演和操作建议。
> 任务已落地后，正式产出应写进对应的 issue / 设计说明；本文件按 `docs/handoffs/README.md` 的惯例不再回改。

## 背景

AgentDock 的任务 ID 目前是 `tsk_` + 8 字节 crypto/rand 的 hex，共 20 字符，例如 `tsk_007e1dd330ebd9a7`。
这类 ID 在 agent 写 prompt、交接单、工具参数时容易被抄错或被覆盖；短序号便于口述、检索和核对。

## 目标

把新建任务的 ID 改成**从 1 开始自增的十进制序号编码成 62 进制**，保留 `tsk_` 前缀，做到短、可读、不重复；旧任务继续可用。

## 验收标准

- 新建任务 ID 为 `tsk_1` / `tsk_2` … 对应的 62 进制（`1`→`1`、`10`→`A`、`35`→`Z`、`36`→`a`、`61`→`z`、`62`→`10`）；
- ID 连续且永不复用（删除任务后序号不回退）；
- 并发创建不撞号；
- 旧任务 ID（`tsk_<16 hex>`）仍可读、可列、可删；
- 有 Go 测试覆盖上述行为。

## 已完成的代码侦察（2026-12-08，直接可用）

### ID 生成

- `internal/taskstate/validation.go:281` `newID()` → `newOpaqueID("tsk_")`
- `internal/taskstate/validation.go:285` `newOpaqueID(prefix)`：8 字节 `crypto/rand` + `hex.EncodeToString`，被 `newID()` 和 `store_transition.go:256` 的 `rev_` 共用。
- `internal/taskstate/store_create.go:76`：创建任务时 `id, err := newID()`，随后写进 `Task.ID` 和 `<root>/<id>.json`。

### 格式校验（写 API 和读取都会过）

- `internal/taskstate/validation.go:265` `ValidateTaskID(id)` → `validateID(id)`
- `internal/taskstate/validation.go:269` `validateID(id)`：硬编码 `strings.HasPrefix(id, "tsk_") || len(id) != 20`，并要求后缀是 16 位 `[0-9a-f]`。
- 调用点：`internal/tool/task/runtime_task_actions.go:35`（写 API 入参预检）、`internal/taskstate/store_read.go:240`（`loadLocked`）、`internal/taskstate/store_read.go:258`（`saveLocked`）。
- 新规则要同时接受旧格式与新格式，否则存量 663 个任务（本机 `~/.agentdock/tasks/`）会全部读不出来。

### 文件列举

- `internal/taskstate/store_read.go:156` `ListContext`：`strings.HasPrefix(name, "tsk_") && filepath.Ext(name) == ".json"`，只过滤前缀和扩展名，**不校验后缀格式**，所以短 ID 天然会被列出来；排序逻辑在 `ListContext` 后半段，需确认它是按文件名还是 `CreatedAt` 排序。

### 路径解析

- `internal/runtimeapi/dispatch.go:1104` `runtimeTaskPath(path)`：只取 `/internal/runtime/tasks/{id}[/activity|/actions]` 第一段，非空即通过，没有格式校验。短 ID 直接可用，无需改动。
- `internal/httpx` 的多处测试用 `tsk_0123456789abcdef` 等长 ID 做样例，可保留（如果新校验兼容旧格式）。

### 脱敏

- `internal/redact/model.go` 关于 `<task-id>`、`backgroundTaskId` 的注释只是说明「ID 后面不是 secret」，没有硬编码 `tsk_` 正则，不受影响。

### 相关测试

- `internal/taskstate/store_test.go:424` 用 `tsk_0123456789abcdef` 测坏 JSON；`:496` 用超长 ID 测超大文件跳过。这两个样例在新校验下仍应有效（旧格式兼容）。
- `internal/taskstate` 目前没有 `validateID` / `newID` 的单元测试，需要新增。

### 项目惯例

- 仓库 `docs/handoffs/` 保存交给编码代理的原始交底，`README.md` 说明「按交底原文保留，不回改」。本文件遵循该惯例。
- 交底格式参考：`docs/handoffs/remote-access-login-task.md`。

## 目标设计

### 1. ID 方案（先确认取舍，再动手）

**序号来源**：`Store` 现有 `.store.lock` + 内存 semaphore（`internal/taskstate/store.go` 的 `acquireStoreLock`），串行化所有 store 写操作。可以利用它保证「读当前最大值 → +1 → 写文件」原子完成，不需要单独引入数据库或 CAS。

**计数器持久化**：两种方案，选一种并说明理由：

- A. **扫描现有任务目录**：`CreateWithContext` 持锁时扫描 `*.json`，解析 ID，取最大序号 +1。优点：不需要新文件；缺点：每次创建 O(n)，本机 663 个任务尚可，但任务多了会变慢。
- B. **独立的 `.counter` 文件**：持锁时读写一个纯文本序号（如 `internal/taskstate/store.go` 管理），新 store 首次运行时从目录扫描初始化一次。优点：O(1) 创建，序号不会因删任务而回退；缺点：多一个状态文件，需要处理损坏/丢失的恢复。

**建议 B**：自增 ID 的语义是「永不复用」，删除最后一个任务后下一个 ID 应继续增长；扫描最大值方案会在删掉最后一个任务后回退并撞旧 ID/日志。`.counter` 文件用 `atomicfile.Write` 写十进整数，启动时若无 counter 则从现有合法 ID 扫一遍取最大值作为基线。

**编码**：62 进制字母表固定为 `0-9A-Za-z`（`0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz`），序号从 1 开始：1→`1`、10→`A`、11→`B`、35→`Z`、36→`a`、61→`z`、62→`10`、3844→`100`。**大小写敏感**，任何把任务 ID 转成小写的路径都必须避免（`store_create.go:29` 已有 `strings.ToLower` 仅用于 `project`，不影响 ID）。

**前缀**：**已定稿——保留 `tsk_`**（Dwsy 2026-12-08 11:14 明确确认「tsk_不需要去掉」）。新 ID 形如 `tsk_1` / `tsk_A` / `tsk_10`。兼容旧 ID `tsk_<16 hex>`。

### 2. 兼容性

- `validateID` 接受两类：
  1. 新格式：`tsk_[0-9A-Za-z]+`，首位不能是 `0`（序号从 1 开始），长度设合理上限（建议 ≤ 16）。
  2. 旧格式：`tsk_` + 16 位小写 hex，保持原样可读。
- 新增测试覆盖：新格式合法/非法、旧格式仍合法、大小写敏感、`tsk_0`/`tsk_00` 非法、超长非法。
- `ListContext` 的过滤条件不变；如加 counter 文件，注意 `.counter` 不以 `tsk_` 开头，不会被当成任务。

### 3. 本次范围与边界

- **只改 task ID**：`newOpaqueID(prefix)` 继续服务 `rev_` 评审版本号（`store_transition.go:256`），不要顺手改它。
- 不要迁移/重命名已有的 663 个任务文件：旧任务保持原 ID 继续可读可写；新任务从 1 开始自增，可能与旧任务短 ID 撞名吗？旧 ID 后缀至少 16 位小写 hex，新 ID 从 `1`/`2`…`z`/`10` 开始，长度 1~2 位，不可能等于 16 位后缀，因此**不会撞文件**。
- 不改 MCP `X-AgentDock-Task` 头、runtime events、dashboard 前端的 task ID 处理：它们只把 ID 当字符串透传。
- 不改 API 路由和 web dashboard 的展示逻辑（短 ID 直接可见）。
- 不执行任何真实的数据迁移脚本；不删除/重命名用户目录下 `~/.agentdock/tasks/` 的任何文件。
- 不 git commit。

## 交付物

1. **一份简短设计说明**：放在仓库 `docs/issues/` 或 `docs/architecture/`（参考现有 issue 命名），说明方案选型、改动文件清单、配置/兼容策略、验证步骤。
2. **实现代码 + Go 测试**，包括：
   - `validateID` 新旧格式双兼容；
   - `newID()` 或等价函数能生成 `tsk_1`、`tsk_2`…的 62 进制序号；
   - 并发创建不撞号；
   - 删除最后任务后序号不回退；
   - 旧任务仍能 `Get`/`List`/`Delete`；
   - 新建短 ID 能通过 runtime API 的 `task_id` 校验（可只测 `ValidateTaskID`）。
3. **明确告诉我**：改动文件清单、测试命令与结果、counter 文件损坏/丢失时的恢复行为、回滚方式（git checkout 这些文件即可）。

## 验证建议

- Go 项目用 `go test ./internal/taskstate ./internal/tool/task ./internal/runtimeapi ./internal/httpx`（或在仓库根目录 `go test ./...`）。
- 验证时用一个临时目录做 `taskstate.New(t.TempDir())`，不要碰 `~/.agentdock/tasks/` 里真实的 663 个任务。
- 如要人工冒烟：临时目录新建一个任务，检查文件名和 `Task.ID` 是否为 `tsk_1`，再建一个是不是 `tsk_2`，删除第一个再建是不是 `tsk_3`。

## 待确认（如果你认为有更优解，先说明理由再动手）

1. ~~prefix 保留还是去掉~~ **已定稿：保留 `tsk_`**（Dwsy 2026-12-08 11:14 确认），不要再改。
2. **counter 状态文件**：默认名为 `.counter`（放在 task state root）。如果担心和现有 `.store.lock` 风格不一致，可以叫 `id-counter` 或 `sequence.json`，选一个并在设计说明里写清楚。
