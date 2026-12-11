package runtimeapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/uvwt/agentdock/internal/app"
)

type tmpFilesRuntimeStub struct {
	runtimeStub
	listName    string
	previewName string
	deleteName  string
	cleanup     bool
}

func (r *tmpFilesRuntimeStub) RuntimeTmpFiles(context.Context) (app.Result, error) {
	return app.Result{"ok": true, "files": []any{}, "total_count": 0, "total_bytes": int64(0), "truncated": false}, nil
}

func (r *tmpFilesRuntimeStub) RuntimeTmpFilePreview(name string) (app.Result, error) {
	r.previewName = name
	return app.Result{"ok": true, "name": name, "content": "hello"}, nil
}

func (r *tmpFilesRuntimeStub) RuntimeTmpFileDelete(name string) (app.Result, error) {
	r.deleteName = name
	return app.Result{"ok": true, "action": "delete", "name": name}, nil
}

func (r *tmpFilesRuntimeStub) RuntimeTmpFileCleanupExpired(context.Context) (app.Result, error) {
	r.cleanup = true
	return app.Result{"ok": true, "deleted": 0, "freed_bytes": 0}, nil
}

func TestTmpFilesMethodContract(t *testing.T) {
	tests := []struct {
		method string
		path   string
		allow  string
		ok     bool
	}{
		{"GET", TmpFilesPath, "GET, DELETE", true},
		{"DELETE", TmpFilesPath, "GET, DELETE", true},
		{"POST", TmpFilesPath, "GET, DELETE", false},
		{"GET", TmpFilePreviewPath, "GET", true},
		{"DELETE", TmpFilePreviewPath, "GET", false},
		{"POST", TmpFileCleanupExpiredPath, "POST", true},
		{"GET", TmpFileCleanupExpiredPath, "POST", false},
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

func TestDispatchTmpFiles(t *testing.T) {
	runtime := &tmpFilesRuntimeStub{}

	list, err := Dispatch(context.Background(), runtime, Request{Method: http.MethodGet, Path: TmpFilesPath})
	if err != nil {
		t.Fatal(err)
	}
	if list["total_count"] != 0 {
		t.Fatalf("list = %#v", list)
	}

	preview, err := Dispatch(context.Background(), runtime, Request{
		Method: http.MethodGet, Path: TmpFilePreviewPath,
		Query: url.Values{"name": {"command-output-a.txt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.previewName != "command-output-a.txt" || preview["content"] != "hello" {
		t.Fatalf("preview name=%q result=%#v", runtime.previewName, preview)
	}

	deleted, err := Dispatch(context.Background(), runtime, Request{
		Method: http.MethodDelete, Path: TmpFilesPath,
		Query: url.Values{"name": {"notes.txt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.deleteName != "notes.txt" || deleted["action"] != "delete" {
		t.Fatalf("delete name=%q result=%#v", runtime.deleteName, deleted)
	}

	if _, err := Dispatch(context.Background(), runtime, Request{
		Method: http.MethodPost, Path: TmpFileCleanupExpiredPath,
	}); err != nil {
		t.Fatal(err)
	}
	if !runtime.cleanup {
		t.Fatal("cleanup should have been called")
	}
}

func TestDispatchTmpFilesRequiresNameAndCapability(t *testing.T) {
	runtime := &tmpFilesRuntimeStub{}

	_, err := Dispatch(context.Background(), runtime, Request{Method: http.MethodGet, Path: TmpFilePreviewPath})
	if err == nil {
		t.Fatal("preview without name must fail")
	}
	var toolErr *app.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "TMP_FILE_NAME_REQUIRED" {
		t.Fatalf("err = %v, want TMP_FILE_NAME_REQUIRED", err)
	}

	_, err = Dispatch(context.Background(), runtime, Request{Method: http.MethodDelete, Path: TmpFilesPath})
	if err == nil || !errors.As(err, &toolErr) || toolErr.Code != "TMP_FILE_NAME_REQUIRED" {
		t.Fatalf("delete without name err = %v, want TMP_FILE_NAME_REQUIRED", err)
	}

	// 不实现 TmpFilesRuntime 的旧替身明确报不支持，不静默当空成功。
	_, err = Dispatch(context.Background(), &runtimeStub{}, Request{Method: http.MethodGet, Path: TmpFilesPath})
	if err == nil || !errors.As(err, &toolErr) || toolErr.Code != "TMP_FILES_UNSUPPORTED" {
		t.Fatalf("unsupported err = %v, want TMP_FILES_UNSUPPORTED", err)
	}
}
