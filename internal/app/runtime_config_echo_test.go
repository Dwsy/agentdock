package app

import (
	"strings"
	"testing"
)

// 回显必须以 env 文件为准：配置保存只写文件，Core 重启前进程快照还是旧值。
// 若回显继续用快照，用户保存后刷新页面会看到「值没变」，误以为保存失败。
func TestMergeStoredConfigValuesPrefersFileOverProcessSnapshot(t *testing.T) {
	effective := map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "30",
		"AGENTDOCK_TRACE_ARCHIVE_DAYS":   "0",
		"AGENTDOCK_PORT":                 "8765",
	}
	stored := map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "0",
		"AGENTDOCK_TRACE_ARCHIVE_DAYS":   "30",
	}

	values, pending := mergeStoredConfigValues(effective, stored)

	if got := values["AGENTDOCK_TRACE_RETENTION_DAYS"]; got != "0" {
		t.Fatalf("retention echo = %q, want the stored value 0", got)
	}
	if got := values["AGENTDOCK_TRACE_ARCHIVE_DAYS"]; got != "30" {
		t.Fatalf("archive echo = %q, want the stored value 30", got)
	}
	if got := values["AGENTDOCK_PORT"]; got != "8765" {
		t.Fatalf("port echo = %q, want 8765", got)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %v, want both changed keys", pending)
	}
}

// env 文件里没有的键不能被凭空造出来，也不能算待生效。
func TestMergeStoredConfigValuesIgnoresAbsentKeys(t *testing.T) {
	effective := map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "30",
		"AGENTDOCK_TRACE_MODE":           "disk",
	}

	values, pending := mergeStoredConfigValues(effective, map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "30",
	})

	if len(values) != len(effective) {
		t.Fatalf("values = %v, want exactly the effective keys", values)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %v, want empty when nothing changed", pending)
	}
}

// 值一致就不该被标成待生效——否则每次打开页面都显示一堆黄色标记。
func TestMergeStoredConfigValuesMarksOnlyActualDifferences(t *testing.T) {
	effective := map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "30",
		"AGENTDOCK_PORT":                 "8765",
	}
	stored := map[string]string{
		"AGENTDOCK_TRACE_RETENTION_DAYS": "30",
		"AGENTDOCK_PORT":                 "9000",
	}

	_, pending := mergeStoredConfigValues(effective, stored)

	if len(pending) != 1 || pending[0] != "AGENTDOCK_PORT" {
		t.Fatalf("pending = %v, want only AGENTDOCK_PORT", pending)
	}
}

// 热切换项的进程值与 env 值本来就可以不同（用户运行时开关并持久化），
// 不能算「待重启才生效」。
func TestMergeStoredConfigValuesSkipsHotReloadKeys(t *testing.T) {
	effective := map[string]string{
		"AGENTDOCK_MANUAL_LLM_ENABLED": "true",
	}
	stored := map[string]string{
		"AGENTDOCK_MANUAL_LLM_ENABLED": "false",
	}

	values, pending := mergeStoredConfigValues(effective, stored)

	if got := values["AGENTDOCK_MANUAL_LLM_ENABLED"]; got != "false" {
		t.Fatalf("manual llm echo = %q, want the stored value false", got)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %v, want empty for hot-reload key", pending)
	}
}

func TestRestartHintDistinguishesPendingState(t *testing.T) {
	if got := restartHint(0); !strings.Contains(got, "均已生效") {
		t.Fatalf("restartHint(0) = %q, want a message saying everything is in effect", got)
	}
	if got := restartHint(2); !strings.Contains(got, "2 项") {
		t.Fatalf("restartHint(2) = %q, want the pending count", got)
	}
}
