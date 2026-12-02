package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/auth"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/runtimeapi"
)

func registerRuntimeAPI(mux *http.ServeMux, runtime runtimeapi.Runtime, cfg config.Config, oauthStore *auth.OAuthStore) {
	h := runtimeAPIHandler(runtime, cfg, oauthStore)
	mux.HandleFunc("/internal/runtime/status", h)
	mux.HandleFunc("/internal/runtime/config", h)
	mux.HandleFunc("/internal/runtime/config/restart", h)
	mux.HandleFunc(runtimeapi.ToolProfilesPath, h)
	mux.HandleFunc("/internal/runtime/analytics", h)
	mux.HandleFunc(runtimeapi.CallAnalyticsPath, h)
	mux.HandleFunc("/internal/runtime/events", h)
	mux.HandleFunc("/internal/runtime/alerts", h)
	mux.HandleFunc("/internal/runtime/overview", h)
	mux.HandleFunc("/internal/runtime/diagnostics", h)
	mux.HandleFunc("/internal/runtime/catalog", h)
	mux.HandleFunc("/internal/runtime/traces", h)
	mux.HandleFunc("/internal/runtime/traces/detail", h)
	mux.HandleFunc("/internal/runtime/traces/image", h)
	mux.HandleFunc("/internal/runtime/traces/export", h)
	mux.HandleFunc("/internal/runtime/network", h)
	mux.HandleFunc("/internal/runtime/network/detail", h)
	mux.HandleFunc("/internal/runtime/file-changes", h)
	mux.HandleFunc("/internal/runtime/artifacts", h)
	mux.HandleFunc("/internal/runtime/artifacts/", h)
	mux.HandleFunc("/internal/runtime/capabilities", h)
	mux.HandleFunc("/internal/runtime/skills", h)
	mux.HandleFunc("/internal/runtime/skills/", h)
	mux.HandleFunc("/internal/runtime/plugins", h)
	mux.HandleFunc("/internal/runtime/plugins/", h)
	mux.HandleFunc("/internal/runtime/tasks", h)
	mux.HandleFunc("/internal/runtime/tasks/", h)
	mux.HandleFunc("/internal/runtime/evolve", h)
	mux.HandleFunc(runtimeapi.ResourceLibraryPath, h)
	mux.HandleFunc("/internal/runtime/mcp", h)
	mux.HandleFunc("/internal/runtime/mcp/", h)
	mux.HandleFunc("/internal/runtime/manual-llm", h)
	mux.HandleFunc("/internal/runtime/manual-llm/", h)
	mux.HandleFunc(runtimeapi.PrivacyPath, h)
	mux.HandleFunc(runtimeapi.PrivacyDownloadPath, h)
	mux.HandleFunc(runtimeapi.PrivacyPath+"/", h)
	mux.HandleFunc("/internal/runtime/remote", h)
	mux.HandleFunc("/internal/runtime/remote/", h)
}

func runtimeAPIHandler(runtime runtimeapi.Runtime, cfg config.Config, oauthStore *auth.OAuthStore) http.HandlerFunc {
	authorizer := auth.Bearer{Token: cfg.AuthToken}
	authRequired := cfg.AuthRequired()
	return func(w http.ResponseWriter, r *http.Request) {
		if !runtimeapi.MethodAllowed(r.Method, r.URL.Path) {
			w.Header().Set("Allow", runtimeapi.AllowHeader(r.URL.Path))
			writeRuntimeAPIError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
			return
		}
		staticOK := cfg.AuthToken != "" && authorizer.Authorized(r)
		oauthOK := authorizedOAuth(r, cfg, oauthStore)
		if !authRequired {
			// 配置了公网地址却没有任何认证：所有无凭证请求一律拒绝，即便
			// 看起来来自本机回环（隧道终止 TLS 后正是这种形态）。
			if strings.TrimSpace(cfg.OAuthServerURL) != "" {
				writeRuntimeAPIError(w, http.StatusForbidden, "AUTH_REQUIRED_FOR_PUBLIC_EXPOSURE", "authentication is required when a public server URL is configured")
				return
			}
			if !isDirectLoopbackRequest(r) {
				writeRuntimeAPIError(w, http.StatusForbidden, "LOCAL_ACCESS_REQUIRED", "runtime API requires local access or authentication")
				return
			}
		}
		if authRequired && !staticOK && !oauthOK {
			setBearerChallenge(w, cfg, r, strings.TrimSpace(r.Header.Get("Authorization")) != "")
			writeRuntimeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "unauthorized")
			return
		}
		// 带凭证的请求同样要校验 Host/Origin，防御 DNS rebinding 与跨站写入。
		if authRequired && !validateRuntimeRequestOriginAndHost(r, cfg) {
			writeRuntimeAPIError(w, http.StatusForbidden, "LOCAL_ACCESS_REQUIRED", "runtime API request failed host/origin validation")
			return
		}
		// 带 JSON 请求体的管理端点强制 application/json，阻断 text/plain 等
		// 浏览器 CORS 简单请求跨域写入。放在业务逻辑之前，被拒请求不产生副作用。
		if requiresJSONContentType(r.Method, r.URL.Path) {
			mediaType, _, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if parseErr != nil || !strings.EqualFold(mediaType, "application/json") {
				writeRuntimeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "content-type must be application/json")
				return
			}
		}

		body, err := runtimeRequestBody(r)
		if err != nil {
			writeRuntimeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "failed to read runtime request body")
			return
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && runtimeapi.IsArtifactContentPath(r.URL.Path) {
			serveRuntimeArtifactContent(w, r, runtime)
			return
		}
		if r.Method == http.MethodGet && isRuntimeEventsPath(r.URL.Path) {
			// SSE 事件流是长连接：不能套 Dispatch 的超时上下文，也不能走 JSON 写出。
			subscriber, ok := runtime.(runtimeEventSubscriber)
			if !ok {
				writeRuntimeAPIError(w, http.StatusNotFound, "EVENTS_UNSUPPORTED", "runtime does not support the event stream")
				return
			}
			streamRuntimeEvents(w, r, subscriber)
			return
		}
		timeout := 8 * time.Second
		// install_prepare 要在同一次控制请求里下载有上限的 ZIP。沿用 Skill 下载的两分钟预算；
		// 超时、断网和摘要失败都直接返回，不转入后台补装。
		if strings.TrimSuffix(r.URL.Path, "/") == runtimeapi.ResourceLibraryPath {
			timeout = 2 * time.Minute
		} else if strings.TrimSuffix(r.URL.Path, "/") == "/internal/runtime/remote/tunnel" {
			// tunnel configure 由独立 CLI 进程执行，quick/named 首次配置可能
			// 需要下载 cloudflared 组件，沿用资源库的两分钟预算。
			timeout = 2 * time.Minute
		} else if runtimeapi.IsArtifactPublishPath(r.Method, r.URL.Path) {
			timeout = 30 * time.Second
		} else if r.Method == http.MethodPost {
			// Plugin staging and MCP discovery can outlast the regular control-plane deadline.
			// Leave time for the development proxy to relay the response before its 30s deadline.
			switch strings.TrimSuffix(r.URL.Path, "/") {
			case "/internal/runtime/plugins":
				timeout = 25 * time.Second
			case "/internal/runtime/mcp":
				var request struct {
					Action string `json:"action"`
				}
				if json.Unmarshal(body, &request) == nil {
					switch strings.ToLower(strings.TrimSpace(request.Action)) {
					case "refresh", "authorize":
						timeout = 25 * time.Second
					}
				}
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		result, err := runtimeapi.Dispatch(ctx, runtime, runtimeapi.Request{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.Query(),
			Body:   body,
		})
		if err != nil {
			writeRuntimeAPIHandlerError(w, err)
			return
		}
		if r.Method == http.MethodPost && strings.TrimSuffix(r.URL.Path, "/") == "/internal/runtime/mcp" && result["authorization_url"] != nil {
			w.Header().Set("Cache-Control", "no-store")
		}
		writeJSON(w, result)
	}
}

// jsonBodyPostEndpoints are the management POST endpoints that accept a JSON
// body. They require Content-Type: application/json so browsers cannot trigger
// them as CORS "simple requests" (text/plain, form-urlencoded, multipart).
var jsonBodyPostEndpoints = map[string]struct{}{
	"/internal/runtime/mcp":                {},
	"/internal/runtime/plugins":            {},
	"/internal/runtime/mcp/oauth/callback": {},
	"/internal/runtime/evolve":             {},
	"/internal/runtime/config":             {},
	runtimeapi.ToolProfilesPath:            {},
	"/internal/runtime/manual-llm/cancel":  {},
	"/internal/runtime/manual-llm/toggle":  {},
	// 隐私设置会改变此后所有出站调用的脱敏行为，预览与轮换同样只接受
	// JSON 正文，一并纳入强制范围。
	runtimeapi.PrivacyPath:                {},
	runtimeapi.PrivacyPreviewPath:         {},
	runtimeapi.PrivacyRotatePath:          {},
	runtimeapi.PrivacyRecordsClearPath:    {},
	"/internal/runtime/remote/token":      {},
	"/internal/runtime/remote/nexus/pair": {},
	// 解绑与切换默认都带 {id} 请求体，同样必须强制 JSON 正文，
	// 否则请求体不会被读取，界面会以为「什么都没发生」。
	"/internal/runtime/remote/nexus/unpair": {},
	"/internal/runtime/remote/nexus/use":    {},
	"/internal/runtime/remote/tunnel":       {},
	runtimeapi.ResourceLibraryPath:          {},
}

func requiresJSONContentType(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	cleanPath := strings.TrimSuffix(path, "/")
	if _, ok := jsonBodyPostEndpoints[cleanPath]; ok {
		return true
	}
	// 任务写操作与发布物延期同样以 JSON 为请求体，一并纳入强制范围。
	return runtimeapi.IsTaskActionsPath(cleanPath) || runtimeapi.IsArtifactExtendPath(cleanPath)
}

func runtimeRequestBody(r *http.Request) ([]byte, error) {
	cleanPath := strings.TrimSuffix(r.URL.Path, "/")
	if runtimeapi.IsArtifactPublishPath(r.Method, cleanPath) {
		return io.ReadAll(io.LimitReader(r.Body, runtimeapi.MaxArtifactPublishBodyBytes+1))
	}
	// 需要读 JSON 体的路由与强制 Content-Type 的路由是同一集合，避免两份清单漂移。
	if !requiresJSONContentType(r.Method, cleanPath) {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(r.Body, 64*1024+1))
}

func serveRuntimeArtifactContent(w http.ResponseWriter, r *http.Request, runtime runtimeapi.Runtime) {
	id, ok := runtimeapi.ArtifactContentID(r.URL.Path)
	if !ok {
		writeRuntimeAPIError(w, http.StatusNotFound, "NOT_FOUND", "runtime API route not found")
		return
	}
	contentRuntime, ok := runtime.(runtimeapi.ArtifactContentRuntime)
	if !ok {
		writeRuntimeAPIError(w, http.StatusNotFound, "ARTIFACT_CONTENT_UNSUPPORTED", "runtime does not expose artifact content")
		return
	}
	meta, file, err := contentRuntime.RuntimeArtifactOpen(id)
	if err != nil {
		writeRuntimeAPIHandlerError(w, err)
		return
	}
	defer file.Close()

	mimeType := strings.TrimSpace(meta.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	mediaType, _, parseErr := mime.ParseMediaType(strings.ToLower(mimeType))
	if parseErr != nil {
		mediaType = strings.ToLower(mimeType)
	}
	download := r.URL.Query().Get("download") == "1"
	disposition := "attachment"
	if !download && isSafeInlineArtifactMedia(mediaType) {
		disposition = "inline"
	}

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": meta.Filename}))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !download && mediaType == "application/pdf" {
		// PDF 插件在 sandbox 下无法渲染；禁止外部嵌套的同时允许同源内联查看。
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
	} else {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	}
	http.ServeContent(w, r, meta.Filename, meta.CreatedAt, file)
}

func isSafeInlineArtifactMedia(mediaType string) bool {
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") {
		return true
	}
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "image/x-icon", "image/vnd.microsoft.icon", "application/pdf", "text/plain":
		return true
	default:
		return false
	}
}

func writeRuntimeAPIHandlerError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		writeRuntimeAPIError(w, 499, "REQUEST_CANCELED", "request canceled")
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		writeRuntimeAPIError(w, http.StatusGatewayTimeout, "RUNTIME_API_TIMEOUT", "request timed out")
		return
	}
	var toolErr *app.ToolError
	if errors.As(err, &toolErr) {
		status := http.StatusInternalServerError
		switch toolErr.Category {
		case "validation":
			status = http.StatusBadRequest
		case "not_found":
			status = http.StatusNotFound
		case "conflict":
			// 非法状态迁移与并发写冲突都是“与当前状态不一致”：
			// 409 让客户端知道刷新任务状态后才能重试。
			status = http.StatusConflict
		}
		writeRuntimeAPIError(w, status, toolErr.Code, toolErr.Message)
		return
	}
	writeRuntimeAPIError(w, http.StatusInternalServerError, "RUNTIME_API_ERROR", err.Error())
}

func writeRuntimeAPIError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": code, "error": message}); err != nil && !isClientDisconnectError(err) {
		slog.Warn("write runtime API error response failed", "status", status, "code", code, "error", err)
	}
}
