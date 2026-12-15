# Changelog / 变更日志

All notable changes to this project are documented here. / 本项目所有重要变更记录于此。

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); dates use `YYYY-MM-DD`.
格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，日期采用 `YYYY-MM-DD`。

## [Unreleased]

### Changed / 变更

- **Web 控制台清除已砍能力的残留配置与文案（2026-12-12）**：此前 ACP、浏览器自动化与 macOS Accessibility（`cd487da3`）以及 recall 向量检索（`9884132a`）已从后端整栈移除，但 Web 控制台前端未同步清理——配置页「能力」分组仍显示 5 个已失效的环境变量（`AGENTDOCK_BROWSER_ENABLED` / `BROWSER_CDP_URL` / `BROWSER_REUSE_EXISTING_CDP` / `ACP_ENABLED` / `ACP_DEFAULT_PROFILE`），概览页仍读后端已不再返回的 `browser_enabled` 显示 Browser 开关。现在删除这些死字段、`Status` 类型里的 `browser_enabled` 与 App 空壳兜底值；RemoteAccess 与类型注释中「Nexus 承担 recall/evolution/task/资源库」的过时描述改为「统一 MCP 接入、跨设备路由与产物传输」。随 AgentDock 用户指南与 `agents-context.md` 同步删除 Recall/Workflow 已不存在的能力描述。`traceToolGroups.ts` 里 `recall_*` 的分组映射**保留**——历史追踪记录仍带这些工具名，删掉会让旧记录失去分组。前端类型检查与构建通过。

- **调用追踪：`task_manage` 入参补齐列表摘要，详情默认展开结构化入参（2026-12-11）**：`task_manage` 的结果几乎全是同一份任务状态回显，连续几条调用在列表里长得一模一样（只显示同一个关联任务名），详情页入参又默认折叠、还要点开才看得见那行长 JSON。现在落盘时从已脱敏的 Arguments 预览派生一个 `args_summary` 小字段（动作 + 一句摘要，如 `checkpoint · 已完成 4 份文档`），summary 投影保留它，列表行直接以它作标题；旧记录没有该字段时前端自然降级。详情页对 `task_manage`/`task_create` 默认展开入参，并按字段拆开展示（动作、摘要、完成步骤、当前步骤…），原始 JSON 仍可复制。
- **任务看板拖拽闭环 + 子任务卡片内展开（2026-12-11）**：任务看板此前只能拖到「已完成」列并尝试完成，拖到「阻塞」「进行中」列都无响应，父卡的子任务进度条也点不开。现在 Runtime 写接口开放 `block`/`resume` 两个动作（复用既有状态机校验与固定摘要兜底，不复制迁移规则；`final_review` 仍只归 `task_manage`，已通过评审的任务拖到阻塞列会被后端明确拒绝）；前端 `taskAction` 统一发 `complete`/`block`/`resume`，拖拽合法性按「源状态 → 目标列」同一套判定决定落点高亮与是否发请求，失败按后端原话明确提示前往详情页评审。父任务卡的子任务进度条改为可点击展开，展开后直接列出其直接子任务（从全量任务按 `parent_id` 过滤，点行进详情；搜索模式下回退当前看板数据），与详情页的「一层子任务摘要」口径一致。已验证：后端 `internal/tool/task`、`internal/taskstate`、`internal/runtimeapi` 共 249 条测试通过，前端类型检查通过，浏览器实测三条拖拽拒绝/成功路径与子任务展开均正常。

- **任务支持子任务树形结构（单父树，仿 GitHub 子 issue）（2026-12-11）**：`Task` 新增 `parent_id`（空为根任务，旧存量文件零迁移解码为根）。创建时带 `parent_id`即在父任务下建子任务（`task_create` / `task_manage create` 均可），未填的 `project`/`device` 从父任务继承；父任务不存在、已完成时创建直接拒绝（发号前校验，不消耗序号）。子任务有独立状态机与完成条件，任意深度嵌套（子任务还能再挂孙任务）。`list` 可带 `parent_id` 只看直接子任务，列表项与 `get` 详情带直接子任务进度（已完成/总数，口径同 GitHub 子 issue 的 "已关闭 X/Y"）；`get` 详情附一层直接子任务摘要。父任务完成不被未完成子任务门禁；删父任务时直接子任务清空 `parent_id` 变根并留痕，孙辈不动。详见 [issue](docs/issues/跨平台UI/20261211-任务子任务树形结构.md)。

- **新建任务 ID 改为短序号（`tsk_1`、`tsk_a`、`tsk_10`…），历史长 ID 零迁移继续兼容（2026-12-11）**：此前新建任务的 ID 是 `tsk_` + 16 位随机 hex（20 字符），agent 写 prompt、交接单引用时容易抄错。现在序号从 1 开始自增、36 进制编码（字母表 `0-9a-z`），保留 `tsk_` 前缀（`tsk_1`、`tsk_9`、`tsk_a`、`tsk_z`、`tsk_10`）。计数器落在任务目录 `.counter`（纯文本十进制、0600 原子写），发号在现有 store 锁内串行，序号永不回退（删任务不回收）；计数器丢失/损坏/被回滚时扫目录从现有短 ID 恢复基线并跳过已存在的同名文件，不覆盖已有任务。校验双格式兼容：旧 20 字符长 ID 继续可读可列可删，新格式首位不能是 `0`、上限 16 位并防解码溢出。原交底的 62 进制 `0-9A-Za-z` 因大小写不敏感文件系统（macOS 默认 APFS）上 `tsk_A` 与 `tsk_a` 落盘为同一文件、探针实测整段跳号，改用大小写不敏感安全的 36 进制，详见 [issue](docs/issues/跨平台UI/20261211-任务ID短序号化.md)。

- **`list_dir` 更名为 `tree_dir`，输出默认改为紧凑树文本**：目录列举工具的返回形态从「每个条目一个 JSON 对象（name/path/type/size_bytes/modified/is_hidden）」改成「一整块树文本」——每行一个节点，目录以 `/` 结尾，每层缩进 2 个空格。同一份目录在实测里体积降到原来的 15% 左右（`internal/tool/file` 65 条目：10124B → 1488B；`internal` 200 条目：32153B → 4807B），因为共享的路径前缀在树形结构里只出现一次。工具名同步改为 `tree_dir`（旧名不再注册），`internal/tool/file` 的 `ListRequest`/`ListDir` 改名为 `TreeRequest`/`TreeDir`，`list_dir_fd*.go` 等文件同步改名。入参新增可选 `format`：`tree`（默认）返回树文本，`entries` 返回原来的结构化条目数组（含 size_bytes/modified），两者互斥不会重复付 token；输出新增 `entry_count` 与 `max_depth`（回传实际遍历深度，避免调用方把「深度截断」误读成「目录是空的」）。目录专属的元数据（大小、修改时间）默认不再返回，需要时显式要 `format=entries`。macOS 调用追踪卡片改为渲染树文本（按行分页，与 read_file 代码块同一套「加载更多」交互），旧 `list_dir` 历史 trace 仍按结构化形态渲染。

### Added / 新增

- **任务路径索引 + 控制台服务端搜索**：`task_manage list` 的 `path` 之前只能匹配任务的 `project` 字段，「哪个任务改过这个文件」无从回答；控制台的搜索也还是把 1 万条任务拉回浏览器本地过滤。现在两头都补齐了：
  - **任务 → 路径索引**（`internal/taskstate/path_index.go`）：每次工具调用带 `task_id` 时，把 `file_edit` 真正改动过的文件（含 move 目标，dry_run / 未改动不算）与命令执行的工作目录，按绝对路径追加到 `<AgentDockHome>/state/task-paths.jsonl`。读取类调用不入索引——它们量大且不代表任务动过文件。索引独立于 trace 开关，读取时整份加载进内存（按归一化路径→任务集合），超过 64MB 自动重写去重；同一进程内同一个 (任务, 路径) 只写一行。之所以不直接查 trace：归档按天 zstd 压缩，检索要逐条解压，本机 traces 目录已有 598MB。
  - **两种搜索入口**：MCP 工具保持 `query` / `path` 两个精确参数（`path` 现在同时匹配 project 与索引里的文件路径）；`GET /internal/runtime/tasks` 新增 `q` 宽搜索（关键词 / 项目路径 / 文件路径任一命中）与 `matched_count`，供控制台单搜索框使用。
  - **控制台**：任务页搜索改为 250ms 防抖 + 服务端 `q`（200 条上限），提示文案改为「搜索标题、项目或改过的文件路径」，命中数超过返回上限时显示「匹配 N 条」角标；服务端不可用时自动退回本地过滤。
  - 已验证：隔离 home 下建任务 → `file_edit` 带 task_id → 索引落盘绝对路径 → MCP 按绝对文件路径反查命中、HTTP `q=文件名` / `q=关键词` 各命中 1 条；Playwright 实操控制台输入文件名后列表只剩该任务。

- **`bash` 输出被截断且 `run_code` 可用时，截断提示改为推荐用 `run_code` 处理大输出**：此前截断提示只说「完整输出在 `full_output_path`，需要时用命令读」，模型常把外挂文件整份读回上下文，等于把刚省下的预算又花掉一遍。现在只要 `run_code` 在当前工具档案里可调用，`output_notice` 会追加一句「优先用 `run_code`：在沙箱里 `tools.bash(...)` 取这份输出，过滤或聚合后只返回需要的字段，不要把完整内容塞进上下文」。`run_code` 被工具档案关掉时不追加（不推荐一个调不动的工具）；由 `run_code` 沙箱内部发起的 `bash` 调用同样不追加（沙箱里再推荐沙箱没有意义）。判定复用 session 层的截断标记（`stdout_truncated`/`stderr_truncated`，与完整输出外挂是同一个判定），未截断的小输出完全不受影响。

- **`task_manage list` 新增 `query` / `path` 搜索**：此前查询任务只有 `status` + `limit` 两个条件，模型要找某个项目或某段关键词相关的任务，只能全量拉回来自己筛（Web 控制台的搜索是前端在本机过滤，模型侧完全用不上）。现在 `task_manage {action:"list"}` 支持：① `query` 关键词，大小写不敏感匹配 title / goal / summary / project，字段口径与 Web 控制台任务搜索一致；② `path` 路径定位——任务 `project` 等于该路径、是它的祖先目录（可直接拿具体文件路径反查所属任务）、包含该定位串、或目录名与路径中某一段相同时命中；实测 678 条真实任务里用 `/Users/dengwenyu/Dev/AI/pi-session-manager/src/App.tsx` 能同时命中 `pi-session-manager`（短名）与 `/users/.../pi-session-manager`（路径）两种写法，耗时 27~143ms；③ 两者同时给出取交集，输出新增 `matched_count`（限量前命中总数），用于区分「就这么多」和「被 limit 截断」。`query` / `path` 出现在非 list 动作上直接报 `INVALID_ARGUMENT`，不静默忽略。过滤下沉到 `taskstate.ListFilter` / `ListFilteredContext`，`ListContext` 成为它的薄包装，服务层不复制匹配规则。

- **新增「强制任务 ID」开关（默认关闭）**：此前 `task_id` 只是挂在所有非任务工具上的可选关联键，模型不传也不影响调用，于是这次调用在任务矩阵与调用追踪里没有归属。新增 `AGENTDOCK_TASK_ID_REQUIRED`（默认 false，写进 `agentdock.env`，并接到 Web 控制台「配置」页）。开启后：① 工具契约里 `task_id` 进入 `required`，客户端与模型从 schema 就知道这次调用必须挂任务，不必等被拒绝才后知后觉；② `Runtime.Call` 在参数校验前拦截缺 `task_id` 的调用，返回 `TASK_ID_REQUIRED` 并提示「先调 `task_create` 拿到 task_id 再重试」，来源断掉的调用不留痕；③ `task_create` / `task_manage` 自身豁免（它们正是任务 ID 的来源与管理者）；④ 任务 ID 也可由 `X-AgentDock-Task` 请求头携带，服务端会把请求头的值补进参数再校验，两种传法都算数。`agentdock_context` 的规则同步追加强制模式说明，避免模型靠试错发现这个约束。

- **Web 控制台新增自绘下拉组件，替换全部原生 `<select>`**：原生选择器在 macOS 上展开是系统菜单样式（带勾选、与控制台自绘的筛选按钮组风格割裂），且无法跟随控制台的明暗主题。新增 `desktop/web-dashboard/src/components/Dropdown.tsx`：触发器是 `button` + `aria-haspopup="listbox"`，列表是 `role="listbox"` / `role="option"`，配 `aria-activedescendant` 播报当前高亮项；支持 ↑↓ 移动、Home/End 首尾、Enter/Space 选中、Esc 关闭并归还焦点、首字母定位。面板挂到 `document.body` 避免被滚动容器裁剪，随触发器滚动实时跟随，空间不足自动向上翻转，宽度自适应内容（任务 ID 等次要信息不再被切掉）。替换范围 16 处：调用追踪（任务筛选 + 移动端工具筛选）、任务与告警（项目选择）、文件变更（任务筛选）、文件发布（有效期）、远程访问（隧道模式）、配置（enum 字段）、调用分析（3 个分面筛选 + 降序维度 + 时段）、历史图表（汇总单位 + 查看时段）、高亮设置（主题 + 预览语言）、MCP（Profile 切换 + 传输方式）。

- **`bash` / `file_edit` / `run_code` 新增可选入参 `intent`，让模型说明「为什么调这个工具」**：schema 上限 280 字符（`toolcontract.IntentMaxLength`），只在这三个会被人审阅的高价值工具上公开；不传完全不影响调用，传了则按通用脱敏规则清洗后存入 trace 记录的新字段 `intent`（记录时按 rune 再兜一次 `IntentMaxChars`，兼容已落盘的旧数据）。`intent` 属索引信息而不属正文，因此 `Summary()` 投影保留它，列表接口不拉详情也能显示；同时参与 trace 自由文本搜索，并作为 CSV 导出的末尾追加列。Web 控制台调用追踪的列表行以两行限高渲染、详情页顶部单独成条，**只在 Web 控制台呈现**，macOS / Windows 原生界面不改。改动覆盖三处请求结构（`command.ExecRequest` / `file.EditRequest` / `coderun.Request`）与契约测试，新增 `internal/observability/trace_intent_test.go`、`internal/app/runtime_trace_intent_test.go`。

### Fixed / 修复

- **`run_code` 入参 schema 补回「code 与 path 恰好给一个」的互斥约束**：`f98074c2` 给 `run_code` 增加 `path` / `persist` 入参时，把原来的 `required: ["code"]` 换成了纯描述文字里的「exactly one of code/path is required」——JSON Schema 描述不是约束，于是空入参 `{}`、`code` 与 `path` 同时给出都能通过 schema 校验，只能等运行期 `runner.go` 才报「exactly one of code or path is required」，客户端侧的输入校验形同虚设。现在入参 schema 加 `oneOf`（两个分支各声明 `type: object` 与对应 `required`，与 `file_publish` 的既有写法一致），空入参与双给都被 schema 拒绝。

- **调用追踪不再把家目录误判成项目根**：项目根是「从文件路径向上找 `.git` / `go.mod` / `package.json` 等标记，命中的那一层」。家目录里常留着散落的 `package.json`（例如在 ~ 下直接跑过一次 `npm install`），一旦命中，`~` 下所有文件都会被归进同一个假项目，追踪页的项目分组就此错位。现在向上查找到用户家目录就停：家目录本身不算项目根，家目录以下的项目照常识别。

- **配置回显里 `AGENTDOCK_MANUAL_LLM_MODELS` 按运行期的归一化形式显示**：模型别名在 `agentdock.env` 里保留用户原文（如 ` gemini4neon, , gemini4neon, another-model `），运行期按逗号切分、去首尾空格、丢空项。回显与「是否已生效」判断此前直接拿原文和归一化后的生效值比，于是重启后两者永远不相等——「待重启生效」提示消不掉，回显也一直显示未生效的原始文本。现在比较与回显都先归一化（`config.NormalizeCommaSeparated`）。

- **补齐 `task_manage` 契约测试与脚本治理清单（2026-12-15）**：任务归档功能给 `task_manage` 的 action 枚举加了 `archive` / `restore_archive`，`internal/mcp/registry_test.go` 的期望值没同步，`internal/mcp` 整包测试红；`ade994a7` 新增的三个脚本（`scripts/install/install-agentdock-nexus.ps1`、`scripts/install/windows-supervisor/start-agentdock.ps1`、`scripts/nexus/node-exec.sh`）没有登记进 `scripts/governance/inventory.yaml`，`scripts/test` 的治理清单测试在 HEAD 上就已失败。现在期望值补齐两个归档动作，三个脚本按用途登记（便携版安装 / Windows supervisor / 运维手工脚本），`internal/observability` 两个文件同时补 `gofmt` 对齐。

- **`bash` profile 测试不再受宿主环境影响**：`TestHostBashProfileFindsADBWithoutReplacingExplicitPATH` 想验证「默认 PATH 能找到 `$HOME/Library/Android/sdk/platform-tools` 下的 adb」，但开发机自己的 PATH 里就有真 adb（`~/Library/Android/sdk/platform-tools/adb`），它会抢在 AgentDock 追加的目录之前命中，测试在装了 Android SDK 的机器上必然失败。现在测试先从继承的 PATH 里剔掉真实的 SDK `platform-tools` 目录，只验证 AgentDock 自己的追加逻辑。

- **命令输出被截断时，完整输出的外挂路径现在可见**：命令输出超过「最后 2000 行或 50KB（先到为准）」时，完整内容会被写到 `<AgentDockHome>/tmp/command-output-*.txt`，路径放在结果的 `full_output_path` 字段——但这个字段此前**没有任何消费方**：既没进 trace 记录，Web 控制台与 macOS 卡片也不渲染。于是调用追踪页只显示被截断的片段，看不到「完整输出在哪」，只能重新跑一遍命令。现在 `internal/observability/trace_command.go` 会把 `full_output_path` 收进 trace，Web 控制台在输出块下方显示橙色提示条（「输出已截断，完整内容见 <路径>」+ 复制按钮），macOS 端在「output truncated」徽标旁补同样的路径。

- **配置页回显改为读 `agentdock.env` 文件，不再显示 Core 启动时的旧快照**：配置保存只写文件，Core 要重启才重新读取；回显却取 `r.cfg`（进程启动快照），于是保存后刷新页面看到的还是旧值——用户以为保存失败，实际文件已经改对了（例如把「磁盘追踪保留天数」改成 30、「磁盘追踪归档天数」改成 0，文件已写入，页面却仍显示相反的旧值）。现在回显以文件为准，同时新增 `pending` 字段列出「已落盘但尚未生效」的键：Web 控制台在顶部显示待生效项汇总，每个字段旁挂「待重启生效」标记，`restart_hint` 也会区分「全部已生效」与「有 N 项尚未生效」。热切换项（`AGENTDOCK_MANUAL_LLM_ENABLED`）的进程值与文件值本就可能不同，不计入待生效。

- **macOS Core 的 launchd `ProcessType` 由 `Background` 改为 `Interactive`，修复经 AgentDock 跑的本地构建比终端慢一个数量级**：`ProcessType=Background` 会让 launchd 给 job 及其整棵子进程树打上 `PRIO_DARWIN_BG`（`PRI=4`），只会被调度到 E-core 且磁盘 I/O 走 `IOPOL_THROTTLE`。在 M3 Max 上同一份纯 CPU 负载从 101ms 劣化到 575ms（5.7×），64 MiB 落盘从 21ms 劣化到 51ms；连锁后果是 Gradle 的 `KotlinCompileDaemon` 启动过慢、4 次 RMI 重试超时后退回无 daemon 单线程编译，`assembleAppDevDebug` 从 1m03s 变成 10 分钟超时。实测 `Adaptive` 在 CPU 争抢下更差（比 `Interactive` 慢 30×），缺省 Standard（`PRI=20`）也慢 4.7×，因此只有 `Interactive`（`PRI=31`，与终端同级）可用。CLI 安装器（`internal/installer/units.go`）的 Core LaunchAgent 此前缺省为 Standard，同步显式声明 `Interactive`；`com.uvwt.agentdock.tunnel` 只做本地转发、不跑构建，保持 `Background` 不动。

### Changed / 变更

- **上游客户端头的记录上限放宽到 48 条 / 单值 1024 字节**：Nexus 自 2026-12-07 起转发完整客户端请求头（不再按白名单筛），节点侧记录端仍限 16 条 / 单值 256 字节，导致「放开了但 trace 只记下字典序最前的 16 条」。上限抬到 48 条 / 1024 字节后，一次真实 Chrome 请求（常规 15~30 条）可完整落进 `upstream_headers`。上限本身保留，用于兜住异常客户端用超长头撑爆单条 trace 的情况。

- **`read_file` 输出默认预算对齐 pi read 工具**：由原来只按 256 KiB 字节裁剪，改为「2000 行或 50KB（51200 字节）先到为准」，默认调用一次最多读 2000 行，超出时返回 `truncated_reason=max_lines|max_bytes` 与 `next_start_line` 供续读。两个上限同一趟扫描判定，`truncated_reason` 报告真正先命中的那个（此前宽行文件会被行数上限抢先误报）。首行单独超预算时按 UTF-8 边界截断并保留一行，避免返回空内容。显式放大 `max_bytes` 表示要完整内容，此时停用行数上限、只按字节裁剪，与 `exec_command` 的既有规则一致。入参保持 `path`/`start_line`/`end_line`/`max_bytes` 不变。

- **工具调用历史默认长期保留**：磁盘追踪取消 2,000 条上限，并默认保留到主动清理。调用分析独立持久化调用明细，增加长期查询范围和入参、出参字节数统计。

- **Web 仪表盘的 `go:embed` 产物不再入库**：`internal/httpx/dashboard/dist` 里的哈希文件名每次构建都变，入库只制造 diff 噪音。改为被 `.gitignore` 忽略，仓库仅保留 `dist/.gitkeep` 占位；embed 指令随之改成 `all:dashboard/dist`，因为 `go:embed` 默认跳过点开头的文件、只有占位文件时会判定「目录无可嵌入内容」而编译失败。裸 clone 后需先跑 `make dashboard`（`build-dashboard.sh` 同步完会补回 `.gitkeep`），否则 `/dashboard/` 返回 404。release 工作流本来就在编译 Core 前构建仪表盘，不受影响。

### Added / 新增

- **`read_file` 的默认输出预算改为可配置**：此前 2000 行 / 50KB 是编译期常量（`DefaultReadMaxLines` / `DefaultReadMaxBytes`），配置页管不了，想让模型一次多读点只能改代码重来。新增 `AGENTDOCK_READ_MAX_LINES`（默认 2000，1–20,000）与 `AGENTDOCK_READ_MAX_BYTES`（默认 51200 即 50KB，1–4,194,304）两项配置，写进 `agentdock.env` 并接到 Web 控制台「配置」页的「文件读取」分组。`internal/tool/file` 的 `readOutputCaps` 从包级常量改为 `Service` 方法，读取运行时配置：未配置时回退到内置默认值，显式放大 `max_bytes` 仍按既有语义取消行数上限（调用方要完整内容时不被行数悄悄削掉）。行数与字节先到为准的规则不变。`0` 沿用本仓库既有约定表示「未设置」，回退默认值而非报错。

- **`read_file` 增加默认关闭的 rtk 读取压缩**：新增 `AGENTDOCK_RTK_READ_ENABLED`（默认关闭）与 `AGENTDOCK_RTK_READ_LEVEL`（`none`/`minimal`/`aggressive`，默认 `minimal`）两项配置，可在 Web 控制台「配置」页调整。开启后 `read_file` 先按既有预算切片，再把窗口内容交给 `rtk read --level` 过滤：`minimal` 去注释但保留函数体，`aggressive` 只留签名骨架，Markdown/JSON/TXT 实测原样返回。结果附带 `rtk_filtered`/`rtk_level`/`rtk_saved_bytes`，`start_line`/`end_line`/`total_lines` 仍按原文计算。rtk 未安装、超时或报错时保留原文，读取不会因此失败。rtk 二进制定位与 `RTK_DB_PATH` 跟踪库路径收敛到 `internal/rtk`，与 `exec_command` 的命令重写共用同一套规则，节省量合并统计。注意：过滤后的内容不是逐字节原文，不能当作精确补丁源。

- **Web 仪表盘外观改为「跟随系统 / 浅色 / 深色」三档**：主题按钮按 跟随系统 → 浅色 → 深色 循环，存的是用户意图（`agentdock-theme-mode`）而不是当次渲染结果。跟随系统时监听 `prefers-color-scheme` 实时跟随系统深浅色变化，显式选定后系统变化不再覆盖。旧布尔键 `agentdock-theme` 只有渲染结果、没有意图，读到即清除并回到跟随系统，避免用户被历史渲染状态钉死。首屏脚本同步改成按意图解析，无闪烁。新增 `src/lib/theme.ts` 与 7 个 `node:test` 用例。

## [2026-11-18] - Runtime Stability, Performance, Artifact Management & Manual LLM / 运行态稳定性、性能治理、文件发布管理与手动推理桥接

### Added / 新增

- **Web 仪表盘「文件发布」管理与多格式在线预览**（`33ac829`）：新增文件发布页（`Published.tsx` / `ArtifactPreview.tsx`），支持查看有效发布物、复制/打开公网签名链接、延期与撤销，支持从控制面按本机路径（文件或目录 `.tar.gz`）或单文件上传（≤ 20 MiB）主动发布（`POST /internal/runtime/artifacts`），并通过内容流接口（`GET/HEAD /internal/runtime/artifacts/{id}/content`，支持 Range、CSP 与代理直通）提供图片、SVG、Markdown、JSON/JSONL、CSV/TSV 表格、代码/文本、PDF 与音视频在线预览及下载。
- **可开关的渐进式手动 LLM 桥接模式与 Token 估算切换**（`93bbae0`, `f62c1e5`, `3bf00a0`）：新增 `/v1/responses` 与 `/mcp/manual` 手动推理桥接队列、Nexus 远程控制同步、会话上下文缓存纠偏、图片内存预算控制、Codex `additional_tools` 兼容，以及 `AGENTDOCK_USAGE_COUNT_MODE`（`tiktoken` 默认 `cl100k_base` 与 `chars` 按字符数 `/ 4` 切换）与 Web 控制台「手动推理」页和持久化配置项。
- **NexusDock Workers 发行版与协议版本识别**（`b8fda92`）：`nexusbridge`、`agentdock nexus pair|status`、`evolution` 生命周期客户端与 Web 控制台支持解析并持久化 NexusDock Workers 版本标识（`edition=workers`、`protocol_version=2`、`contract_version=0.9.0`），透传 `tool.call` 上游请求头并兼容结构化 `409 LIFECYCLE_REVISION_CONFLICT` 错误。
- **调用追踪按项目分组**（`b8fda92`）：Web 仪表盘调用追踪页左侧新增「按时间 / 按项目」视图切换。按项目视图取每条调用自身的路径信号分组——优先命令工作目录 `command.workdir`，其次文件变更探测到的 `project_root`，因此没有关联任务的自由调用也能进组；组头聚合次数、失败数与平均耗时，同名不同父路径用最短可区分后缀命名，无路径信号的落「未分类」并固定排最后。分组只是展示投影，工具 chips、请求头分组、成功/失败与搜索的筛选语义不变。新增 `src/lib/traceProjects.ts` 与 6 个 `node:test` 用例。

### Changed / 调整

- **全链路请求取消透传与状态码细分**（`33ac829`）：`runtimeapi.Dispatch` 向 `/alerts`、`/overview`、`/tasks`、`/skills` 透传请求 `ctx`；`taskstate.Store` 改用可取消信号量锁并在文件遍历循环内响应取消退出，消除客户端超时重试导致的锁护航堆积；HTTP 层将 `context.Canceled` 映射为 `499 REQUEST_CANCELED`、`context.DeadlineExceeded` 映射为 `504 RUNTIME_API_TIMEOUT`，并抑制对端断连触发的 `broken pipe` 告警刷屏。
- **Web 仪表盘按需轮询**（`33ac829`）：`desktop/web-dashboard/src/App.tsx` 由固定每 10s 全量并发拉取全部接口改为页面可见性感知（后台标签页暂停）+ 在途防重入锁 + 仅拉取顶栏摘要与当前激活页所需接口，切换页面、恢复可见或收到发布物事件时立即补刷。
- **macOS 菜单栏健康检查解耦与去抖**（`33ac829`）：`AppDelegate.refreshStatus()` 增加在途单飞合并并先行发布 `ServiceStatus`（不再串行等待 `/internal/runtime/alerts`）；`ServiceController` 优先探测 `/healthz`（失败时 `300ms` 重试 1 次）以省去健康态 `launchctl print` 子进程，并加入 1 周期瞬时超时去抖防止高负载抖动误报「服务异常」；`RuntimeTrace*` 纯解码线模型收敛至 `ServiceController.swift`。

### Performance / 性能

- **追踪脱敏、Token 采样与仪表盘代理热路径（第一轮）**（`55a90bf`）：`RedactSecrets` / `redactTracePayload` 零分配快路径、大结果 JSON Token 采样外推、Trace 环形缓冲双缓冲滑动复用、`/dashboard/api/*` 代理流式快速脱敏、MCP `tools/call` 单次序列化及 `rg --json` 流式解析。
- **任务索引、Skill 扫描与工具内核热路径（第二轮）**（`33ac829`）：`taskstate.Store` 新增基于 `os.SameFile + Size + ModTime` 的增量快照缓存与零深拷贝 `OverviewCountsContext`；`TraceStore.DiskBytes` 增加目录 `.jsonl` 指纹短缓存；`RuntimeSkills` 合并重复 `Acquire`/`WalkDir` 并按包目录树指纹缓存摘要，`ParseSkillMetadata` 免除 Markdown 正文分配，`~/.agents/skills` 增加逐文件元数据缓存；`SafeTruncateString`、`DiffSections`、`sliceText`、`.gitignore` 目录级匹配缓存、`fd` 可执行路径缓存及 `InputValidator` 归一化参数快路径全面降低分配。

### Fixed / 修复

- 修复 `read_file` 工具 `sliceText` 在 `start_line > end_line` 时触发 `slice bounds out of range` Panic 的问题（`33ac829`）。

### Removed / 移除

- 移除旧版实验性 MyGo 桌面控制台代码，统一收敛至随 Core 分发的 Web 控制台与原生桌面端（`b8fda92`）。

## [2026-11-17] - Web Dashboard / Web 控制台

### Added / 新增

- **只读 Web 仪表盘**（`desktop/web-dashboard/`）：React 19 + Tailwind 4 + Solid Glass 设计系统，六页控制台——概览、实时事件（SSE）、调用追踪、文件变更、任务与告警、能力目录。数据全部来自本机 Runtime API，只读观测。
- **嵌入 Core 分发**：仪表盘 dist 通过 `go:embed` 打进 Core 二进制（`internal/httpx/dashboard.go`），托盘右键菜单新增「打开 Web 仪表盘」，在浏览器打开 `http://127.0.0.1:<port>/dashboard/`。dist 随仓库提交，任何 `go build` 都自带控制台。
- **同形 API 代理**：`/dashboard/api/*` 在生产由 Core、在开发由 Vite 中间件代理到 `/internal/runtime/*`，服务端注入 token；对非 SSE 响应 JSON 递归脱敏（Authorization/Cookie/token 等），静态页带 CSP。
- **配置页**（查看 + 修改 + 一键重启）：`ConfigRuntime`（`internal/app/runtime_config.go`）提供 `GET/POST /internal/runtime/config` 与 `POST /internal/runtime/config/restart`。白名单 13 项可编辑配置，敏感项（token/OAuth/设备身份）不回显不可改；写入用 `envstore` + `atomicfile`（0600，保留未知 key）；重启改为异步触发，先回响应再 kickstart，避免切断 HTTP 连接。
- **调用追踪详情**：左右布局，按工具分类筛选 + 成功/失败 + 搜索；`file_edit` 用结构化 `file_changes` 渲染 unified diff（左右对比/统一视图切换），`.md` 结果可 Markdown 渲染，命令类展示完整命令/工作目录/stdout/stderr。
- **任务详情页**：点击任务卡片进入完整详情，展示目标/步骤/完成条件/事件时间线/摘要 + 关联调用与文件变更（diff 可展开）。
- **文件变更页**：左侧目录树、右侧详情，diff 左右对比 + Markdown 预览。
- **构建链路**：新增 `make dashboard` 与 `packaging/macos/build-dashboard.sh`（已登记脚本治理清单）；`build-local.sh` 与 release workflow 的 macOS job 在编译 Core 前先构建 dashboard；`AGENTS.md` 补充仪表盘与配置 API 契约。

### Changed / 调整

- **控制台外壳**：侧栏改为悬浮玻璃板（220px 宽、12–16px 外距、24px 圆角），顶栏降为 48px 单行工具栏并移除两行路径副标题；移动端侧栏变成带安全区的抽屉，支持 Esc / 遮罩关闭、关闭按钮与触发按钮间移焦。外壳复用 Solid Glass 变量，并加入按钮按下、侧栏滑入、任务页首次进入三处克制动效（`prefers-reduced-motion` 下禁用位移）。
- **任务页按项目分组**：桌面为 220–240px 项目导航 + 右侧列表，移动端改用项目 select；项目按 trim / 路径分隔符 / 尾斜杠归一化，slug 只在唯一对应完整路径时合并，同 basename 的多路径、worktree、review 与子目录保持独立。项目导航显示短名并在悬停时给出完整路径，重复 basename 使用最短可区分父路径后缀，空 project 归“未分类”且排在最后。
- **任务列表与筛选同源**：项目选择、搜索（标题/摘要/目标/原始 project）、状态筛选与计数走同一条派生链路；项目计数基于当前加载集合，选项状态覆盖 active / completed / blocked / pending 与未知原文兜底。四个统计卡改为紧凑分段，卡片展示真实当前步骤或步骤进度（无步骤不伪造百分比），已完成任务默认折叠但计数常驻。全局告警作为可折叠辅助区，明确与项目筛选无归属关联。
- **任务数据契约**：列表一次取 200 条，达到上限时提示“最近 200 条，非全量”；`Task` 类型补齐 `current_step`、`device`、`blocker` 等实际字段，`summary` 按后端 omitempty 语义改为可选；返回详情保留项目、搜索、状态与滚动位置。
- **纯逻辑测试**：新增 `src/lib/taskProjects.ts` 与 15 个 `node:test` 用例，覆盖 slug 歧义路径、同 basename 多路径、worktree/子目录、未分类、选择迁移、状态计数与筛选一致性、搜索字段与 200 条上限判定。
- 仪表盘 dist 通过 `make dashboard` 重新生成并同步到 `internal/httpx/dashboard/dist`，随 `go:embed` 进入 Core。

### Fixed / 修复

- 修复 SSE 事件流中途断开时代理重复写响应头导致 Vite dev server 崩溃的问题。
- 前端请求与代理加超时容错：概览数据用 `Promise.allSettled` 逐接口拉取，个别超时不再让整页卡死；任务详情用列表项兜底。
- 配置写入校验失败返回 400 `CONFIG_INVALID`；敏感 key 修改被拒。

## [2026-11-16] - Token Analytics, Image Previews & Theme Mode / Token 统计、图片预览与外观模式

### Added / 新增

- **Token 用量统计与 5 分钟滚动窗口**（`ce54c4e`, `a709727`）：调用分析增加输入/输出 Token 统计，活跃统计窗口改为 5 分钟滚动，并在 macOS 控制面板展示 Token 用量。
- **调用追踪图片预览**（`ce54c4e`, `a709727`）：支持保存并按需读取工具调用产生的图片 sidecar 预览（磁盘私有 `images/` 目录与内存有界环），macOS 追踪详情支持直接查看图片。
- **外观模式切换**（`c276f0f`）：控制台支持浅色、深色与跟随系统三种外观模式。

### Fixed / 修复

- `file_edit` 提供逐文件增删行数（`insertions`/`deletions`），补齐文件变更统计粒度（`0edb43d`）。
- macOS 菜单栏状态项徽标不再渲染告警数字，保持简洁状态提示（`327979b`）。
- 开发构建身份（`0.0.0-dev`）不再被组件目录兼容区间误拦截（`02890ac`）。

## [2026-10-30] - Observability, Network Capture & macOS Control Panel / 可观测性、网络抓包与 macOS 控制面板

### Added / 新增

- **HTTP 与 Nexus 桥接网络抓包**（`cc64c9a`, `3f5e70a`）：新增内存环形网络抓包存储（支持按状态/来源筛选、详情按需拉取与清空）及 macOS 网络抓包面板与追踪结果卡片。
- **运行时 SSE 事件流、阈值告警与写操作 API**（`07d3d9d`, `f27d6fa`）：新增 `/internal/runtime/events` 实时事件流、错误率/阻塞任务/Trace 磁盘阈值告警、任务状态写操作、公开文件发布撤销/延期、Trace JSON/CSV 导出与清空及 `task_id` 关联。
- **调用追踪增强与代码行数统计**（`9c889af`, `d1dd669`, `5849840`）：记录调用来源 `User-Agent`、`exec_command` 结构化入参/出参及旁路全文副本（`full/`），并在调用分析统计代码增删行数、精简列表摘要体积。
- **`list_dir` 支持 `fd` 引擎**（`a93225b`）：优先调用本机 `fd` 加速目录遍历并统一内核错误分类。
- **macOS 原生控制面板重构与扩展**（`d027eb2`, `f882bfa`, `d16320b`, `f6e2f37`, `f572d1c`, `761f552`, `c1af3bb`, `80d49bf`, `501818b`, `3f5e70a`）：新增能力目录、任务矩阵与一键交接复制、工具调用统计仪表盘、项目级文件变更树与 diff 预览、已发布文件与签名链接管理、全局搜索/分批加载/自动刷新，以及托盘运行状态、相对时间与告警徽标；收敛侧栏导航与页面视觉层级。
- **构建脚本、组件升级与治理文档**（`82fcfe2`, `efd3be6`, `43b80c7`, `cbe7e9b`, `9f4d125`）：新增 `packaging/macos/build-local.sh` 一键构建脚本与构建约束说明、仓库贡献者指南、Token 效率审计，并升级 `cloudflared` 组件至 `2026.10.4`（`#254`, `#255`）。

### Fixed / 修复

- 修复 macOS 控制面板 Trace 开关、插件详情展示、文件编辑历史补全与脚本治理注释变量边界（`c91de86`, `0e05a15`, `2263b8e`）。

## [v1.1.1] - 2026-10-25

### Added / 新增

- **Nexus 独立 WebSocket 入口与自动回退**（`58ebdba`）：支持配置独立 WebSocket 桥接地址并在连接异常时自动回退至主地址。

### Changed / 调整

- **统一 JSON Schema 契约校验**（`0c6f6de`, `#248`）：收敛工具输入/输出校验实现并保持向后兼容边界。
- **`task_create` 独占实时任务卡片**（`d126288`, `#250`）：避免非创建类任务操作重复触发 MCP Apps 实时任务卡片。
- **资源库备份与 CLI 参数精简**（`acf41f6`, `954a9c1`）：简化 Skill/Plugin 备份链路、统一 Skill 根目录语义并简化 CLI 运行目录参数。

### Fixed / 修复

- **Windows 升级后隧道恢复与页面布局**（`9edf8c5`, `d3d0539`, `76971ae`, `#251`, `#252`）：安全恢复升级前运行中的公网隧道、加固运行态恢复重连，并修复 Windows 桌面端页面左对齐与横向滚动。
- **资源库与 Linux 隧道权限**（`8107019`, `d90df96`, `bdb12bc`）：提前拒绝歧义 Skill 包、完整备份 Skill/Plugin 并复用原生恢复校验、修复 Linux `cloudflared` 可执行权限。

## [v1.1.0] - 2026-10-13

### Added / 新增

- **便携式 Skill 与 Plugin 设备间迁移工作流**（`49f0801`, `#230`）：提供带安全校验的跨设备 Skill/Plugin 导出与恢复链路。
- **追踪式自更新下载与 R2 保留期维护**（`a19d133`, `fdc68f0`, `b9dc4c2`, `aa8e4db`, `#228`）：自更新通过可追踪分发入口下载，并基于已存 Release 自动推导与清理过期 R2 资产。

### Performance / 性能

- **并行加载上下文索引**（`6635865`, `#233`）：并行拉取 Workflow 与 Recall 索引以降低 `agentdock_context` 延迟。

### Fixed / 修复

- 安装阶段对 Windows 托盘 shim 短暂文件锁冲突进行重试（`dd79d37`, `#236`）。
- 修复 macOS 预发布版本（RC）升级校验，隐藏窗口标题栏并统一收紧页面顶部间距（`dd493a7`, `2711395`, `#232`, `#234`）。
- 保持 Linux 下 Nexus 配对身份与 Core 服务主目录一致（`63be28a`, `#231`）。

## [v1.0.1] - 2026-10-07

### Fixed / 修复

- 修复 Windows 当前用户 App Runtime 注册与安装器升级状态交接（`2550000`, `80fe2d6`）。

## [v1.0.0] - 2026-10-06

### Added / 新增

- **`cloudflared` R2 镜像托管与组件统一解析**（`243f777`, `d7944e4`, `#218`, `#219`）：通过 R2 托管 `cloudflared` 组件并统一跨平台安装器解析与进度反馈（`#216`）。

### Changed / 调整

- **平台安装器接管桌面更新与 GitHub Release 资产精选**（`c4c4d1b`, `ff1a994`, `6ec94c3`, `#211`）：桌面端更新统一移交平台原生安装器仲裁，版本号由 Git Tag 派生，GitHub Release 精选面向用户的安装包与 `SHA256SUMS.txt`。

### Fixed / 修复

- 统一安装更新健康验证、对齐 macOS Quick Tunnel 生命周期与非交互暂存校验，修复 Windows 停止态主页加载速度、Core 运行状态识别及托盘更新反馈（`eabe7ad`, `f11b9e5`, `048c482`, `039d1ec`, `6635d92`, `96b1d8c`, `33bb388`, `#209`, `#212`–`#215`, `#217`）。

## [v0.9.0 ~ v0.9.2] - 2026-09-24 ~ 2026-10-06

### Added / 新增

- **Plugin Core 体系与主流适配器**（`9071556`, `b20dc72`, `e121e69`, `#130`, `#131`, `#134`）：建立插件内核、事务化生命周期、运行时快照隔离与只读 Runtime API。
- **Remote MCP OAuth 与交互式 MCP Apps 卡片**（`c361052`, `3d4d0af`, `9145981`, `ee163e8`, `#146`, `#152`, `#153`, `#156`）：原生支持远程 MCP Server OAuth 授权，新增 Workspace Context 卡片、`view_image` 图片确认卡片与聊天卡片渲染模式。

### Fixed / 修复

- 收敛 Skill 内容模型与旧布局更新事务迁移、保留完整路由 `description`、对齐本地浏览器启动超时，加固 Windows 冷启动健康预算、旧版迁移进程竞态与临时目录清理、ARM64 `VersionInfo` 构建，并提供 `v0.9.x` 到安装器更新桥接（`#127`–`#129`, `#132`, `#133`, `#135`–`#137`, `#145`, `#147`, `#148`, `#150`, `#151`, `#158`, `#161`, `#162`, `f17cb01`）。

## [v0.8.0 ~ v0.8.3] - 2026-08-27 ~ 2026-09-09

### Added / 新增

- **中央工具公共契约与 MCP Apps 资源中继**（`bdfb0ac`, `5ad5ac3`, `50a6987`, `9b2033d`）：消费 `agentdock-protocol` 中央工具契约，支持 Nexus 桥接 MCP Apps UI 资源中继与紧凑/移动端界面优化。
- **结构化 `agentdock_context` 与原生 Recall 引用**（`014cf40`, `64a2b94`, `6507bf1`）：支持本地与 Nexus 上下文聚合，Recall 搜索优先返回原生文件引用。

## [v0.5.0 ~ v0.7.7] - 2026-07-15 ~ 2026-08-22

### Added / 新增

- **原生 ACP 客户端与桌面端 Coding Agent 预设**（`#10`, `400197c`, `628cc14`）：引入桌面端 ACP 配置与多 Agent 预设。
- **跨平台图形安装、管理员增强核心与内置自更新**（`0bb9fb8`, `d2a0563`, `9e55bb2`, `4132475`）：建立内置自更新机制、macOS 图形安装与 Skill 拆分、Windows 双架构离线安装包与管理员增强模式，以及 Cloudflare Quick Tunnel 临时地址自动刷新。

## [v0.1.0 ~ v0.4.4] - 2026-07-03 ~ 2026-07-14

### Added / 新增

- **核心运行时与跨平台底座**：发布 AgentDock 初始版本，提供本地文件/命令/浏览器/任务 MCP 工具集、Nexus 远程节点配对与桥接、私密笔记接口、Runtime MCP 管理接口（`#3`）、Docker Hub 镜像发布及 Linux（systemd / Alpine OpenRC）轻量二进制安装脚本，采用 Apache-2.0 许可证。
