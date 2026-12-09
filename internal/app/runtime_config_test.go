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
