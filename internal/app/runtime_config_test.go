package app

import "testing"

func TestValidateTraceConfigCrossFields(t *testing.T) {
	tests := []struct {
		name      string
		retention string
		archive   string
		wantErr   bool
	}{
		{name: "both unset", retention: "", archive: ""},
		{name: "archive only", retention: "", archive: "7"},
		{name: "retention only", retention: "30", archive: ""},
		{name: "archive below retention", retention: "30", archive: "7"},
		{name: "archive equal retention", retention: "7", archive: "7", wantErr: true},
		{name: "archive above retention", retention: "3", archive: "7", wantErr: true},
		{name: "non numeric falls back to disabled", retention: "30", archive: "abc"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateTraceConfigCrossFields(map[string]string{
				"AGENTDOCK_TRACE_RETENTION_DAYS": test.retention,
				"AGENTDOCK_TRACE_ARCHIVE_DAYS":   test.archive,
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("validateTraceConfigCrossFields() error = %v, wantErr = %v", err, test.wantErr)
			}
		})
	}
}

func TestTraceArchiveDaysIsEditableAndValidated(t *testing.T) {
	if !isEditableConfigKey("AGENTDOCK_TRACE_ARCHIVE_DAYS") {
		t.Fatal("archive days must be editable from the web dashboard")
	}
	if err := validateConfigUpdate("AGENTDOCK_TRACE_ARCHIVE_DAYS", "7"); err != nil {
		t.Fatalf("valid archive days rejected: %v", err)
	}
	if err := validateConfigUpdate("AGENTDOCK_TRACE_ARCHIVE_DAYS", "0"); err != nil {
		t.Fatalf("archive days 0 (disabled) rejected: %v", err)
	}
	for _, invalid := range []string{"-1", "3651", "week"} {
		if err := validateConfigUpdate("AGENTDOCK_TRACE_ARCHIVE_DAYS", invalid); err == nil {
			t.Fatalf("archive days %q must be rejected", invalid)
		}
	}
}

// 命令外挂文件保留天数必须在配置页可编辑：0=永久保留合法，范围 0–365。
func TestOutputSpillRetentionKeyIsEditableAndValidated(t *testing.T) {
	if !isEditableConfigKey("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS") {
		t.Fatal("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS must be editable from the web dashboard")
	}
	for _, valid := range []string{"0", "7", "365"} {
		if err := validateConfigUpdate("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS", valid); err != nil {
			t.Fatalf("valid spill retention %q rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"-1", "366", "week"} {
		if err := validateConfigUpdate("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS", invalid); err == nil {
			t.Fatalf("spill retention %q must be rejected", invalid)
		}
	}
}

// read_file 的输出预算必须在配置页可编辑，且有范围校验。
func TestReadBudgetKeysAreEditableAndValidated(t *testing.T) {
	for _, key := range []string{"AGENTDOCK_READ_MAX_LINES", "AGENTDOCK_READ_MAX_BYTES"} {
		if !isEditableConfigKey(key) {
			t.Fatalf("%s must be editable from the web dashboard", key)
		}
	}
	if err := validateConfigUpdate("AGENTDOCK_READ_MAX_LINES", "500"); err != nil {
		t.Fatalf("valid line budget rejected: %v", err)
	}
	if err := validateConfigUpdate("AGENTDOCK_READ_MAX_BYTES", "131072"); err != nil {
		t.Fatalf("valid byte budget rejected: %v", err)
	}
	for _, invalid := range []string{"0", "20001", "week"} {
		if err := validateConfigUpdate("AGENTDOCK_READ_MAX_LINES", invalid); err == nil {
			t.Fatalf("line budget %q must be rejected", invalid)
		}
	}
	for _, invalid := range []string{"0", "4194305", "kb"} {
		if err := validateConfigUpdate("AGENTDOCK_READ_MAX_BYTES", invalid); err == nil {
			t.Fatalf("byte budget %q must be rejected", invalid)
		}
	}
}

// 强制任务 ID 的开关必须在配置页可编辑，且只接受 true/false。
// 命令预览脱敏开关必须在配置页可编辑，且只接受 true/false（照 NETWORK_CAPTURE_ENABLED 同款分支）。
func TestTraceCommandRedactKeyIsEditableAndValidated(t *testing.T) {
	if !isEditableConfigKey("AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED") {
		t.Fatal("AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED must be editable from the web dashboard")
	}
	for _, value := range []string{"true", "false", "TRUE", "1", "0"} {
		if err := validateConfigUpdate("AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED", value); err != nil {
			t.Fatalf("value %q rejected: %v", value, err)
		}
	}
	for _, invalid := range []string{"", "yes", "on", "redact"} {
		if err := validateConfigUpdate("AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED", invalid); err == nil {
			t.Fatalf("value %q must be rejected", invalid)
		}
	}
	// 回显必须带这个键：前端 bool 开关靠 values[key] 的 "true"/"false" 渲染，
	// 缺键会显示为关闭（空串 !== 'true'），与默认开启事实相反。
	r := &Runtime{}
	enabled := true
	r.cfg.TraceCommandRedactEnabled = &enabled
	values, found := r.RuntimeConfig()["values"].(map[string]string)
	if !found {
		t.Fatal("RuntimeConfig values missing or wrong type")
	}
	if got := values["AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED"]; got != "true" {
		t.Fatalf("echo = %q, want true when enabled", got)
	}
}

func TestTaskIDRequiredKeyIsEditableAndValidated(t *testing.T) {
	if !isEditableConfigKey("AGENTDOCK_TASK_ID_REQUIRED") {
		t.Fatal("AGENTDOCK_TASK_ID_REQUIRED must be editable from the web dashboard")
	}
	for _, value := range []string{"true", "false", "TRUE"} {
		if err := validateConfigUpdate("AGENTDOCK_TASK_ID_REQUIRED", value); err != nil {
			t.Fatalf("value %q rejected: %v", value, err)
		}
	}
	// ParseBool 也接受 "1"/"0"，与其它布尔配置项保持一致，不在这里另立规矩。
	for _, invalid := range []string{"", "yes", "on"} {
		if err := validateConfigUpdate("AGENTDOCK_TASK_ID_REQUIRED", invalid); err == nil {
			t.Fatalf("value %q must be rejected", invalid)
		}
	}
}
