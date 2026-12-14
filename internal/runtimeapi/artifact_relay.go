package runtimeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/uvwt/agentdock/internal/app"
)

// ArtifactRelayPath is private to runtime.request; the Core HTTP mux never exposes it.
const ArtifactRelayPath = "/internal/runtime/artifact-relay"

type artifactRelayRuntime interface {
	RuntimeArtifactRelay(context.Context, string, app.ArtifactRelayInput) (app.Result, error)
}

// DispatchArtifactRelay decodes one bounded part from an authenticated device bridge.
func DispatchArtifactRelay(ctx context.Context, runtime Runtime, owner string, request Request) (map[string]any, error) {
	if request.Method != http.MethodPost || len(request.Body) > (app.ArtifactRelayPartLimit+2)/3*4+4096 {
		return nil, &app.ToolError{Code: "NEXUS_UPLOAD_REQUEST_INVALID", Message: "invalid upload relay request", Category: "validation"}
	}
	relay, ok := runtime.(artifactRelayRuntime)
	if !ok {
		return nil, &app.ToolError{Code: "NEXUS_UPLOAD_UNSUPPORTED", Message: "node does not support upload relay", Category: "not_found"}
	}
	var input app.ArtifactRelayInput
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, &app.ToolError{Code: "NEXUS_UPLOAD_REQUEST_INVALID", Message: "invalid upload relay data", Category: "validation"}
	}
	result, err := relay.RuntimeArtifactRelay(ctx, owner, input)
	return map[string]any(result), err
}
