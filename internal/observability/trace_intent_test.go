package observability

import (
	"strings"
	"testing"
)

// intent 是给人看的一句话说明，不是工具入参：它必须单独成字段，
// 并且在 summary 投影（列表接口）里保留，否则控制台列表拿不到调用动机。
func TestIntentFromArgsExtractsAndRedacts(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "absent", args: map[string]any{"cmd": "ls"}, want: ""},
		{name: "empty", args: map[string]any{"intent": ""}, want: ""},
		{name: "blank", args: map[string]any{"intent": "   \n "}, want: ""},
		{name: "trimmed", args: map[string]any{"intent": "  检查构建是否通过  "}, want: "检查构建是否通过"},
		{
			name: "secret redacted",
			args: map[string]any{"intent": "call with Authorization: Bearer abc123def456"},
			want: "call with Authorization: ***",
		},
		{name: "non-string ignored", args: map[string]any{"intent": 42}, want: ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := IntentFromArgs(test.args); got != test.want {
				t.Fatalf("IntentFromArgs = %q, want %q", got, test.want)
			}
		})
	}
}

// schema 的 maxLength 只约束新调用；已经落盘的旧记录可能更长，
// 列表行必须保证还是一行，所以这里按 rune 再兜一次。
func TestIntentFromArgsTruncatesByRune(t *testing.T) {
	long := strings.Repeat("查", IntentMaxChars+20)
	got := IntentFromArgs(map[string]any{"intent": long})
	runes := []rune(got)
	if len(runes) != IntentMaxChars+1 { // 上限字符 + 省略号
		t.Fatalf("intent rune length = %d, want %d", len(runes), IntentMaxChars+1)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatal("truncated intent lost its ellipsis marker")
	}
	if strings.Contains(got, "\ufffd") {
		t.Fatal("truncation split a multi-byte rune")
	}
}

// summary 投影只丢正文；intent 是给人看的索引信息，必须留下。
func TestSummaryKeepsIntent(t *testing.T) {
	record := TraceRecord{
		Tool:      "bash",
		Intent:    "检查 git 工作区是否干净",
		Arguments: `{"cmd":"git status","intent":"检查 git 工作区是否干净"}`,
		Result:    "clean",
		Command:   &CommandTrace{Command: "git status", Stdout: "clean"},
	}
	summary := record.Summary()
	if summary.Intent != record.Intent {
		t.Fatalf("summary intent = %q, want %q", summary.Intent, record.Intent)
	}
	if summary.Arguments != "" || summary.Result != "" || summary.Command.Stdout != "" {
		t.Fatal("summary projection kept payload bodies")
	}
}

// intent 参与自由文本搜索，否则用户没法按“为什么”去找调用。
func TestTraceMatchesSearchesIntent(t *testing.T) {
	record := TraceRecord{Tool: "file_edit", Intent: "补上缺失的超时参数"}
	if !traceMatches(record, "超时") {
		t.Fatal("intent was not searched")
	}
}

// 端到端：Record 落库后，摘要查询仍能看到 intent。
func TestTraceStoreRecordsIntent(t *testing.T) {
	store := newMemoryTraceStore(t)
	store.Record(TraceRecord{Tool: "bash", Intent: "验证构建产物", Arguments: `{"cmd":"make build"}`})
	records := store.Query(TraceQuery{Summary: true, Limit: 10})
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if records[0].Intent != "验证构建产物" {
		t.Fatalf("recorded intent = %q", records[0].Intent)
	}
}
