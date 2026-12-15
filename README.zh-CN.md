<p align="center"><img src="packaging/assets/agentdock.png" alt="AgentDock" width="96"></p>

# AgentDock

[English](README.md) · [简体中文](README.zh-CN.md)

**让 AI 在你的电脑上做事，也让你看得见它到底做了什么。**

AgentDock 是运行在电脑或服务器上的 MCP 服务。支持 MCP 的客户端可以在项目实际所在的机器上查文件、跑命令、继续任务。调用记录、任务进度、文件变更都能在本机控制台查看，不必让模型再转述一遍。

## 本机跑起来

Go 版本以 [go.mod](go.mod) 为准；构建控制台还需要 Node.js 和 pnpm。

```sh
git clone https://github.com/Dwsy/agentdock.git
cd agentdock
make dashboard
make run
```

- **控制台：** [http://127.0.0.1:8765/dashboard/](http://127.0.0.1:8765/dashboard/)
- **MCP 地址：** `http://127.0.0.1:8765/mcp`（Streamable HTTP）。在客户端的 MCP 设置中添加该地址；如果服务配置了 Bearer Token，同时填入凭据。
- **构建：** `make build` 输出 `bin/agentdock`。macOS 可用 `packaging/macos/build-local.sh --build-only` 只打包、不安装。

需要安装包请先看[本仓库的 Releases](https://github.com/Dwsy/agentdock/releases)。没有对应版本时，可以从源码构建，或参考[上游安装指南](https://docs.nexusdock.co/agentdock/)；上游安装包不一定与本仓库一致。

## 适合哪些任务

| 场景 | 怎么用 |
| --- | --- |
| 阅读和修改现有项目 | 在配置允许的范围内搜索、读取、编辑文件，并在项目所在机器运行命令。 |
| 查看还在跑的命令 | 查看会话状态和命令输出，不用重复执行。 |
| 中断后继续，或交接给别人 | 用任务步骤、检查点与调用记录保存进展，核对实际改动。 |
| 从一处管理多台机器 | 各主机运行 AgentDock；客户端可达时直接连接，也可配对到 NexusDock。 |

## 远程访问与安全

控制台默认只供本机访问。跨机器访问 MCP 时，使用带鉴权的 HTTPS，或使用受限内网并保留鉴权。Shell 命令继承 AgentDock 服务用户的系统权限；需要隔离时用独立用户或容器。即使开了脱敏，也不要公开原始调用记录。

- [运行时访问与恢复](docs/runtime-access-and-recovery.md)
- [控制台远程访问](docs/dashboard-remote-access-login.md)
- [发布与分发](docs/release-distribution.md)

## 来源与许可证

本项目源自 [uvwt/agentdock](https://github.com/uvwt/agentdock)，沿用 [Apache 2.0 许可证](LICENSE)。
