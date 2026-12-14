package runtimeapi

import (
	"net/http"
	"strings"
)

// MCPCaptureBodyPolicy applies before saving a Runtime exchange. Management
// requests can contain scoped env values and responses can carry OAuth URLs.
func MCPCaptureBodyPolicy(method, path string) (hideRequest, hideResponse bool) {
	if !strings.EqualFold(strings.TrimSpace(method), http.MethodPost) {
		return false, false
	}
	switch strings.TrimSuffix(strings.TrimSpace(path), "/") {
	case "/internal/runtime/mcp", ArtifactRelayPath:
		return true, true
	case "/internal/runtime/mcp/oauth/callback":
		return true, false
	default:
		return false, false
	}
}
