package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/auth"
	"github.com/uvwt/agentdock/internal/runtimeapi"
)

// tmp 文件柜路由必须走与其它 runtime 路由相同的鉴权守卫：回环/本机+Bearer
// 之外的请求一律拒绝，且被拒请求不产生删除副作用。
func TestRuntimeTmpFilesRequiresSameAuthGuard(t *testing.T) {
	cfg := testConfig(t)
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	handler := runtimeAPIHandler(runtime, cfg, auth.NewOAuthStore())

	tmpDir := filepath.Join(cfg.AgentDockHome, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(tmpDir, "command-output-keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 外部对端点（公网 Host + 非回环来源）：守卫在业务逻辑前拒绝。
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		target := runtimeapi.TmpFilesPath + "?name=command-output-keep.txt"
		req := httptest.NewRequest(method, "http://attacker.example"+target, nil)
		req.RemoteAddr = "192.0.2.1:12345"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s external: status=%d body=%s, want 403", method, response.Code, response.Body.String())
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("rejected delete must not remove file: %v", err)
	}

	// 本机合法请求：列表可达，删除生效（证明注册的路由确实通到业务层）。
	req := newLocalRuntimeRequest(http.MethodGet, runtimeapi.TmpFilesPath, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("local list: status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		OK         bool `json:"ok"`
		TotalCount int  `json:"total_count"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || !body.OK || body.TotalCount != 1 {
		t.Fatalf("local list body = %s (err=%v)", response.Body.String(), err)
	}

	req = newLocalRuntimeRequest(http.MethodDelete, runtimeapi.TmpFilesPath+"?name=command-output-keep.txt", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("local delete: status=%d body=%s", response.Code, response.Body.String())
	}
	if _, err := os.Stat(keep); !os.IsNotExist(err) {
		t.Fatalf("local delete should remove file, stat err = %v", err)
	}

	// 方法错误走既有 405 形状（Allow 头来自 runtimeapi 同一份契约）。
	req = newLocalRuntimeRequest(http.MethodPost, runtimeapi.TmpFilesPath, strings.NewReader("{}"))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST list: status=%d body=%s, want 405", response.Code, response.Body.String())
	}
	if allow := response.Header().Get("Allow"); allow != "GET, DELETE" {
		t.Fatalf("Allow = %q, want GET, DELETE", allow)
	}
}
