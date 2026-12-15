<p align="center"><img src="packaging/assets/agentdock.png" alt="AgentDock" width="96"></p>

# AgentDock

[English](README.md) · [简体中文](README.zh-CN.md)

**Run AI-assisted work on your own machines, and see what actually happened.**

AgentDock is an MCP service that runs on your computer or server. An MCP client can use it to inspect a repository, run a command, or resume a task where the files and tools already live. The local dashboard shows tool calls, task progress, and file changes so you can review the result without asking the model to retell it.

## Start locally

Use Go as specified in [go.mod](go.mod), plus Node.js and pnpm for the dashboard.

```sh
git clone https://github.com/Dwsy/agentdock.git
cd agentdock
make dashboard
make run
```

- **Dashboard:** [http://127.0.0.1:8765/dashboard/](http://127.0.0.1:8765/dashboard/)
- **MCP endpoint:** `http://127.0.0.1:8765/mcp` (Streamable HTTP). Add it in your client's MCP settings; supply a Bearer token when configured.
- **Build a binary:** `make build` writes `bin/agentdock`. On macOS, `packaging/macos/build-local.sh --build-only` builds the app without installing it.

For a packaged install, see [this repository’s releases](https://github.com/Dwsy/agentdock/releases). If no suitable build is published, build from source or consult the [upstream install guide](https://docs.nexusdock.co/agentdock/). Upstream packages may differ from this repository.

## What you can do

| Need | Use AgentDock to |
| --- | --- |
| Work on an existing checkout | Search and read files, edit within the configured scope, and run commands on the host. |
| Check a long-running job | Inspect command output and session status without rerunning the job. |
| Hand work over | Keep a task's steps and checkpoints on disk; use traces to see what changed. |
| Reach another machine | Run AgentDock on each host. Connect directly from a client that can reach it, or pair hosts through NexusDock. |

## Remote access and security

Keep the dashboard on loopback. If you expose MCP beyond the host, use authenticated HTTPS or a restricted private network with authentication. A shell call runs with the AgentDock service user's OS permissions. Use a dedicated user or container when workloads need isolation. Treat traces as potentially sensitive, even when redaction is enabled.

- [Runtime access and recovery](docs/runtime-access-and-recovery.md)
- [Dashboard remote access](docs/dashboard-remote-access-login.md)
- [Release distribution](docs/release-distribution.md)

## Lineage and license

Based on [uvwt/agentdock](https://github.com/uvwt/agentdock). Distributed under the [Apache 2.0 license](LICENSE).
