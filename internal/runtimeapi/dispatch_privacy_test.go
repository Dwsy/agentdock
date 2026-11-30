package runtimeapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/uvwt/agentdock/internal/app"
)

// privacyRuntimeStub 在 runtimeStub 之上补隐私控制能力，记录 dispatch 传进来的
// 参数，用来验证路由、请求体解码与方法守卫。
type privacyRuntimeStub struct {
	runtimeStub
	statusCalls int
	update      app.PrivacyUpdateRequest
	previewAct  string
	previewText string
	rotateCalls int
	recordLimit int
	clearCalls  int
	downloadAct string
}

func (r *privacyRuntimeStub) RuntimePrivacy(context.Context) app.Result {
	r.statusCalls++
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "available": true, "enabled": true}
}

func (r *privacyRuntimeStub) RuntimePrivacyUpdate(_ context.Context, request app.PrivacyUpdateRequest) (app.Result, error) {
	r.update = request
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "action": "update"}, nil
}

func (r *privacyRuntimeStub) RuntimePrivacyPreview(_ context.Context, action, text string, persist bool) (app.Result, error) {
	r.previewAct, r.previewText = action, text
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "action": action, "text": text}, nil
}

func (r *privacyRuntimeStub) RuntimePrivacyDownload(_ context.Context, action string) (app.Result, error) {
	r.downloadAct = action
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "action": action}, nil
}

func (r *privacyRuntimeStub) RuntimePrivacyRotate(context.Context) (app.Result, error) {
	r.rotateCalls++
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "action": "rotate"}, nil
}

func (r *privacyRuntimeStub) RuntimePrivacyRecords(limit int) (app.Result, error) {
	r.recordLimit = limit
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "count": 0}, nil
}

func (r *privacyRuntimeStub) RuntimePrivacyClearRecords() (app.Result, error) {
	r.clearCalls++
	return app.Result{"ok": true, "source": app.RuntimeAPISource, "action": "clear"}, nil
}

// TestMethodContractForPrivacy 固化隐私控制面的方法契约：总览 GET/POST，预览与
// 轮换只接受 POST，记录只读 GET、清空只接受 POST。
func TestMethodContractForPrivacy(t *testing.T) {
	tests := []struct {
		method string
		path   string
		allow  string
		ok     bool
	}{
		{http.MethodGet, PrivacyPath, "GET, POST", true},
		{http.MethodPost, PrivacyPath, "GET, POST", true},
		{http.MethodDelete, PrivacyPath, "GET, POST", false},
		{http.MethodPost, PrivacyPreviewPath, "POST", true},
		{http.MethodGet, PrivacyPreviewPath, "POST", false},
		{http.MethodPost, PrivacyRotatePath, "POST", true},
		{http.MethodGet, PrivacyRotatePath, "POST", false},
		{http.MethodGet, PrivacyRecordsPath, "GET", true},
		{http.MethodPost, PrivacyRecordsPath, "GET", false},
		{http.MethodPost, PrivacyRecordsClearPath, "POST", true},
		{http.MethodGet, PrivacyRecordsClearPath, "POST", false},
	}
	for _, test := range tests {
		if got := MethodAllowed(test.method, test.path); got != test.ok {
			t.Fatalf("MethodAllowed(%s, %s) = %v, want %v", test.method, test.path, got, test.ok)
		}
		if got := AllowHeader(test.path); got != test.allow {
			t.Fatalf("AllowHeader(%s) = %q, want %q", test.path, got, test.allow)
		}
		// 尾斜杠必须落在同一份契约上。
		if got := MethodAllowed(test.method, test.path+"/"); got != test.ok {
			t.Fatalf("MethodAllowed(%s, %s/) = %v, want %v", test.method, test.path, got, test.ok)
		}
	}
}

// TestDispatchPrivacyStatus 覆盖 GET 总览直接落到应用能力。
func TestDispatchPrivacyStatus(t *testing.T) {
	runtime := &privacyRuntimeStub{}
	result, err := Dispatch(context.Background(), runtime, Request{Method: http.MethodGet, Path: PrivacyPath})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.statusCalls != 1 || result["available"] != true {
		t.Fatalf("privacy status route = calls %d result %#v", runtime.statusCalls, result)
	}
}

// TestDispatchPrivacyUpdateDecodesPartialBody 断言局部更新：只出现的字段才被
// 传下去，未出现的保持指针为 nil，让应用层保留既有值。
func TestDispatchPrivacyUpdateDecodesPartialBody(t *testing.T) {
	runtime := &privacyRuntimeStub{}
	_, err := Dispatch(context.Background(), runtime, Request{
		Method: http.MethodPost, Path: PrivacyPath,
		Body: []byte(`{"enabled":true,"threshold":0.9,"ignoreTerms":["acme"],"serverOptOut":{"local":true},"modelDir":"/tmp/model","kinds":{"EMAIL":false}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	update := runtime.update
	if update.Enabled == nil || !*update.Enabled {
		t.Fatalf("enabled not decoded: %+v", update)
	}
	if update.Threshold == nil || *update.Threshold != 0.9 {
		t.Fatalf("threshold not decoded: %+v", update)
	}
	if update.IgnoreTerms == nil || len(*update.IgnoreTerms) != 1 || (*update.IgnoreTerms)[0] != "acme" {
		t.Fatalf("ignoreTerms not decoded: %+v", update)
	}
	if update.ServerOptOut == nil || !(*update.ServerOptOut)["local"] {
		t.Fatalf("serverOptOut not decoded: %+v", update)
	}
	if update.ModelDir == nil || *update.ModelDir != "/tmp/model" {
		t.Fatalf("modelDir not decoded: %+v", update)
	}
	if update.Kinds == nil || update.Kinds["EMAIL"] {
		t.Fatalf("kinds not decoded: %+v", update)
	}

	// 只有 enabled 的正文，其余字段必须留空。
	empty := &privacyRuntimeStub{}
	if _, err := Dispatch(context.Background(), empty, Request{
		Method: http.MethodPost, Path: PrivacyPath, Body: []byte(`{"enabled":false}`),
	}); err != nil {
		t.Fatal(err)
	}
	if empty.update.Enabled == nil || *empty.update.Enabled {
		t.Fatalf("enabled not decoded: %+v", empty.update)
	}
	if empty.update.Threshold != nil || empty.update.IgnoreTerms != nil || empty.update.ServerOptOut != nil ||
		empty.update.ModelDir != nil || empty.update.Kinds != nil {
		t.Fatalf("absent fields must stay nil so the app keeps existing values: %+v", empty.update)
	}
}

// TestDispatchPrivacyRejectsBadBodies 覆盖两类正文错误：非法 JSON 与非法预览动作
// 都必须是 validation 错误，而不是被当成成功。
func TestDispatchPrivacyRejectsBadBodies(t *testing.T) {
	tests := []struct {
		name string
		req  Request
		code string
	}{
		{"settings not json", Request{Method: http.MethodPost, Path: PrivacyPath, Body: []byte(`{`)}, "INVALID_ARGUMENT"},
		{"preview not json", Request{Method: http.MethodPost, Path: PrivacyPreviewPath, Body: []byte(`nope`)}, "INVALID_ARGUMENT"},
		{"preview bad action", Request{Method: http.MethodPost, Path: PrivacyPreviewPath, Body: []byte(`{"action":"inspect","text":"x"}`)}, "INVALID_ARGUMENT"},
		{"records bad limit", Request{Method: http.MethodGet, Path: PrivacyRecordsPath, Query: map[string][]string{"limit": {"0"}}}, "INVALID_LIMIT"},
		{"records limit too large", Request{Method: http.MethodGet, Path: PrivacyRecordsPath, Query: map[string][]string{"limit": {"100000"}}}, "INVALID_LIMIT"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := test.req
			if request.Query != nil {
				values := make(map[string][]string, len(request.Query))
				for key, value := range request.Query {
					values[key] = value
				}
				request.Query = values
			}
			_, err := Dispatch(context.Background(), &privacyRuntimeStub{}, request)
			toolErr, ok := err.(*app.ToolError)
			if !ok || toolErr.Code != test.code {
				t.Fatalf("expected %s, got %v", test.code, err)
			}
		})
	}
}

// TestDispatchPrivacyPreviewAndActions 覆盖预览、轮换、记录与清空四条写/读路由。
func TestDispatchPrivacyPreviewAndActions(t *testing.T) {
	runtime := &privacyRuntimeStub{}
	result, err := Dispatch(context.Background(), runtime, Request{
		Method: http.MethodPost, Path: PrivacyPreviewPath, Body: []byte(`{"action":"Mask","text":"a@b.c"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.previewAct != "mask" || runtime.previewText != "a@b.c" || result["action"] != "mask" {
		t.Fatalf("preview route = action %q text %q result %#v", runtime.previewAct, runtime.previewText, result)
	}

	unmask := &privacyRuntimeStub{}
	if _, err := Dispatch(context.Background(), unmask, Request{
		Method: http.MethodPost, Path: PrivacyPreviewPath, Body: []byte(`{"action":"unmask","text":"x"}`),
	}); err != nil || unmask.previewAct != "unmask" {
		t.Fatalf("unmask route = action %q err %v", unmask.previewAct, err)
	}

	rotate := &privacyRuntimeStub{}
	if _, err := Dispatch(context.Background(), rotate, Request{Method: http.MethodPost, Path: PrivacyRotatePath}); err != nil || rotate.rotateCalls != 1 {
		t.Fatalf("rotate route = calls %d err %v", rotate.rotateCalls, err)
	}

	records := &privacyRuntimeStub{}
	if _, err := Dispatch(context.Background(), records, Request{
		Method: http.MethodGet, Path: PrivacyRecordsPath, Query: map[string][]string{"limit": {"25"}},
	}); err != nil || records.recordLimit != 25 {
		t.Fatalf("records route = limit %d err %v", records.recordLimit, err)
	}

	clear := &privacyRuntimeStub{}
	if _, err := Dispatch(context.Background(), clear, Request{Method: http.MethodPost, Path: PrivacyRecordsClearPath}); err != nil || clear.clearCalls != 1 {
		t.Fatalf("clear route = calls %d err %v", clear.clearCalls, err)
	}
}

// TestDispatchPrivacyUnsupportedRuntime 断言没有隐私能力的 runtime 明确返回
// not_found，而不是静默当作成功。
func TestDispatchPrivacyUnsupportedRuntime(t *testing.T) {
	plain := &runtimeStub{}
	for _, request := range []Request{
		{Method: http.MethodGet, Path: PrivacyPath},
		{Method: http.MethodPost, Path: PrivacyPath, Body: []byte(`{}`)},
		{Method: http.MethodPost, Path: PrivacyPreviewPath, Body: []byte(`{"action":"mask","text":"x"}`)},
		{Method: http.MethodPost, Path: PrivacyRotatePath},
		{Method: http.MethodGet, Path: PrivacyRecordsPath},
		{Method: http.MethodPost, Path: PrivacyRecordsClearPath},
	} {
		_, err := Dispatch(context.Background(), plain, request)
		toolErr, ok := err.(*app.ToolError)
		if !ok || toolErr.Code != "PRIVACY_UNSUPPORTED" || toolErr.Category != "not_found" {
			t.Fatalf("%s %s: expected PRIVACY_UNSUPPORTED, got %v", request.Method, request.Path, err)
		}
	}
}

// TestPrivacyDownloadRoutes 覆盖模型下载的三种语义：GET 看进度、POST 开始、
// DELETE 取消，且都走同一条路由。
func TestPrivacyDownloadRoutes(t *testing.T) {
	stub := &privacyRuntimeStub{}
	for _, tc := range []struct {
		method string
		want   string
	}{
		{http.MethodGet, "status"},
		{http.MethodPost, "start"},
		{http.MethodDelete, "cancel"},
	} {
		stub.downloadAct = ""
		if _, err := Dispatch(context.Background(), stub, Request{Method: tc.method, Path: PrivacyDownloadPath}); err != nil {
			t.Fatalf("%s %s: %v", tc.method, PrivacyDownloadPath, err)
		}
		if stub.downloadAct != tc.want {
			t.Fatalf("%s mapped to %q, want %q", tc.method, stub.downloadAct, tc.want)
		}
	}
	// 其它方法不收。
	if _, err := Dispatch(context.Background(), stub, Request{Method: http.MethodPut, Path: PrivacyDownloadPath}); err == nil {
		t.Fatal("PUT must not be accepted on the download route")
	}
}
