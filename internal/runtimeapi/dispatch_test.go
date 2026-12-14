package runtimeapi

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/observability"
)

type runtimeStub struct {
	taskStatus    string
	taskLimit     int
	mcpArgs       map[string]any
	skillTarget   string
	skillFilePath string
	pluginName    string
	traceQuery    observability.TraceQuery
	traceCalled   bool
	changeQuery   string
	changeLimit   int
	// upstreamHeaders 记录 dispatch 期间上下文里的上游客户端头，
	// 用来断言 Nexus 转发来的 headers 确实传到了应用能力层。
	upstreamHeaders observability.UpstreamHeaders
}

func (r *runtimeStub) RuntimeStatus() app.Result    { return app.Result{"status": "ok"} }
func (r *runtimeStub) RuntimeAnalytics() app.Result { return app.Result{"total_calls": 7} }
func (r *runtimeStub) RuntimeOverview() (app.Result, error) {
	return app.Result{
		"tasks":   map[string]int{"active": 1, "active_recent_24h": 1},
		"skills":  map[string]any{"count": 2},
		"plugins": map[string]any{"count": 3, "available": true},
		"mcp":     map[string]any{"count": 4},
	}, nil
}
func (r *runtimeStub) RuntimeSkills() (app.Result, error) { return app.Result{}, nil }
func (r *runtimeStub) RuntimeSkill(skill string) (app.Result, error) {
	r.skillTarget = skill
	return app.Result{}, nil
}
func (r *runtimeStub) RuntimeSkillFiles(skill string) (app.Result, error) {
	r.skillTarget = skill
	return app.Result{}, nil
}
func (r *runtimeStub) RuntimeSkillFile(skill, filePath string) (app.Result, error) {
	r.skillTarget, r.skillFilePath = skill, filePath
	return app.Result{}, nil
}
func (r *runtimeStub) RuntimePlugins(context.Context) (app.Result, error) {
	return app.Result{"plugins": []any{}, "count": 0}, nil
}
func (r *runtimeStub) RuntimePlugin(_ context.Context, name string) (app.Result, error) {
	r.pluginName = name
	return app.Result{"name": name}, nil
}
func (r *runtimeStub) RuntimeTasks(status string, limit int) (app.Result, error) {
	r.taskStatus, r.taskLimit = status, limit
	return app.Result{"status": status, "limit": limit}, nil
}
func (r *runtimeStub) RuntimeTask(string) (app.Result, error)       { return app.Result{}, nil }
func (r *runtimeStub) RuntimeTaskDelete(string) (app.Result, error) { return app.Result{}, nil }
func (r *runtimeStub) RuntimeCapabilities(ctx context.Context, _ bool) (app.Result, error) {
	r.upstreamHeaders = observability.UpstreamHeadersFromContext(ctx)
	return app.Result{}, nil
}

func (r *runtimeStub) RuntimeCatalog(context.Context) (app.Result, error) {
	return app.Result{"tools": []any{}, "rules": []any{}, "tool_count": 0}, nil
}

func (r *runtimeStub) RuntimeArtifacts(context.Context) (app.Result, error) {
	return app.Result{"artifacts": []any{}, "count": 0, "configured": false}, nil
}

func (r *runtimeStub) RuntimeFileChanges(query string, limit int) (app.Result, error) {
	r.changeQuery, r.changeLimit = query, limit
	return app.Result{"count": 0, "changes": []any{}}, nil
}

func (r *runtimeStub) RuntimeTraces(query observability.TraceQuery) (app.Result, error) {
	r.traceCalled = true
	r.traceQuery = query
	return app.Result{"mode": "memory", "count": 0}, nil
}
func (r *runtimeStub) RuntimeMCPServers(context.Context) (app.Result, error) {
	return app.Result{}, nil
}
func (r *runtimeStub) RuntimeMCPServer(context.Context, string) (app.Result, error) {
	return app.Result{}, nil
}
func (r *runtimeStub) RuntimeMCPManage(_ context.Context, args map[string]any) (app.Result, error) {
	r.mcpArgs = args
	return app.Result{"changed": true}, nil
}

type diagnosticsRuntimeStub struct{ runtimeStub }

func (r *diagnosticsRuntimeStub) RuntimeDiagnostics() app.Result {
	return app.Result{"recent_calls": []any{"call"}}
}

type healthRuntimeStub struct {
	runtimeStub
	lastForce bool
	calls     int
}

func (r *healthRuntimeStub) RuntimeHealth(_ context.Context, force bool) (app.Result, error) {
	r.calls++
	r.lastForce = force
	return app.Result{
		"ok":          true,
		"cpu_percent": 12.5,
		"cached":      !force && r.calls > 1,
	}, nil
}

type taskRuntimeStub struct {
	runtimeStub
	actionID     string
	actionBody   []byte
	activityTask string
}

func (r *taskRuntimeStub) RuntimeTaskAction(id string, body []byte) (app.Result, error) {
	r.actionID, r.actionBody = id, body
	return app.Result{"ok": true, "source": "agentdock-api", "action": "checkpoint", "task_id": id}, nil
}

func (r *taskRuntimeStub) RuntimeTaskActivity(id string) (app.Result, error) {
	r.activityTask = id
	return app.Result{"ok": true, "task_id": id, "calls": []any{}, "call_count": 0}, nil
}

func TestMethodContract(t *testing.T) {
	tests := []struct {
		method string
		path   string
		allow  string
		ok     bool
	}{
		{"GET", "/internal/runtime/status", "GET", true},
		{"GET", "/internal/runtime/analytics", "GET", true},
		{"GET", "/internal/runtime/diagnostics", "GET", true},
		{"GET", "/internal/runtime/health", "GET", true},
		{"POST", "/internal/runtime/health", "GET", false},
		{"POST", "/internal/runtime/capabilities", "GET, POST", true},
		{"DELETE", "/internal/runtime/tasks/task-1", "GET, DELETE", true},
		{"POST", "/internal/runtime/tasks/task-1", "GET, DELETE", false},
		{"GET", "/internal/runtime/tasks/task-1/activity", "GET", true},
		{"POST", "/internal/runtime/tasks/task-1/activity", "GET", false},
		{"DELETE", "/internal/runtime/tasks/task-1/activity", "GET", false},
		{"POST", "/internal/runtime/tasks/task-1/actions", "POST", true},
		{"GET", "/internal/runtime/tasks/task-1/actions", "POST", false},
		{"DELETE", "/internal/runtime/tasks/task-1/actions", "POST", false},
		{"POST", "/internal/runtime/tasks/task-1/extra", "GET", false},
		{"GET", "/internal/runtime/resource-library", "GET, POST", true},
		{"POST", "/internal/runtime/resource-library", "GET, POST", true},
		{"DELETE", "/internal/runtime/resource-library", "GET, POST", false},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			if got := MethodAllowed(test.method, test.path); got != test.ok {
				t.Fatalf("MethodAllowed() = %v, want %v", got, test.ok)
			}
			if got := AllowHeader(test.path); got != test.allow {
				t.Fatalf("AllowHeader() = %q, want %q", got, test.allow)
			}
		})
	}
}

func TestDispatchAnalytics(t *testing.T) {
	result, err := Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "GET",
		Path:   "/internal/runtime/analytics",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["total_calls"] != 7 {
		t.Fatalf("analytics result = %#v", result)
	}
}

func TestDispatchCallAnalyticsPagination(t *testing.T) {
	runtime := &app.Runtime{}
	request := Request{Method: "GET", Path: CallAnalyticsPath}
	legacy, err := Dispatch(context.Background(), runtime, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := legacy["pagination"]; ok {
		t.Fatalf("legacy response contains pagination: %#v", legacy["pagination"])
	}

	to := time.Now().Add(-time.Minute).UTC()
	request.Query = url.Values{"range": {"5m"}, "page": {"2"}, "to": {to.Format(time.RFC3339Nano)}}
	result, err := Dispatch(context.Background(), runtime, request)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := result["pagination"].(*observability.CallAnalyticsPage)
	if !ok || *page != (observability.CallAnalyticsPage{Page: 2, PageSize: 30}) {
		t.Fatalf("pagination = %#v", result["pagination"])
	}
	window := result["window"].(observability.CallAnalyticsWindow)
	if !window.To.Equal(to) || !window.From.Equal(to.Add(-5*time.Minute)) {
		t.Fatalf("window = %+v", window)
	}

	for _, extended := range []struct {
		rangeName   string
		bucketHours int64
	}{{"7d", 6}, {"30d", 24}, {"all", 24}} {
		request.Query = url.Values{"range": {extended.rangeName}, "to": {to.Format(time.RFC3339Nano)}}
		result, err := Dispatch(context.Background(), runtime, request)
		if err != nil {
			t.Fatalf("range %s: %v", extended.rangeName, err)
		}
		if window := result["window"].(observability.CallAnalyticsWindow); window.BucketSeconds != extended.bucketHours*3600 {
			t.Errorf("range %s bucket duration = %ds", extended.rangeName, window.BucketSeconds)
		}
	}

	for _, query := range []url.Values{
		{"page": {""}}, {"page": {"0"}}, {"page": {"-1"}}, {"page": {"1.5"}}, {"page": {"99999999999999999999"}},
		{"to": {""}}, {"to": {"2026-11-21"}},
	} {
		request.Query = query
		_, err := Dispatch(context.Background(), runtime, request)
		var toolErr *app.ToolError
		if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" {
			t.Errorf("query %v: got %v, want INVALID_ARGUMENT", query, err)
		}
	}
}

func TestDispatchOverviewUsesDedicatedProjection(t *testing.T) {
	result, err := Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "GET",
		Path:   "/internal/runtime/overview",
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, ok := result["tasks"].(map[string]int)
	if !ok || tasks["active_recent_24h"] != 1 {
		t.Fatalf("overview tasks = %#v", result["tasks"])
	}
	skills, ok := result["skills"].(map[string]any)
	if !ok || skills["count"] != 2 {
		t.Fatalf("overview skills = %#v", result["skills"])
	}
}

func TestDispatchDiagnostics(t *testing.T) {
	result, err := Dispatch(context.Background(), &diagnosticsRuntimeStub{}, Request{
		Method: "GET",
		Path:   "/internal/runtime/diagnostics",
	})
	if err != nil {
		t.Fatal(err)
	}
	calls, ok := result["recent_calls"].([]any)
	if !ok || len(calls) != 1 || calls[0] != "call" {
		t.Fatalf("diagnostics result = %#v", result)
	}
}

func TestDispatchDiagnosticsRejectsUnsupportedRuntime(t *testing.T) {
	_, err := Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "GET",
		Path:   "/internal/runtime/diagnostics",
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "DIAGNOSTICS_UNSUPPORTED" || toolErr.Category != "not_found" {
		t.Fatalf("unsupported diagnostics error = %#v", err)
	}
}

func TestDispatchParsesTaskQuery(t *testing.T) {
	runtime := &runtimeStub{}
	result, err := Dispatch(context.Background(), runtime, Request{
		Method: "GET",
		Path:   "/internal/runtime/tasks",
		Query:  url.Values{"status": {"active"}, "limit": {"25"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.taskStatus != "active" || runtime.taskLimit != 25 {
		t.Fatalf("captured tasks query = status %q limit %d", runtime.taskStatus, runtime.taskLimit)
	}
	if result["status"] != "active" || result["limit"] != 25 {
		t.Fatalf("result = %#v", result)
	}
}

func TestDispatchSkillRefQueryUsesExactRuntimeReference(t *testing.T) {
	runtime := &runtimeStub{}
	ref := "skill://plugin/demo.plugin/plugin-skill"
	_, err := Dispatch(context.Background(), runtime, Request{
		Method: "GET",
		Path:   "/internal/runtime/skills/plugin-skill/files/references/guide.md",
		Query:  url.Values{"skill_ref": {ref}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.skillTarget != ref || runtime.skillFilePath != "references/guide.md" {
		t.Fatalf("captured Skill target = %q file=%q", runtime.skillTarget, runtime.skillFilePath)
	}

	runtime = &runtimeStub{}
	_, err = Dispatch(context.Background(), runtime, Request{
		Method: "GET",
		Path:   "/internal/runtime/skills/demo-skill",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.skillTarget != "demo-skill" {
		t.Fatalf("legacy Skill target = %q", runtime.skillTarget)
	}
}

type resourceLibraryRuntimeStub struct {
	runtimeStub
	method string
}

func (r *resourceLibraryRuntimeStub) RuntimeResourceLibrary(_ context.Context, method string, _ []byte) (app.Result, error) {
	r.method = method
	return app.Result{"ok": true, "supported": true}, nil
}

func TestDispatchResourceLibraryFailsClosedWithoutCapability(t *testing.T) {
	_, err := Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "POST",
		Path:   "/internal/runtime/resource-library",
		Body:   []byte(`{"action":"install_commit"}`),
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "RESOURCE_LIBRARY_UNSUPPORTED" {
		t.Fatalf("error = %#v, want RESOURCE_LIBRARY_UNSUPPORTED", err)
	}

	_, err = Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "POST",
		Path:   "/internal/runtime/resource-library",
		Body:   bytesRepeat(64*1024 + 1),
	})
	if !errors.As(err, &toolErr) || toolErr.Code != "RESOURCE_LIBRARY_BODY_TOO_LARGE" {
		t.Fatalf("oversized control body error = %#v", err)
	}
}

func TestDispatchResourceLibraryUsesCapabilityWhenPresent(t *testing.T) {
	runtime := &resourceLibraryRuntimeStub{}
	result, err := Dispatch(context.Background(), runtime, Request{Method: "GET", Path: "/internal/runtime/resource-library"})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.method != "GET" || result["supported"] != true {
		t.Fatalf("capability result = %#v method %q", result, runtime.method)
	}
}

func bytesRepeat(size int) []byte {
	return []byte(strings.Repeat("x", size))
}

func TestDispatchPluginRoutes(t *testing.T) {
	runtime := &runtimeStub{}
	result, err := Dispatch(context.Background(), runtime, Request{Method: "GET", Path: "/internal/runtime/plugins/demo.plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.pluginName != "demo.plugin" || result["name"] != "demo.plugin" {
		t.Fatalf("Plugin detail route = name %q result %#v", runtime.pluginName, result)
	}
	if !MethodAllowed("POST", "/internal/runtime/plugins") || AllowHeader("/internal/runtime/plugins") != "GET, POST" {
		t.Fatal("Plugin collection must allow GET and POST")
	}
	if MethodAllowed("POST", "/internal/runtime/plugins/demo.plugin") {
		t.Fatal("Plugin detail must remain read-only")
	}
	_, err = Dispatch(context.Background(), runtime, Request{Method: "POST", Path: "/internal/runtime/plugins", Body: []byte(`{"action":"enable","name":"demo.plugin"}`)})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "PLUGIN_MANAGE_UNSUPPORTED" {
		t.Fatalf("POST without optional capability = %v", err)
	}
}

func TestDispatchMCPManagePreservesOnlyProvidedFields(t *testing.T) {
	runtime := &runtimeStub{}
	_, err := Dispatch(context.Background(), runtime, Request{
		Method: "POST",
		Path:   "/internal/runtime/mcp",
		Body:   []byte(`{"action":"add","name":"demo","transport":"stdio","args":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"action": "add", "name": "demo", "transport": "stdio", "args": []string{}}
	if !reflect.DeepEqual(runtime.mcpArgs, want) {
		t.Fatalf("MCP args = %#v, want %#v", runtime.mcpArgs, want)
	}
}

func TestDispatchKeepsRouteSpecificValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		req  Request
		code string
	}{
		{
			name: "task limit",
			req:  Request{Method: "GET", Path: "/internal/runtime/tasks", Query: url.Values{"limit": {"10001"}}},
			code: "INVALID_LIMIT",
		},
		{
			name: "MCP body limit",
			req:  Request{Method: "POST", Path: "/internal/runtime/mcp", Body: []byte(strings.Repeat("x", 64*1024+1))},
			code: "INVALID_MCP_REQUEST",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Dispatch(context.Background(), &runtimeStub{}, test.req)
			var toolErr *app.ToolError
			if !errors.As(err, &toolErr) || toolErr.Code != test.code {
				t.Fatalf("error = %#v, want ToolError code %s", err, test.code)
			}
		})
	}
}

func TestDispatchCatalogAndTraces(t *testing.T) {
	t.Run("catalog", func(t *testing.T) {
		result, err := Dispatch(context.Background(), &runtimeStub{}, Request{Method: "GET", Path: "/internal/runtime/catalog"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := result["tools"]; !ok {
			t.Fatalf("catalog result = %#v", result)
		}
	})
	t.Run("traces pass filters", func(t *testing.T) {
		stub := &runtimeStub{}
		_, err := Dispatch(context.Background(), stub, Request{
			Method: "GET",
			Path:   "/internal/runtime/traces",
			Query:  url.Values{"q": {"file"}, "tool": {"read_file"}, "source": {"mcp"}, "status": {"error"}, "limit": {"25"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !stub.traceCalled || stub.traceQuery.Query != "file" || stub.traceQuery.Tool != "read_file" || stub.traceQuery.Source != "mcp" || stub.traceQuery.Status != "error" || stub.traceQuery.Limit != 25 || stub.traceQuery.Summary {
			t.Fatalf("trace args = %#v", stub.traceQuery)
		}
	})
	t.Run("traces reject invalid limit", func(t *testing.T) {
		_, err := Dispatch(context.Background(), &runtimeStub{}, Request{
			Method: "GET",
			Path:   "/internal/runtime/traces",
			Query:  url.Values{"limit": {"-1"}},
		})
		var toolErr *app.ToolError
		if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" {
			t.Fatalf("error = %#v", err)
		}
	})
	t.Run("traces pass before_id cursor", func(t *testing.T) {
		stub := &runtimeStub{}
		_, err := Dispatch(context.Background(), stub, Request{
			Method: "GET",
			Path:   "/internal/runtime/traces",
			Query:  url.Values{"before_id": {"42"}, "limit": {"25"}, "view": {"summary"}, "projects": {"1"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !stub.traceQuery.Cursor || stub.traceQuery.BeforeID != 42 || !stub.traceQuery.Summary || !stub.traceQuery.Projects || stub.traceQuery.Limit != 25 {
			t.Fatalf("trace args = %#v", stub.traceQuery)
		}
	})
	t.Run("traces accept cursor first page", func(t *testing.T) {
		stub := &runtimeStub{}
		_, err := Dispatch(context.Background(), stub, Request{
			Method: "GET",
			Path:   "/internal/runtime/traces",
			Query:  url.Values{"before_id": {"0"}, "view": {"summary"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !stub.traceQuery.Cursor || stub.traceQuery.BeforeID != 0 {
			t.Fatalf("trace args = %#v", stub.traceQuery)
		}
	})
	t.Run("traces absent before_id keeps legacy path", func(t *testing.T) {
		stub := &runtimeStub{}
		_, err := Dispatch(context.Background(), stub, Request{
			Method: "GET",
			Path:   "/internal/runtime/traces",
			Query:  url.Values{"view": {"summary"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if stub.traceQuery.Cursor {
			t.Fatalf("cursor should stay off without before_id: %#v", stub.traceQuery)
		}
	})
	t.Run("traces reject invalid before_id", func(t *testing.T) {
		for _, raw := range []string{"-1", "abc", "1.5", ""} {
			_, err := Dispatch(context.Background(), &runtimeStub{}, Request{
				Method: "GET",
				Path:   "/internal/runtime/traces",
				Query:  url.Values{"before_id": {raw}},
			})
			var toolErr *app.ToolError
			if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" || toolErr.Category != "validation" {
				t.Fatalf("before_id %q error = %#v", raw, err)
			}
		}
	})
}

func TestDispatchFileChanges(t *testing.T) {
	stub := &runtimeStub{}
	result, err := Dispatch(context.Background(), stub, Request{
		Method: "GET",
		Path:   "/internal/runtime/file-changes",
		Query:  url.Values{"q": {"src/"}, "limit": {"50"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.changeQuery != "src/" || stub.changeLimit != 50 {
		t.Fatalf("file change args = %#v", stub)
	}
	if _, ok := result["changes"]; !ok {
		t.Fatalf("result = %#v", result)
	}

	_, err = Dispatch(context.Background(), stub, Request{
		Method: "GET",
		Path:   "/internal/runtime/file-changes",
		Query:  url.Values{"limit": {"-5"}},
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("error = %#v", err)
	}
}

func TestDispatchTaskActivityRoutesAndGuards(t *testing.T) {
	stub := &taskRuntimeStub{}
	result, err := Dispatch(context.Background(), stub, Request{
		Method: "GET",
		Path:   "/internal/runtime/tasks/tsk_1/activity",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.activityTask != "tsk_1" || result["task_id"] != "tsk_1" {
		t.Fatalf("activity routing = task %q result %#v", stub.activityTask, result)
	}

	// 无能力时失败关闭，不能把“未实现”解释成空活动。
	_, err = Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "GET",
		Path:   "/internal/runtime/tasks/tsk_1/activity",
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "TASK_ACTIVITY_UNSUPPORTED" || toolErr.Category != "not_found" {
		t.Fatalf("unsupported activity error = %#v", err)
	}
}

func TestDispatchTaskActionsRoutesAndGuards(t *testing.T) {
	stub := &taskRuntimeStub{}
	result, err := Dispatch(context.Background(), stub, Request{
		Method: "POST",
		Path:   "/internal/runtime/tasks/tsk_1/actions",
		Body:   []byte(`{"action":"checkpoint","completed_step_ids":["inspect"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.actionID != "tsk_1" || string(stub.actionBody) != `{"action":"checkpoint","completed_step_ids":["inspect"]}` {
		t.Fatalf("action routing = task %q body %q", stub.actionID, stub.actionBody)
	}
	if result["action"] != "checkpoint" {
		t.Fatalf("action result = %#v", result)
	}

	_, err = Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "POST",
		Path:   "/internal/runtime/tasks/tsk_1/actions",
		Body:   []byte(`{"action":"delete"}`),
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "TASK_ACTIONS_UNSUPPORTED" || toolErr.Category != "not_found" {
		t.Fatalf("unsupported actions error = %#v", err)
	}

	// 写方法必须进方法守卫：GET/DELETE 不能落到写操作路由。
	if MethodAllowed("GET", "/internal/runtime/tasks/tsk_1/actions") || MethodAllowed("DELETE", "/internal/runtime/tasks/tsk_1/actions") {
		t.Fatal("task actions route must only allow POST")
	}
	if MethodAllowed("POST", "/internal/runtime/tasks/tsk_1/activity") || MethodAllowed("DELETE", "/internal/runtime/tasks/tsk_1/activity") {
		t.Fatal("task activity route must only allow GET")
	}
}

func TestDispatchArtifacts(t *testing.T) {
	result, err := Dispatch(context.Background(), &runtimeStub{}, Request{Method: "GET", Path: "/internal/runtime/artifacts"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := result["artifacts"]; !ok {
		t.Fatalf("result = %#v", result)
	}
}

func TestDispatchHealthRoute(t *testing.T) {
	_, err := Dispatch(context.Background(), &runtimeStub{}, Request{
		Method: "GET",
		Path:   HealthPath,
	})
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "HEALTH_UNSUPPORTED" || toolErr.Category != "not_found" {
		t.Fatalf("unsupported runtime err = %#v, want HEALTH_UNSUPPORTED/not_found", err)
	}

	stub := &healthRuntimeStub{}
	res, err := Dispatch(context.Background(), stub, Request{
		Method: "GET",
		Path:   HealthPath,
	})
	if err != nil {
		t.Fatalf("health dispatch failed: %v", err)
	}
	if stub.lastForce || res["cpu_percent"] != 12.5 {
		t.Fatalf("unexpected default health dispatch: force=%v res=%#v", stub.lastForce, res)
	}

	res, err = Dispatch(context.Background(), stub, Request{
		Method: "GET",
		Path:   HealthPath,
		Query:  url.Values{"force": {"true"}},
	})
	if err != nil {
		t.Fatalf("forced health dispatch failed: %v", err)
	}
	if !stub.lastForce || res["cached"] != false {
		t.Fatalf("unexpected forced health dispatch: force=%v res=%#v", stub.lastForce, res)
	}
}

type taskActivitySummaryStub struct{ taskRuntimeStub }

func (r *taskActivitySummaryStub) RuntimeTaskActivitySummary(id string) (app.Result, error) {
	return app.Result{"task_id": id, "summary": true}, nil
}

func TestDispatchTaskActivitySummaryIsOptIn(t *testing.T) {
	stub := &taskActivitySummaryStub{}
	for _, view := range []string{"summary", "full", ""} {
		result, err := Dispatch(context.Background(), stub, Request{
			Method: "GET",
			Path:   "/internal/runtime/tasks/tsk_1/activity",
			Query:  url.Values{"view": {view}},
		})
		if err != nil || result["task_id"] != "tsk_1" || (result["summary"] == true) != (view == "summary") {
			t.Fatalf("view %q: result=%#v err=%v", view, result, err)
		}
	}
}
