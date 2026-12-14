package observability

import (
	"strings"
	"testing"
)

// args_summary 是列表页区分 task_manage 调用的唯一线索：结果几乎都是
// 任务状态回显，差别全在入参的 action 与 summary 上。
func TestArgsSummaryFromPreview(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		preview string
		want    string
	}{
		{
			name:    "checkpoint with summary",
			tool:    "task_manage",
			preview: `{"action":"checkpoint","completed_step_ids":["consolidate","review"],"summary":"已完成 4 份文档","task_id":"tsk_1"}`,
			want:    "checkpoint · 已完成 4 份文档",
		},
		{
			name:    "create falls back to title",
			tool:    "task_create",
			preview: `{"title":"完善新增运维一站式配置向导工程","goal":"把向导做完","completion_conditions":["x"]}`,
			want:    "完善新增运维一站式配置向导工程",
		},
		{
			name:    "list without summary only shows action",
			tool:    "task_manage",
			preview: `{"action":"list","limit":50}`,
			want:    "list",
		},
		{
			// 预览截断在 summary 中途时，流式解析丢弃未完成字段，只保留 action，
			// 半截的摘要不进列表（与 app 层路径投影同一容错语义）。
			name:    "truncated preview keeps complete action only",
			tool:    "task_manage",
			preview: `{"action":"checkpoint","completed_step_ids":["a","b"],"summary":"很长很长的摘要被截断…(truncated)`,
			want:    "checkpoint",
		},
		{
			name:    "unknown action is not shown",
			tool:    "task_manage",
			preview: `{"action":"frobnicate","summary":"x"}`,
			want:    "frobnicate · x",
		},
		{
			name:    "non task tool gets no summary",
			tool:    "read_file",
			preview: `{"action":"checkpoint","summary":"x"}`,
			want:    "",
		},
		{
			name:    "empty preview",
			tool:    "task_manage",
			preview: "",
			want:    "",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := argsSummaryFromPreview(test.tool, test.preview); got != test.want {
				t.Fatalf("argsSummaryFromPreview = %q, want %q", got, test.want)
			}
		})
	}
}

func TestArgsSummaryTruncatesByRune(t *testing.T) {
	long := strings.Repeat("查", ArgsSummaryMaxRunes+20)
	got := argsSummaryFromPreview("task_manage", `{"action":"list","summary":"`+long+`"}`)
	runes := []rune(got)
	if len(runes) != ArgsSummaryMaxRunes+1 {
		t.Fatalf("args summary rune length = %d, want %d", len(runes), ArgsSummaryMaxRunes+1)
	}
	if strings.Contains(got, "\ufffd") {
		t.Fatal("truncation split a multi-byte rune")
	}
}

// 旧记录落盘时没有 ArgsSummary：Summary() 投影须现场从已脱敏预览派生，
// 且不能动到原记录的 Arguments（投影是值拷贝，但字符串本身不复制）。
func TestSummaryDerivesArgsSummaryForLegacyRecord(t *testing.T) {
	record := TraceRecord{
		Tool:      "task_manage",
		Arguments: `{"action":"checkpoint","completed_step_ids":["consolidate","review"],"summary":"已完成 4 份文档","task_id":"tsk_1"}`,
	}
	summary := record.Summary()
	if summary.ArgsSummary != "checkpoint · 已完成 4 份文档" {
		t.Fatalf("summary ArgsSummary = %q", summary.ArgsSummary)
	}
	if summary.Arguments != "" || summary.Result != "" {
		t.Fatal("summary projection kept payload bodies")
	}
	if record.Arguments == "" || record.ArgsSummary != "" {
		t.Fatal("projection mutated the original record")
	}
}

// 落盘派生必须走已脱敏预览：摘要里不能带出凭据原文。
func TestRecordDerivesArgsSummaryAfterRedaction(t *testing.T) {
	store := newMemoryTraceStore(t)
	store.Record(TraceRecord{
		Tool:      "task_manage",
		Arguments: `{"action":"checkpoint","summary":"token=abc123secret 已完成","task_id":"tsk_1"}`,
	})
	summary := store.Query(TraceQuery{Summary: true, Limit: 10})
	if len(summary) != 1 {
		t.Fatalf("records = %d, want 1", len(summary))
	}
	if summary[0].ArgsSummary == "" {
		t.Fatal("summary projection dropped args_summary")
	}
	if strings.Contains(summary[0].ArgsSummary, "abc123secret") {
		t.Fatalf("args_summary leaked secret: %q", summary[0].ArgsSummary)
	}
	if !strings.HasPrefix(summary[0].ArgsSummary, "checkpoint") {
		t.Fatalf("args_summary = %q, want checkpoint prefix", summary[0].ArgsSummary)
	}
}
