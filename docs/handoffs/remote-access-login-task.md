# 任务：为 AgentDock 设计并实现「远程访问登录」能力

> 归档说明：本文是交给编码代理的原始任务交底，2026-12-04 由仓库根目录收入 `docs/handoffs/`。
> 任务已落地，正式产出见 [Web 控制台远程访问登录](../issues/跨平台UI/20261120-Web%20控制台远程访问登录：口令换会话 Cookie，替代 SSH 隧道.md)
> 与 [Web 控制台远程访问登录（设计说明）](../dashboard-remote-access-login.md)。
> 下文保留交底原文，不再维护。

## 背景

AgentDock 的 Web 控制台（dashboard）目前只能用 SSH 隧道从本机访问：

```
Mac localhost:18865 --SSH--> 115 服务器 127.0.0.1:8765/dashboard
```

原因（已从源码确认，`internal/httpx/runtime_analytics_access.go` 和 `dashboard.go`）：

1. `/dashboard/api/*` 代理要求 `isDirectLoopbackRequest(r)`：
   - `r.RemoteAddr` 必须是 127.0.0.1/::1
   - `Host` 必须是 localhost/回环 IP（`loopbackRequestHost`）
   - 不能带任何 `X-Forwarded-*` / 代理头（`hasRuntimeProxyHeaders`）
   - Origin 必须同源、非 cross-site
2. dashboard API 还需要 `cfg.AuthToken != ""`，否则 503。
3. 静态页 `/dashboard/` 本身没有鉴权（go:embed，纯静态），但数据 API 走上面那套。

所以 cloudflared / frp / nginx 反代**行不通**：会带代理头 + 非回环 Host，被 403。
现在靠 SSH 隧道绕过——能访问，但要在每台客户端建隧道，不叫"远程访问登录"。

## 目标

设计并实现一套**正规的远程访问登录机制**：用户在浏览器打开一个公网地址，用一个登录凭证（用户名/密码 或 token）登录后，能安全地访问 AgentDock 远程控制台，且 dashboard 的 API 能正常返回数据（不再依赖 SSH 隧道 / loopback 限制）。

## 约束与要求

- 项目是 Go（fork 的 uvwt/agentdock），已有成熟的认证组件：`internal/auth`（Bearer / OAuthStore / session 相关）、`internal/config`（大量 AGENTDOCK_* 环境变量 + ValidateAuth）、`internal/httpx`（mcp/oauth/runtime/dashboard 路由）。优先复用，不要另起炉灶。
- 安全性是第一位的：这是能执行本机命令的 AgentDock，远程暴露必须默认拒绝、显式开启，禁止无认证暴露到非回环地址（项目已有 `warnIfUnauthenticatedPublicExposure` 类似机制，注意沿用）。
- 要兼容现有 dashboard 前端的调用方式（它请求 `/dashboard/api/*`，期望注入 Bearer），尽量不改前端。
- 需要可配置：开关、监听地址、登录凭证/token 来源、会话有效期等，走 `AGENTDOCK_*` 环境变量或 `--env-file`。
- 要有测试（Go test），覆盖：未开启时行为、认证失败、认证成功后能访问受保护 API、loopback/代理头边界不被绕过。
- 不要破坏现有 loopback 本地访问和 MCP OAuth 流程。

## 交付物

1. 一份简短设计说明：方案选型（为什么这样改）、改动文件清单、配置方法、安全边界、使用步骤。
2. 实现代码 + 测试。
3. 明确告诉我：改完后如何在 115 服务器上配置和验证（这台服务器跑着 systemd 服务 agentdock.service，二进制在 /opt/agentdock/agentdock，工作目录 /var/lib/agentdock）。

## 边界

- 你只需要在本仓库 `/Users/dengwenyu/Dev/AI/agentdock` 里改代码、写测试、写设计说明文档。
- 不要真正部署到 115、不要碰线上 NexusDock、不要改 nexusdock-workers 项目。
- 不要 git commit。
- 遇到需要取舍的地方（比如用 Bearer token 还是完整登录页），在文档里说清楚利弊，选一个能落地的默认方案先实现。

先把你的方案讲清楚再动手写代码。
