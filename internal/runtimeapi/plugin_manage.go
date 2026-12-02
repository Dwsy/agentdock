package runtimeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/uvwt/agentdock/internal/app"
	toolplugin "github.com/uvwt/agentdock/internal/tool/plugin"
)

func dispatchRuntimePluginManage(ctx context.Context, runtime Runtime, body []byte) (map[string]any, error) {
	manager, ok := runtime.(PluginManageRuntime)
	if !ok {
		return nil, &app.ToolError{Code: "PLUGIN_MANAGE_UNSUPPORTED", Message: "runtime does not support Plugin management", Category: "not_found"}
	}
	if len(body) > 64*1024 {
		return nil, &app.ToolError{Code: "INVALID_ARGUMENT", Message: "Plugin request body is too large", Category: "validation"}
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var request *toolplugin.ManageRequest
	var extra any
	if err := decoder.Decode(&request); err != nil || request == nil || decoder.Decode(&extra) != io.EOF {
		return nil, &app.ToolError{Code: "INVALID_ARGUMENT", Message: "request body must be one valid Plugin management object", Category: "validation"}
	}
	action := strings.ToLower(strings.TrimSpace(request.Action))
	switch action {
	case "validate", "install", "update", "enable", "disable", "remove":
	default:
		return nil, &app.ToolError{Code: "INVALID_ACTION", Message: "Plugin action is not available through the Runtime API", Category: "validation"}
	}
	args := map[string]any{"action": action}
	for field, value := range map[string]string{
		"source": request.Source, "name": request.Name, "review_token": request.ReviewToken, "data_policy": request.DataPolicy,
	} {
		if value != "" {
			args[field] = value
		}
	}
	if request.Enabled != nil {
		args["enabled"] = *request.Enabled
	}
	result, err := manager.RuntimePluginManage(ctx, args)
	return map[string]any(result), err
}
