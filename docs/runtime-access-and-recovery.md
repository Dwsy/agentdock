# 运行时访问与连接恢复

## 无公网的文件上传和分享

- 浏览器可直接上传到本机控制台，不依赖 `AGENTDOCK_SERVER_URL`。上传、预览和下载沿用控制台认证与大小限制。
- Nexus Workers 控制台的「文件中转」允许上传到在线的目标主机。浏览器提供 SHA-256，Worker 每次最多转发 256 KiB，文件不写入 Nexus 存储。Core 对未完成的上传限制并发并自动清理，只有完整且校验通过才保存到本机。\n- 已配对 Nexus Workers 时，可在文件详情显式生成分享链接。Core 只向配对 HTTPS 原点发送有效产物的元数据，不发送文件内容或跟随重定向；Worker 从设备令牌确定节点。访问临时链接时通过现有节点连接读取文件并校验 SHA-256。
- 链接最长 1 小时、不会超过文件保留期。下载只限节点在线且文件仍有效；任何持有链接的人都能下载。旧版 Worker 不支持签名时，文件仍留在本机。

## 命令会话状态等待

`session_observe` 的 `status` 支持可选整数 `wait_seconds`（默认 0，最大 45）。会话先结束就返回最终结果；等待时间先到就返回当前状态和未读输出。取消观察不停止命令，`list` 不等待。

## Windows 控制面板与托盘

控制面板和托盘通过 CLI 读取 Core 与 Tunnel 状态；CLI 优先查询本地控制管道，失败后由独立进程查询系统状态。

- 每次状态命令总预算为 10 秒，其中后台 IPC 查询最多等待 2 秒；调用方提供的更短超时优先。
- Windows 管道连接并行处理，单个客户端只发送部分请求或不读取响应时，不阻塞后续请求。
- 服务端每个控制请求最多处理 30 秒。客户端未指定截止时间时也采用 30 秒预算；连接、读写和响应 flush 均支持取消。
- Core 退出时取消正在进行的管道 I/O，并等待连接处理结束。
- Core 的 `running` / `healthy` 与 NexusDock 的 `nexus_connected` 表示不同状态。远程暂时离线时，本机 Core 仍可能正常提供服务。

### 旧进程退出与新进程启动

- Core 健康时，重复启动保持幂等；不健康时，先停止残留 Core，再启动当前版本并等待健康检查。
- 旧布局沿用清单指定的 Core 入口；generation 布局的状态查询、停止和重启检查同一安装根内当前及旧版 `versions/<版本>/agentdock-core.exe` 的完整路径，避免只看 active pointer 而漏掉旧版本。稳定 shim 不计为 Core，也不作为清理目标。
- 停止过程中持续重新检查这些路径；强制清理后等待路径稳定为空，再返回成功。稳定窗口以新一轮扫描开始时间判断，避免慢扫描的旧空快照漏掉刚重启的进程。不会仅凭进程名终止其他安装目录的程序。
- 保留已验证的 Tunnel supervisor 和更新调用链上的祖先进程；supervisor 可以属于同一安装内的旧 generation，PID 指向其他目录时仍拒绝。
- 终止请求遇到进程同时自行退出时，以已打开句柄确认的退出状态为准；仍存活的权限错误与退出超时继续返回失败。

## Windows 固定域名 Cloudflare Tunnel

固定域名（Named Tunnel）的连接恢复由已有 Tunnel supervisor 统一管理。控制面板、托盘和 CLI 读取同一份本机健康快照，状态查询不会启动、停止或重新配置隧道。

- 每 5 秒检查活动网卡、IP、DNS、接口度量、网关及 IPv4 默认/分流默认路由；网络变化只触发检查，健康连接继续运行。持续变化期间至少等待 3 秒稳定。
- supervisor 为 cloudflared 显式分配回环指标端口，并核对监听 PID。以 `/ready` 的活动连接作为连接证据；历史注册日志和单纯进程存在不代表当前就绪。快照超过 20 秒、所属 supervisor 已退出或子进程路径不匹配时，状态不可用，不报 ready。
- Core `/healthz` 独立判断本地服务健康；连接建立后及每 30 秒检查固定域名 `/healthz`。公网检查失败单独显示，不触发隧道进程重建。检查保持 TLS 验证、拒绝重定向，不发送认证凭据。
- 新进程有 45 秒启动宽限；连续 30 秒无可用连接且网络已稳定后，先结束并等待当前 cloudflared 退出，再启动替代进程。固定域名、Token、配对信息及 Core 均沿用现有配置。
- 重建时重新读取 component、Token 和当前 DNS。从当前活动接口中按 IPv4 接口度量选择优先接口的解析器，通过 cloudflared `--dns-resolver-addrs` 重新查询，避开上一套 VPN 遗留的 Windows 解析缓存。显式 `TUNNEL_DNS_RESOLVER_ADDRS` 配置优先；没有可用解析器时采用系统默认解析。需要企业 NRPT/加密 DNS 等特殊解析策略时，应显式配置适用解析器并验证。
- 协议默认采用 cloudflared `auto`，显式 `TUNNEL_TRANSPORT_PROTOCOL` 配置优先。恢复退避从 5 秒增长至 1 分钟并加入抖动；滚动 5 分钟内最多启动 3 个子进程，超额等待窗口释放。活动连接连续健康 2 分钟后重置预算。网络恢复时如果处于冷却窗口，仍遵守该窗口。
- 主动停止会取消健康请求、子进程和重试等待；同一安装目录继续由原有 mutex 保证单个 supervisor。退出时清除健康快照，后台不会在停止后自行恢复。

状态包括 `connecting`、`connected`、`reconnecting`、`waiting_network`、`origin_unhealthy`、`public_unreachable`、`stopped` 和 `unknown`。CLI 保留 `running`、`ready`、`public_url`，增量返回 `connection_state`、`ready_connections`、`origin_healthy`、`public_checked`、`public_reachable`、`recovery_count`、`recovery_reason`。`ready` 要求当前 cloudflared 有连接且本地 Core 健康；公网验证结果独立返回。

该恢复机制适用于 Windows 固定域名模式。Quick Tunnel 和 Unix 平台继续采用各自现有生命周期。网络中断时正在执行的请求可能失败，恢复机制不会重放有副作用的请求。

## NexusDock 连接

- Web 仪表盘保存配对凭据后，运行中的 Core 会加载该身份并建立连接。界面在握手成功后刷新为「已连接」。
- WebSocket 升级成功后，等待 `node.ready` 的预算为 15 秒；超时进入现有回退与重试流程。
- 连接建立后每 30 秒发送标准 WebSocket Ping；收到 Pong 或业务消息会刷新 90 秒读取期限。对端失去响应后关闭旧连接并自动重连。
- 业务心跳继续遵循服务端提供的间隔；自托管服务需要正常处理标准 WebSocket Ping/Pong。
- 重试沿用指数退避与随机抖动；连接稳定运行 30 秒后，下次重试从 1 秒退避开始。
- 工具调用在接收循环中先注册取消句柄，再交给执行协程，确保紧随调用到达的取消消息生效。

## HTTP Runtime API

所有 `/internal/runtime/` 管理接口与 `/context` 能力上下文接口统一受以下边界保护：

- 未启用 Bearer/OAuth 认证时：禁止在配置公网地址（`AGENTDOCK_SERVER_URL`）时放行无凭证请求，且仅允许本机直连——对端和 `Host` 必须是回环地址，不允许代理转发特征、跨站请求（`Sec-Fetch-Site: cross-site`）或非同源 `Origin`。如果服务在配置了 `AGENTDOCK_SERVER_URL` 且未配置 `AGENTDOCK_AUTH_TOKEN` 与 OAuth 的状态下启动，服务端会输出显式安全告警并阻断所有无凭证 Runtime API 与 `/context` 请求。
- 启用 Bearer/OAuth 认证后：未配置公网地址时对本机回环连接仍强制回环 `Host`（防御 DNS rebinding）；浏览器请求携带 `Origin` 或 `Sec-Fetch-Site` 时必须满足同源校验。
- 携带 JSON 请求体的 `POST` 管理接口要求 `Content-Type: application/json`。范围包括插件管理、MCP 管理和 OAuth 回调、evolve、资源库、配置更新、手动推理取消和开关、远程令牌轮换、Nexus 配对、隧道配置、任务写操作和发布物延期。媒体类型不匹配时返回 `415 Unsupported Media Type`。

远程或反向代理访问需要启用并通过 Bearer/OAuth 认证。原生本机客户端可以不发送 Origin。

### Web 控制台远程登录

`/dashboard/*` 另有一条与控制台绑定的凭据路径，不改变上面的 runtime API 边界：

- 启用 `AGENTDOCK_REMOTE_AUTH_ENABLED` 后，浏览器在 `/dashboard/login` 用口令换 `agentdock_session` Cookie（`Secure`/`SameSite=Strict`/`Path=/dashboard`/host-only，HMAC-SHA256 签名，默认 12 小时）。
- 会话只在 `/dashboard` 路径生效；代理层校验通过后把请求改写成回环形态（`Host→127.0.0.1`，丢弃 Origin/Cookie/转发头）再注入 `Bearer AGENTDOCK_AUTH_TOKEN`，因此 `runtime_api.go` 的回环约束、DNS rebinding 防御与 JSON Content-Type 强制全部原样生效。
- 会话 Cookie 直接打到 `/internal/runtime/*` 无效；会话对 `/internal/runtime/remote*` 与 `/internal/runtime/config/restart` 的写请求返回 403 `SESSION_SCOPE_DENIED`。
- 未启用时行为与之前完全一致（仅本机直连）。完整设计、配置与部署验证见 `docs/dashboard-remote-access-login.md`。

### Web 配置插件与 MCP 服务器

- 「配置 → 插件」通过 `/dashboard/api/plugins` 列出和管理插件。安装或更新前先审核 Core 工作区内的目录或 ZIP，确认后提交审核收据。候选内容改变时需要重新审核。卸载时可选择保留或清除插件数据与 MCP 环境变量。
- 「配置 → MCP 服务器」通过 `/dashboard/api/mcp` 新增或编辑独立的 Streamable HTTP / stdio 服务器。保存时保留服务器的启用状态和隔离环境变量。更换 HTTP 端点后需重新授权。插件提供的 MCP 服务器由其插件启停和卸载。
- 两组操作沿用控制台登录和同源校验。MCP 环境变量的值只在写入时提交。MCP 管理请求和响应正文不进入网络抓包，仍可查询状态和字节数。

### MCP 工具 Profile

配置页通过 `/dashboard/api/config/tool-profiles` 读写当前选择，Core 接口为 `GET /internal/runtime/config/tool-profiles` 和 `POST /internal/runtime/config/tool-profiles`。两条路径沿用配置 API 的鉴权、Host 和 Origin 检查，POST 使用 `application/json`。

- GET 与成功的 POST 均返回 `ok`、`active_profile`、`profiles` 和 `tools`。`profiles` 以 `default` 开头，其余按名称排序。`active_profile` 为空字符串时，当前是未保存为具名 Profile 的自定义选择。
- `tools` 列出 ToolSpec 注册表中的全部工具，每项含 `name`、`title`、`available` 和 `enabled`。原配置决定 `available`，Profile 决定 `enabled`。两者均为 `true` 时工具才对 MCP 客户端公开。第三方上游服务器及其工具继续由 MCP Server 管理。
- `{"action":"toggle","name":"bash","enabled":false}` 立即应用。选择改变后，当前组合成为自定义状态。内容相同的请求保留当前 Profile，已保存的快照也会保留。
- `{"action":"save","name":"只读"}` 将当前选择保存为具名快照并激活。覆盖同名快照须加 `"replace":true`。`{"action":"activate","name":"default"}` 可恢复由原配置决定的工具可用性，传入已保存的名称可切换到对应快照。

状态独立保存在 `AGENTDOCK_HOME/tool-profiles.json`。缺少文件时使用 `default`，后续新增工具会自动进入默认选择。具名快照和自定义组合记录明确的已选工具集合，允许空集合。启动时发现无效状态会报错。运行中发现文件无效时，管理接口返回错误，工具调用沿用当前进程最后读到的有效选择。

切换即时更新 Core 的状态、MCP HTTP 和 stdio 列表，并拦截后续工具调用（含旧命令别名和 `run_code` 子调用）。客户端重新请求 `tools/list` 即可读取最新结果。执行中的工具继续运行。Nexus 远端目录在下一次 `node.hello` 握手时刷新，Core 对新调用即时执行禁用检查。

### 调用追踪读取

调用追踪默认以 `disk` 模式追加写入 `AGENTDOCK_HOME/traces/`，历史条数不限，已有 JSONL 和旁路文件直接读取。`AGENTDOCK_TRACE_RETENTION_DAYS=0` 表示永久保留，显式配置 1–30 天时会按天清理。`memory` 只保留当前进程的记录，默认不限条数，可通过 `AGENTDOCK_TRACE_MAX_RECORDS` 设置内存上限。`off` 停止采集追踪正文，调用量分析仍会记录元数据。旧安装若已写入 `off`、`memory` 或正数保留天数，升级继续使用已有设置。

列表单次最多返回 500 条。用 `before_id=0` 取得第一批，`has_more` 为 true 时，将本页最后一条记录的 `id` 作为下一次的 `before_id`。`GET /internal/runtime/traces/export?format=json|csv` 默认导出全部匹配的追踪记录，可用 `limit` 显式缩小范围。导出内容沿用追踪预览格式，较长正文通过单条详情的全文旁路读取。

`/internal/runtime/traces` 默认返回完整预览，`view=summary` 只返回列表摘要：去掉 `arguments`/`result` 与命令正文，只留命令摘要、退出状态与字节数。控制面板列表必须走摘要视图，选中记录后再用 `/internal/runtime/traces/detail?id=<id>` 回读单条完整记录（记录已清理或找不到时返回 404 `TRACE_NOT_FOUND`）。预览被截断的记录另有旁路全文副本（脱敏后单侧上限 256 KiB，存于 `<trace root>/full/`），用 `?full=1` 按需回读；副本缺失时 `full_available=false`，UI 降级为预览。

`bash`、`session_observe`、`session_act` 额外写入结构化的 `command` 字段（命令、cwd、运行时、超时、stdout/stderr、退出码）。所有正文在写入保留窗口前统一截断：通用 `arguments`/`result` 与命令/stdout/stderr 均为单侧 8 KiB，超过时追加 `…(truncated)` 并置位 `truncated`（结构化字段另有 `*_preview_truncated`）。脱敏正则只扫描保留窗口两倍的文本，避免 MB 级命令输出把工具返回路径拖慢到几十毫秒。

`file_edit` 在预览截断前计算增删行数，批量 patch 在 `affected_files[]` 内提供逐文件计数，move 合并源和目标。追踪摘要保留这些计数，Web 调用列表按条汇总。旧记录缺少计数时，已保存的计数可能只覆盖可见分节。

磁盘追踪从原始编辑调用保留统一格式的 diff。预览被截断时，`?full=1` 可返回脱敏后的 `full.file_diff`，超过 256 KiB 时带 `full.file_diff_truncated`。Web 调用详情与文件变更详情会自动请求该副本，并按选中文件展示分节。内存模式与没有可恢复全文的旧记录继续显示可用片段。

### 调用量与数据量

`/internal/runtime/analytics/calls` 按完成时刻查询调用，支持 `5m`、`1h`、`24h`、`7d`、`30d` 和 `all`。分析历史独立于正文追踪持久化，支持过滤、时间桶和明细分页。`input_bytes`、`output_bytes` 度量工具入参和结果序列化后的 JSON 字节数。输入与输出 Token 仍采用配置的估算方式。旧版本已经写入的累计统计继续可用，调用分析可查询范围由实际留存的明细决定。

## 隐私脱敏（本机可逆假名化）

轻量开关走 Web 控制台的「隐私脱敏」页（`/internal/runtime/privacy`），改动即时生效。要在 Core 启动时就带隐私服务、或用 `agentdock.env` 固定默认值，设置：

```dotenv
AGENTDOCK_MANUAL_LLM_ENABLED=true
AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED=true
AGENTDOCK_MANUAL_LLM_PRIVACY_MODEL_DIR=   # 可选，绝对路径覆盖模型目录
```

控制台可配置：总开关、检测类别（密钥/密码、邮箱、手机号、证件与账号、银行卡、姓名、住址等分组开关）、从不脱敏词、置信度阈值（0.5–1.0，默认 0.8）、按 MCP 服务器跳过脱敏、模型目录。另有密钥轮换、最近脱敏记录与清除、手动脱敏/还原试算。占位符是 `{{AD_PRIVATE_<6 位 base62>}}` 的短标记，恢复靠本机加密会话映射。脱敏记录台账（明文 JSONL）只存类别计数与占位符 body，不含原文；控制台展示的「原文」是在读取时从加密会话映射按占位符查出来的，查不到时降级为「—」。手动脱敏结果与记录列表的占位符旁都有「加入白名单」按钮，点击把该原文写进从不脱敏词。设置保存在 `$AGENTDOCK_HOME/manual-llm-privacy/settings.json`，每个请求重新读取。

检测分两层，和 Magpie 一致：先用 Magpie 的正则规则（`internal/redact` 原样移植，MIT）认出邮箱、手机号、证件号、银行卡、密钥这类有确定形状的值；再由本机小模型补规则认不出的。规则层不依赖模型，所以模型没装好时手机号、邮箱照样会被遮——只有开关打开而两层都跑不起来时，请求才失败关闭。

AgentDock 使用本机 CPU 推理，对置信度达到 0.8 的敏感文本进行替换。模型是 Magpie 固定的 QuantumNous `astrlink-guard` 上游版本 `7216b6a3b897ef903d4b1ba367ae6fb95b0fa5e4`，加载时校验 `tokenizer.json`、`model_int8.onnx`、`model_int8.onnx_data` 的 SHA-256，从校验后的副本加载，不会切换成别的模型。

模型的来源按以下顺序确定，与 Magpie 的查找规则一致：

1. 控制台的「模型目录」或 `AGENTDOCK_MANUAL_LLM_PRIVACY_MODEL_DIR`（绝对路径）；
2. Magpie 的缓存 `~/.cache/magpie/astrlink-guard/7216b6a3b897`（它遵循 Magpie 自己的规则：可移植安装用 `<portable>/cache`，设了绝对的 `XDG_CACHE_HOME` 用它）——**在 Magpie 里下载过就直接复用，不再下一份**；
3. 都没有时，控制台的「下载模型」把三份文件下到 AgentDock 自己的缓存 `~/.cache/agentdock/astrlink-guard/`，不写 Magpie 的目录。

下载在 Core 里后台跑，控制台显示已下载字节与总数、可随时取消；每一份都按大小和 SHA-256 校验，先写临时文件、校验通过才改名，失败不会留下半份权重。已完整的文件不重下，所以中断后再点一次是续传。

- `POST /v1/responses` 在请求进入队列前对正文、指令、工具结果、工具描述及 JSON 架构字符串值做本机检测和替换。`llm_wait` 的认领、历史与提示词读取都使用替换后的内容，适用于 `/mcp/manual` 和 Nexus 的 manual 工具桥接。工具名、调用 ID、JSON 属性名等协议字段仍按原样传递，请勿在这些字段内放入敏感值。图片会被拒绝。
- 响应端将同一会话中完整匹配的占位符恢复为原文。文本和推理占位符可以跨多个流式事件。工具参数及 JSON 输出保留 JSON 转义。该端点只支持 SSE。工具边界另有四条脱敏链路，见下文各条（`/v1/responses`、出站 MCP 调用、NexusBridge、`/mcp` 服务端）。
- Core 使用 `previous_response_id` 或客户端提供的 conversation、prompt-cache/thread 路由识别会话。没有任何会话线索的请求开始新会话。`/v1/responses` 使用实例级访问控制。启用认证时接受实例的 Bearer token 或 OAuth 授权，关闭认证时仅接受本机回环直连。会话路由没有绑定到客户端或凭证。任何具有该端点访问权限的调用方，只要知道有效的路由标识，就可续用对应会话。如果响应方返回该会话的占位符，该调用方会收到还原后的原文。
- `$AGENTDOCK_HOME/manual-llm-privacy` 以 AES-256-GCM 保存原文映射和会话 HMAC 密钥，密文与会话文件的相对路径绑定。Core 在首次使用时通过跨进程锁创建独立的本地主密钥 `master.key`，文件权限为 `0600`，Windows 使用私有 ACL。主密钥在重启后复用。路由索引单独保存，只包含标识符关联。完整对话历史继续由原有的内存缓存管理。
- 全局只有一把 HMAC 密钥，所有会话与外发 MCP 调用共用，自创建起固定 30 天，过期后在首次成功处理请求时轮换（对齐 Magpie 的单 `redact.key`）。轮换不删除旧密钥：密钥环最多保留 13 把（约 13 个月），旧占位符仍可还原，已见过的值沿用已有占位符。占位符形如 `{{AD_PRIVATE_<6 位 base62>}}`：6 位取自 HMAC 摘要（数字 + 小写 + 大写，大小写敏感），不嵌 key id，恢复只靠本机加密会话映射。旧的长 hex 占位符不再识别。原文映射仍按会话隔离，各自加密保存。
- 出站 MCP 工具调用（`internal/mcp/client.Manager.Call`）在隐私开启且该服务器未跳过时，对 arguments 的每个字符串值做同一套脱敏，返回结果（含 `structuredContent`）里的占位符再还原；工具名、服务器名、JSON 键不脱敏。检测失败时整次调用以 `MCP_PRIVACY_FAILED` 失败，不会把原文发给远端。`/mcp/manual` 桥接与 `/v1/responses` 共用同一条链路，无需单独处理。
- NexusBridge 工具边界（`internal/nexusbridge.Client.invoke`）保护的是相反方向：本地工具的结果要经 WebSocket 回传远端控制台，`read_file`/`bash`/`search_text` 等输出可能带密钥或个人信息。隐私开启时，下发的普通工具调用先用本工具的加密映射还原参数里的占位符（否则占位符会被当成真实路径），执行后把结果（及失败时的错误消息、`details`）里的字符串值脱敏再写回；工具名和 JSON 键不脱敏。每个工具用独立会话映射（`nexus-<工具名哈希>`），跨工具不串用，重启后照旧。遮蔽失败的调用以 `NEXUS_PRIVACY_FAILED` 返回，不会把未受保护的结果或错误发到控制台。手动桥接工具 `llm_wait`/`llm_submit` 本就在隐私链路上，不重复处理；显式 Runtime 请求等其他 operation 也不在此列。
- `/mcp` 服务端边界（`internal/mcp.Server.callTool`）保护的是 AgentDock 作为 MCP 服务器这一侧，方向和 NexusBridge 相同——本地工具的结果要交给连上的 MCP 客户端。隐私开启时，入站先还原参数里的占位符（客户端常把上一轮 `read_file`/`run_code` 结果里的占位符抄进 `file_edit` 的 `content`、`bash` 的 `cmd`，不还原则占位符会被当成真实内容写进文件），执行后再遮蔽结果里的字符串值，失败调用的 `error` 消息与 `ToolError.Details` 同样处理；工具名和 JSON 键不脱敏。遮蔽/还原只挂在 `callTool`，不放进 `runtime.Call`：`run_code` 内部的嵌套工具调用必须看到明文，「读 → 算 → 写」的组合语义才能成立，只有整条脚本返回给客户端时才是出站边界。`/mcp` 是无状态的（`Stateless: true`，没有 `Mcp-Session-Id`），会话映射按工具名派生：遮蔽仍按工具落一份映射（`mcp-server-<工具名哈希>`，与 Nexus 的 `nexus-<工具名哈希>`、出站参数保护器的 `mcp-<服务器+工具哈希>` 都不互通），还原则在本边界前缀范围内跨工具查表，这样 `read_file` 的占位符才能还原进紧随其后的 `file_edit`。遮蔽失败时语义与 NexusBridge 有意不同：普通工具降级成不含原文的 `PRIVACY_MASK_FAILED` 结果，会话继续可用（这是可能被整条工具链反复调用的无状态边界，一次失败就打断整轮代价过大）；`run_code` 例外地失败关闭，返回 `MCP_PRIVACY_FAILED`，因为它的 `result` 是完整脚本返回值，降级等于整份结果丢失。两种都不产生 JSON-RPC 协议错误。`run_code` 的 `code` 是 JS 源码，占位符照常还原，但还原失败不会报错——保留占位符让脚本自然抛异常，比中断调用好。
- 本功能属于可逆假名化。`/v1/responses` 在隐私模式下跳过 HTTP 正文抓包。模型可能漏检，响应方也可能根据上下文推断原值。模型不可用、检测失败、本地主密钥不可用或无效、映射密文校验或读写失败时，Core 返回 `503 privacy_unavailable`（出站 MCP 调用、NexusBridge、`/mcp` 服务端为 `MCP_PRIVACY_FAILED`/`NEXUS_PRIVACY_FAILED`/`PRIVACY_MASK_FAILED`，其中 `run_code` 一律失败关闭），请求不会交给响应方。控制台记录、手动试算与设置接口都不返回原文；能同时读取本地主密钥和密文的进程仍在信任边界内。

## 动态 MCP 连接与授权

- MCP Streamable HTTP 仅允许同一协议、主机和端口的重定向，最多 10 次；跨源地址或 HTTPS 降级返回连接错误，避免配置的静态头、环境变量头和 OAuth 凭据随重定向泄漏。需要迁移服务地址时直接更新服务器配置。
- 工具列表包含 `null` 等导致 SDK 解码异常的定义时，返回 `MCP_INVALID_RESPONSE`；授权完成后的后台发现同样受此边界保护。
- 工具调用返回 `MCP_CONNECTION_FAILED` 时先清掉客户端和工具缓存并放开服务器锁，再关闭会话。会话终止的 HTTP DELETE 使用独立的 5 秒超时；关闭失败或超时不会把失效连接留在缓存里，也不会挡住下一次重连。当前调用不会自动重放，调用方应先确认有副作用的操作是否已执行。
- 工具业务错误、请求超时以及保留逻辑连接的 `MCP_TRANSPORT_REJECTED` 不清理会话。
- 清除 OAuth 授权会撤销同一存储键对应的流程和 TokenSource。清除前已开始的准备、换码或刷新不能重新写入或返回旧授权；新授权提交后，旧 TokenSource 同样失效。网络请求在管理锁外执行，保存与清除在锁内串行完成。

## 命令初始输入

`bash` 的初始 `stdin` 在后台按顺序写入，不阻塞 `async` 返回、`auto` 的前台等待预算或请求取消后返回会话。后续会话写入排在初始输入之后；非 TTY 模式在初始输入写完后关闭标准输入，让子进程可以读到 EOF。

后台命令仍受 `timeout_ms` 与会话终止操作控制，单次请求结束不会终止它。输入写入失败会停止该进程，并通过前台错误或后续会话的 `command_error` 保留原因。

## 桌面配置编辑与配对

macOS 后台状态刷新保留当前页面尚未保存的连接、能力和高级连接输入；页面首次载入时读取配置，保存成功后更新相应表单。保存失败时保留输入及错误信息。

Windows 配对和设备身份读取使用安装清单的 `agentdock_home`，与 Core 使用同一数据目录。旧清单未指定该字段时，使用 `AGENTDOCK_HOME` 环境变量，再回退到用户目录下的 `.agentdock`。

自定义编程助手的显示名称支持中文；两端自动生成符合运行时要求的 ASCII Profile ID，限制在 64 字符内，并处理重名。Windows 页面内容随窗口宽度收缩；活动页刷新及展开更多记录时，保留现有调用的详情展开状态。

## 安装回滚与目录发布

Windows 安装器在旧版迁移、任务变更或停止旧进程之前，通过原生 Tunnel 状态接口记录隧道运行状态。读取失败且尚未修改安装状态时直接中止，不停止原 Core/Tunnel。Core 提交成功后恢复升级前运行中的隧道；安装回滚时，在源版本恢复后重新启动原隧道。恢复仍由原生 Tunnel CLI 执行，Setup 使用既有的独立进程启动器。原本停止的隧道保持停止，显式传入的 Tunnel 配置优先。隧道恢复失败会报告 `tunnel-resume-deferred` 警告，不回滚已经健康提交的 Core，也不把已成功的 Core 回滚标记为外部回滚失败；可在高级连接设置中重试。

Unix 同版本安装或修复在改写版本目录前保存快照，失败后恢复原目录；本次新建的版本目录在失败后移除。

发布目录归档保留符号链接的目标路径，不跟随目录链接复制其指向的文件。文本搜索支持单个文件路径，连字符开头的查询始终作为搜索文本传递。

## 文件补丁回滚

恢复原文件备份时使用原子的“不覆盖已有目标”操作。恢复窗口内其他进程重建目标文件时，返回冲突并保留该文件与原始备份；错误信息包含备份路径，供核对后人工恢复。

## 回归验证

```sh
go test ./...
go test -race ./...
```

`go test ./internal/installer ./internal/publicartifacts ./internal/tool/file ./internal/tool/command ./internal/tool/command/session` 覆盖同版本回滚、目录符号链接、单文件与连字符查询、初始输入阻塞时的会话返回和取消，以及输入顺序、EOF 和错误保留。

Windows 使用 `powershell -NoProfile -File scripts/test/test-install-windows.ps1` 验证安装脚本及隧道状态捕获、Setup 恢复调用、显式配置优先和恢复失败告警。`scripts/test/test-windows-named-tunnel-lifecycle.ps1` 使用独立目录、端口和模拟 cloudflared，验证停止状态保持、修复及升级自动恢复、安装失败回滚恢复和凭据不变；另外故障注入验证状态读取失败不改变原进程 PID，以及 Tunnel 回滚恢复失败不污染安装事务、后续修复仍可执行。测试不在安装后手动重启隧道。

在 Windows 原生环境执行 `go test ./internal/desktopcontrol ./internal/desktopruntime ./internal/nexusbridge`，覆盖半条请求、未读取响应、等待响应期间取消、状态查询回退、握手无响应、失效连接自动重连，以及正常空闲连接保持在线。

`go test ./internal/desktopruntime -run TestCoreRecovery` 使用真实 Windows 测试进程验证：旧 generation 占用端口、清理后新 generation 接管端口、启动前清理不健康旧 Core、保留健康 Core、旧版 supervisor 识别、进程退出竞态，以及其他安装与源版本 updater 不被误杀。

`go test ./internal/desktopruntime -run 'TestNamedTunnel|TestTunnelReady|TestTunnelHealth|TestTunnelRecovery|TestTunnelNetwork|TestTunnelMetrics|TestTunnelStatus'` 覆盖固定域名隧道的持续断线恢复、替代进程启动前回收旧进程、DNS 刷新与显式覆盖、健康连接保留、退避限流、主动停止取消、指标端口归属，以及过期或不同 supervisor 的快照拒绝。

`go test ./internal/mcp/client ./internal/mcp/oauthclient ./internal/tool/file` 覆盖跨源凭据保护、后台发现畸形工具、失效会话恢复、授权清除与准备/换码/刷新竞态，以及回滚恢复窗口的并发文件冲突。

这些自动化测试使用隔离的临时目录和模拟服务，不等同于真实网络上的多日运行、睡眠唤醒或安装包升级验收。

### Bash 工具的 profile（macOS / Linux）

普通主机 `bash` 仍以非登录、非交互的 `bash -c` 执行，不自动加载宿主的 `~/.bash_profile`、`~/.bashrc` 或 `~/.zshrc`。默认在常见 Android SDK 安装位置发现可执行的 `adb` 后，把 `platform-tools` 追加到默认 PATH，不抢占已有 CLI；请求显式传入 PATH 或配置 PATH 映射时，跳过此补充。

要加载自己的 profile，在 Core 的 `agentdock.env` 配置 `AGENTDOCK_BASH_PROFILE=/absolute/path/to/agentdock-bash-profile.sh` 后重启 Core。用只由你控制、非交互、无输出的文件，不要指向项目里的脚本；每次普通 Bash 调用都会读取它。文件不可读时调用明确失败；删除配置并重启可回退。通过 `skill_ref` 绑定的命令、非 Bash 解释器和 Windows/WSL 不加载此 profile。若需要让管道中任一命令失败即反映到退出码，可在专用 profile 或单条命令中写 `set -o pipefail`；默认不改变现有管道行为。
