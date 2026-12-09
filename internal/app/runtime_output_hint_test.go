package app

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
)

const hintTestTruncatingCommand = "seq 1 20000"

func TestBashTruncationSuggestsRunCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	result, err := rt.Call(context.Background(), "bash", map[string]any{
		"cmd":            hintTestTruncatingCommand,
		"execution_mode": "sync",
		"timeout_ms":     10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["stdout_truncated"] != true {
		t.Fatalf("stdout_truncated = %v, want true", result["stdout_truncated"])
	}
	notice, _ := result["output_notice"].(string)
	if !strings.Contains(notice, "run_code") || !strings.Contains(notice, "tools.bash") {
		t.Fatalf("output_notice = %q, want run_code hint", notice)
	}
	path, _ := result["full_output_path"].(string)
	if path == "" || !strings.Contains(notice, path) {
		t.Fatalf("output_notice = %q, want spilled path %q", notice, path)
	}
}

func TestBashTruncationOmitsRunCodeHintWhenToolDisabled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	applyToolProfile(t, rt, `{"action":"toggle","name":"run_code","enabled":false}`, "")
	if _, err := rt.Call(context.Background(), "run_code", map[string]any{"code": "return 1;"}); err == nil {
		t.Fatal("run_code should be disabled by the active tool selection")
	}
	result, err := rt.Call(context.Background(), "bash", map[string]any{
		"cmd":            hintTestTruncatingCommand,
		"execution_mode": "sync",
		"timeout_ms":     10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	notice, _ := result["output_notice"].(string)
	if !strings.Contains(notice, "Output is truncated") {
		t.Fatalf("output_notice = %q, want the plain truncation notice", notice)
	}
	if strings.Contains(notice, "run_code") {
		t.Fatalf("output_notice = %q, must not recommend a disabled tool", notice)
	}
}

func TestBashSmallOutputHasNoRunCodeHint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	result, err := rt.Call(context.Background(), "bash", map[string]any{
		"cmd":            "printf hello",
		"execution_mode": "sync",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, present := result["output_notice"]; present {
		t.Fatalf("output_notice = %v, want none for small output", result["output_notice"])
	}
}

func TestRunCodeBashTruncationSkipsNestedHint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	result, err := rt.Call(context.Background(), "run_code", map[string]any{
		"code": `return await tools.bash({cmd: "` + hintTestTruncatingCommand + `", execution_mode: "sync", timeout_ms: 10000});`,
	})
	if err != nil {
		t.Fatal(err)
	}
	// run_code 的 result 是原始 JSON（jsontext.Value / RawMessage），先解码成对象。
	encoded, err := json.Marshal(result["result"])
	if err != nil {
		t.Fatalf("marshal run_code result: %v", err)
	}
	var nested map[string]any
	if err := json.Unmarshal(encoded, &nested); err != nil {
		t.Fatalf("decode run_code result %s: %v", encoded, err)
	}
	if nested["stdout_truncated"] != true {
		t.Fatalf("nested stdout_truncated = %v, want true", nested["stdout_truncated"])
	}
	notice, _ := nested["output_notice"].(string)
	if notice == "" {
		t.Fatal("nested result lost the truncation notice")
	}
	if strings.Contains(notice, "run_code") {
		t.Fatalf("nested output_notice = %q, must not recommend run_code from inside run_code", notice)
	}
}
