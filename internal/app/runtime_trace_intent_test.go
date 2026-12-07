package app

import (
	"context"
	"errors"
	"os"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
)

// intent 是可选的模型侧说明：不写也必须成功，写了就要原样进 trace。
// 三个工具走的是三条不同的请求结构（ExecRequest / EditRequest / coderun.Request），
// 所以逐个验证，避免只在一处加字段、其余两处被 schema 拒绝。
func TestToolIntentIsOptionalAndRecorded(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("test commands use POSIX shell syntax")
	}
	target := t.TempDir() + "/intent-target.txt"
	writeTarget(t, target, "hello\n")

	cases := []struct {
		name string
		tool string
		args func(intent string) map[string]any
	}{
		{
			name: "bash",
			tool: "bash",
			args: func(intent string) map[string]any {
				args := map[string]any{"cmd": "true", "execution_mode": "sync"}
				if intent != "" {
					args["intent"] = intent
				}
				return args
			},
		},
		{
			name: "file_edit",
			tool: "file_edit",
			args: func(intent string) map[string]any {
				args := map[string]any{"action": "replace", "path": target, "old": "hello", "new": "hello"}
				if intent != "" {
					args["intent"] = intent
				}
				return args
			},
		},
		{
			name: "run_code",
			tool: "run_code",
			args: func(intent string) map[string]any {
				args := map[string]any{"code": "return 1;"}
				if intent != "" {
					args["intent"] = intent
				}
				return args
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name+" without intent", func(t *testing.T) {
			rt := newTraceTestRuntime(t, config.TraceModeMemory)
			if _, err := rt.Call(context.Background(), test.tool, test.args("")); err != nil {
				t.Fatalf("%s without intent failed: %v", test.tool, err)
			}
			record := lastTraceRecord(t, rt)
			if record.Intent != "" {
				t.Fatalf("%s recorded an intent that was never sent: %q", test.tool, record.Intent)
			}
		})

		t.Run(test.name+" with intent", func(t *testing.T) {
			rt := newTraceTestRuntime(t, config.TraceModeMemory)
			intent := "验证 " + test.tool + " 的调用动机能否落库"
			if _, err := rt.Call(context.Background(), test.tool, test.args(intent)); err != nil {
				t.Fatalf("%s with intent failed: %v", test.tool, err)
			}
			record := lastTraceRecord(t, rt)
			if record.Intent != intent {
				t.Fatalf("%s intent = %q, want %q", test.tool, record.Intent, intent)
			}
			// intent 同时必须是合法入参的一部分（不能靠 trace 旁路拼出来），
			// 所以原始参数里也应该有它。
			if !strings.Contains(record.Arguments, "intent") {
				t.Fatalf("%s arguments lost the intent field: %s", test.tool, record.Arguments)
			}
		})
	}
}

// intent 超过 schema 上限时必须被校验挡下，而不是悄悄截断后执行。
func TestToolIntentRejectsOverlongValue(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	_, err := rt.Call(context.Background(), "bash", map[string]any{
		"cmd":    "true",
		"intent": strings.Repeat("长", 400),
	})
	if err == nil {
		t.Fatal("overlong intent was accepted")
	}
	var toolErr *ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func lastTraceRecord(t *testing.T, rt *Runtime) observability.TraceRecord {
	t.Helper()
	payload := mustTraces(t, rt)
	records := payload["records"].([]observability.TraceRecord)
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	return records[0]
}

// writeTarget 直接写文件，避免用被测工具自证。
func writeTarget(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
