#!/usr/bin/env bash
# node-exec.sh — 通过 NexusDock 的 MCP 端点，在注册节点上执行一条命令。
#
# 用法:
#   NEXUS_URL=https://nexusdock.dwsycode.workers.dev \
#   NEXUS_TOKEN=<mcp token> \
#   ./node-exec.sh <node_id> '<cmd>' [timeout_ms]
#
# token 取法（管理员会话）:
#   curl -s -b cookie "$NEXUS_URL/v1/settings/mcp-token" | jq -r .token
#
# 依赖: curl, python3
set -euo pipefail

NODE_ID="${1:?node_id 必填}"
CMD="${2:?cmd 必填}"
TIMEOUT_MS="${3:-120000}"

: "${NEXUS_URL:?需要 NEXUS_URL}"
: "${NEXUS_TOKEN:?需要 NEXUS_TOKEN}"

BODY=$(python3 - "$NODE_ID" "$CMD" "$TIMEOUT_MS" <<'PY'
import json, sys
node, cmd, tmo = sys.argv[1], sys.argv[2], int(sys.argv[3])
print(json.dumps({
    "jsonrpc": "2.0", "id": 1, "method": "tools/call",
    "params": {"name": "bash", "arguments": {
        "node_id": node, "cmd": cmd, "execution_mode": "sync",
        "timeout_ms": tmo, "yield_time_ms": 25000, "max_output_bytes": 200000,
    }},
}))
PY
)

RESP=$(curl -s -m $(( TIMEOUT_MS / 1000 + 60 )) -X POST "$NEXUS_URL/mcp" \
  -H "Authorization: Bearer $NEXUS_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d "$BODY")

printf '%s' "$RESP" | python3 -c '
import json, sys
d = json.load(sys.stdin)
if "error" in d:
    print("MCP ERROR:", json.dumps(d["error"], ensure_ascii=False)[:800]); sys.exit(1)
txt = d["result"]["content"][0]["text"]
try:
    j = json.loads(txt)
except Exception:
    print(txt[:2000]); sys.exit(0)
print("status:", j.get("status"), "| exit:", j.get("exit_code"))
if j.get("stdout"): print("--- stdout\n" + j["stdout"])
if j.get("stderr"): print("--- stderr\n" + j["stderr"])
if j.get("status") == "running": print("SESSION:", j.get("session_id"))
'
