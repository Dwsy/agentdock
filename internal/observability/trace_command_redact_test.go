package observability

import (
	"strings"
	"testing"
	"time"
)

func boolRedactPtr(v bool) *bool { return &v }

func newMemoryTraceStoreWithRedact(t *testing.T, enabled *bool) *TraceStore {
	t.Helper()
	store, err := NewTraceStore(TraceOptions{Mode: TraceModeMemory, MaxRecords: 10, CommandRedactEnabled: enabled})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func newFullTestStoreWithRedact(t *testing.T, enabled *bool) *TraceStore {
	t.Helper()
	store, err := NewTraceStore(TraceOptions{
		Mode:                 TraceModeDisk,
		Root:                 t.TempDir(),
		BufferSize:           1,
		FlushInterval:        10 * time.Millisecond,
		CommandRedactEnabled: enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// 零值語義：nil（未顯式設置）與 &true 都開啟；只有顯式 &false 才關閉。
// 直接構造的 &TraceStore{}（測試裡隨手構造的路徑）也必須是開啟，不得洩漏明文。
func TestCommandRedactZeroValueMeansEnabled(t *testing.T) {
	if !(&TraceStore{}).CommandRedactEnabled() {
		t.Fatal("zero-value TraceStore must keep command redaction enabled")
	}
	var nilStore *TraceStore
	if !nilStore.CommandRedactEnabled() {
		t.Fatal("nil TraceStore must keep command redaction enabled")
	}

	for _, test := range []struct {
		name    string
		enabled *bool
		want    bool
	}{
		{name: "nil means enabled", enabled: nil, want: true},
		{name: "explicit true", enabled: boolRedactPtr(true), want: true},
		{name: "explicit false", enabled: boolRedactPtr(false), want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newMemoryTraceStoreWithRedact(t, test.enabled)
			if got := store.CommandRedactEnabled(); got != test.want {
				t.Fatalf("CommandRedactEnabled() = %v, want %v", got, test.want)
			}
		})
	}
}

// enabled=true 時命令預覽遮蔽（對照 TestTraceStoreCommandPreviewRedactsSecrets）：
// PASSWORD= 與 Authorization: Bearer 都必須被遮。
func TestCommandPreviewRedactsWhenEnabled(t *testing.T) {
	for _, enabled := range []*bool{nil, boolRedactPtr(true)} {
		store := newMemoryTraceStoreWithRedact(t, enabled)
		store.Record(TraceRecord{
			Tool: "exec_command", Success: true, StartedAt: time.Now(),
			Command: &CommandTrace{
				Command: `EZE_DB_PASSWORD=xxx curl -H "Authorization: Bearer abcdef" https://example.com`,
				Stdout:  "PASSWORD=stdout-password\n",
				Stderr:  "token=stderr-token\n",
			},
		})
		record := store.Query(TraceQuery{})[0]
		if record.Command == nil {
			t.Fatal("command trace was dropped")
		}
		for _, forbidden := range []string{"xxx", "Bearer abcdef", "stdout-password", "stderr-token"} {
			for _, field := range []string{record.Command.Command, record.Command.Stdout, record.Command.Stderr, record.Command.Summary} {
				if strings.Contains(field, forbidden) {
					t.Fatalf("enabled=%v secret %q leaked in %q", enabled == nil, forbidden, field)
				}
			}
		}
	}
}

// enabled=false 時 Command/Stdout/Stderr 原文保留（完全直通，不退回通用層）：
// PASSWORD= 會被通用 RedactSecrets 遮蔽，直通必須連這層一起跳過。
func TestCommandPreviewPassesThroughWhenDisabled(t *testing.T) {
	store := newMemoryTraceStoreWithRedact(t, boolRedactPtr(false))
	store.Record(TraceRecord{
		Tool: "exec_command", Success: true, StartedAt: time.Now(),
		Command: &CommandTrace{
			Command: `EZE_DB_PASSWORD=xxx curl -H "Authorization: Bearer abcdef" https://example.com`,
			Stdout:  "PASSWORD=stdout-password\n",
			Stderr:  "token=stderr-token\n",
		},
	})
	record := store.Query(TraceQuery{})[0]
	if record.Command == nil {
		t.Fatal("command trace was dropped")
	}
	if !strings.Contains(record.Command.Command, "EZE_DB_PASSWORD=xxx") {
		t.Fatalf("disabled command lost password assignment: %q", record.Command.Command)
	}
	if !strings.Contains(record.Command.Command, "Authorization: Bearer abcdef") {
		t.Fatalf("disabled command lost bearer token: %q", record.Command.Command)
	}
	if !strings.Contains(record.Command.Stdout, "PASSWORD=stdout-password") {
		t.Fatalf("disabled stdout lost password: %q", record.Command.Stdout)
	}
	if !strings.Contains(record.Command.Stderr, "token=stderr-token") {
		t.Fatalf("disabled stderr lost token: %q", record.Command.Stderr)
	}
	if !strings.Contains(record.Command.Summary, "EZE_DB_PASSWORD=xxx") {
		t.Fatalf("disabled summary lost password assignment: %q", record.Command.Summary)
	}
}

// 關閉時截斷照常：超過 TraceCommandTextBytes 仍截斷並保留 truncated 標記。
func TestCommandPreviewStillTruncatesWhenDisabled(t *testing.T) {
	store := newMemoryTraceStoreWithRedact(t, boolRedactPtr(false))
	long := strings.Repeat("a", TraceCommandTextBytes*2)
	store.Record(TraceRecord{
		Tool: "exec_command", Success: true, StartedAt: time.Now(),
		Command: &CommandTrace{Command: "make build", Stdout: long},
	})
	record := store.Query(TraceQuery{})[0]
	if record.Command == nil {
		t.Fatal("command trace was dropped")
	}
	if len(record.Command.Stdout) > TraceCommandTextBytes+len(traceTruncatedMarker) {
		t.Fatalf("disabled stdout preview = %d bytes, want bounded", len(record.Command.Stdout))
	}
	if !strings.HasSuffix(record.Command.Stdout, traceTruncatedMarker) {
		t.Fatal("disabled stdout lost truncated marker")
	}
	if !record.Command.StdoutPreviewTruncated || !record.Truncated {
		t.Fatalf("truncation flags disabled = %#v", record)
	}
}

// 全文兩態：enabled=false 時 Error 全文與 Command 全文直通；
// Arguments/Result 仍走通用脫敏（redactTracePayload），不受開關影響。
func TestFullCopyCommandRedactToggle(t *testing.T) {
	body := strings.Repeat("x", TracePreviewBytes*2)
	newRecord := func() TraceRecord {
		return TraceRecord{
			Tool:      "exec_command",
			Success:   false,
			StartedAt: time.Now(),
			Arguments: `{"body":"` + body + `","token":"supersecret"}`,
			Error:     "PASSWORD=error-password Authorization: Bearer errtok",
			Command: &CommandTrace{
				Command: `EZE_DB_PASSWORD=xxx curl -H "Authorization: Bearer abcdef"`,
				Stdout:  strings.Repeat("s", TracePreviewBytes*2) + " PASSWORD=stdout-password",
				Stderr:  "token=stderr-token",
			},
		}
	}

	t.Run("enabled redacts error and command full text", func(t *testing.T) {
		store := newFullTestStoreWithRedact(t, nil)
		store.Record(newRecord())
		record := store.Query(TraceQuery{})[0]
		full, ok := store.FullRecord(record.ID)
		if !ok {
			t.Fatal("full copy missing")
		}
		if full.Command == nil {
			t.Fatal("full command missing")
		}
		for _, forbidden := range []string{"error-password", "errtok", "xxx", "Bearer abcdef", "stdout-password", "stderr-token"} {
			for _, field := range []string{full.Error, full.Command.Command, full.Command.Stdout, full.Command.Stderr} {
				if strings.Contains(field, forbidden) {
					t.Fatalf("enabled full leaked %q in %q", forbidden, field)
				}
			}
		}
		if strings.Contains(full.Arguments, "supersecret") {
			t.Fatal("enabled full arguments leaked token")
		}
	})

	t.Run("disabled passes through error and command but not arguments", func(t *testing.T) {
		store := newFullTestStoreWithRedact(t, boolRedactPtr(false))
		store.Record(newRecord())
		record := store.Query(TraceQuery{})[0]
		full, ok := store.FullRecord(record.ID)
		if !ok {
			t.Fatal("full copy missing")
		}
		if full.Command == nil {
			t.Fatal("full command missing")
		}
		if !strings.Contains(full.Error, "PASSWORD=error-password") || !strings.Contains(full.Error, "Bearer errtok") {
			t.Fatalf("disabled full error lost original: %q", full.Error)
		}
		if !strings.Contains(full.Command.Command, "EZE_DB_PASSWORD=xxx") || !strings.Contains(full.Command.Command, "Bearer abcdef") {
			t.Fatalf("disabled full command lost original: %q", full.Command.Command)
		}
		if !strings.Contains(full.Command.Stdout, "PASSWORD=stdout-password") {
			t.Fatal("disabled full stdout lost password")
		}
		if !strings.Contains(full.Command.Stderr, "token=stderr-token") {
			t.Fatalf("disabled full stderr lost token: %q", full.Command.Stderr)
		}
		// 通用脫敏不變：Arguments 仍被 redactTracePayload 遮蔽。
		if strings.Contains(full.Arguments, "supersecret") {
			t.Fatal("disabled full arguments leaked token: generic redaction must stay")
		}
	})
}

// FileDiffPreview：導出簽名恆開啟（逐字不變），內部變體兩態對照。
func TestFileDiffPreviewRedactToggle(t *testing.T) {
	diff := "diff --git a/a.txt b/a.txt\n+token=diff-secret\n+Authorization: Bearer difftok\n"

	enabled, truncated := FileDiffPreview(diff, TraceFullBytes)
	if truncated {
		t.Fatal("small diff must not truncate")
	}
	if strings.Contains(enabled, "diff-secret") || strings.Contains(enabled, "Bearer difftok") {
		t.Fatalf("exported FileDiffPreview leaked secret: %q", enabled)
	}

	viaVariant, _ := FileDiffPreviewWithRedact(diff, TraceFullBytes, true)
	if viaVariant != enabled {
		t.Fatalf("enabled variant = %q, want %q (exported must stay byte-identical)", viaVariant, enabled)
	}

	disabled, _ := FileDiffPreviewWithRedact(diff, TraceFullBytes, false)
	if !strings.Contains(disabled, "token=diff-secret") || !strings.Contains(disabled, "Bearer difftok") {
		t.Fatalf("disabled diff lost original: %q", disabled)
	}

	// 兩態截斷一致：超過 limit 仍截斷（導出路徑用 TrimSuffix 去標記，標記由 truncated 返回值表達）。
	longDiff := strings.Repeat("y", TraceFullBytes*2)
	for _, enabledFlag := range []bool{true, false} {
		text, truncated := FileDiffPreviewWithRedact(longDiff, TraceFullBytes, enabledFlag)
		if !truncated || len(text) > TraceFullBytes {
			t.Fatalf("enabled=%v long diff = %d bytes truncated=%v, want bounded+truncated", enabledFlag, len(text), truncated)
		}
	}
}

// Intent 變體：開啟遮蔽 Bearer，關閉原文直通；導出簽名仍遮蔽。
func TestIntentFromArgsRedactToggle(t *testing.T) {
	args := map[string]any{"intent": "call with Authorization: Bearer abc123def456"}
	if got := IntentFromArgs(args); got != "call with Authorization: ***" {
		t.Fatalf("exported IntentFromArgs = %q, want redacted", got)
	}
	if got := IntentFromArgsWithRedact(args, true); got != "call with Authorization: ***" {
		t.Fatalf("enabled Intent = %q, want redacted", got)
	}
	if got := IntentFromArgsWithRedact(args, false); got != "call with Authorization: Bearer abc123def456" {
		t.Fatalf("disabled Intent = %q, want original", got)
	}
}
