package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/uvwt/agentdock-protocol/mcpapps"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/buildinfo"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/observability"
	"github.com/uvwt/agentdock/internal/tool/coderun"
	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
)

type Server struct {
	runtime      *app.Runtime
	cfg          config.Config
	sdk          *mcpsdk.Server
	httpHandler  http.Handler
	descriptors  map[string]map[string]any
	contractHash string
}

func NewServer(runtime *app.Runtime, cfg config.Config) *Server {
	server := &Server{runtime: runtime, cfg: cfg}
	serverOptions := &mcpsdk.ServerOptions{
		Capabilities: &mcpsdk.ServerCapabilities{},
		Instructions: serverInstructions(cfg.NexusEndpoint != ""),
	}
	server.sdk = mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: config.ServerName, Version: buildinfo.Version},
		serverOptions,
	)
	if runtime != nil {
		server.sdk.AddReceivingMiddleware(resolveLegacyCommandName, server.filterToolList)
		server.registerAppResources()
		definitions := runtime.AvailableToolDefinitions()
		for _, definition := range definitions {
			server.registerTool(definition)
		}
		descriptors := toolDescriptors(definitions, cfg.MCPAppsMode)
		server.contractHash = hashToolDescriptors(descriptors)
		server.descriptors = make(map[string]map[string]any, len(descriptors))
		for i, def := range definitions {
			server.descriptors[def.Name] = descriptors[i]
		}
	}
	server.httpHandler = mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server.sdk },
		&mcpsdk.StreamableHTTPOptions{
			// 仅在显式配置公网 URL 且启用认证时放宽 SDK 的 localhost Host 校验。
			// 反代或 Tunnel 会保留公网 Host，入口仍由静态 Token 或 OAuth resource 绑定保护。
			DisableLocalhostProtection:   cfg.OAuthServerURL != "" && cfg.AuthRequired(),
			Stateless:                    true,
			JSONResponse:                 true,
			MaxRequestBodyBytes:          1 << 20,
			PropagateRequestCancellation: true,
		},
	)
	return server
}

// Resolve old calls before the SDK looks up the public descriptor. Dynamic MCP
// names live inside mcp_tool_call arguments and pass through unchanged.
func resolveLegacyCommandName(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
		if method == "tools/call" {
			if call, ok := request.(*mcpsdk.CallToolRequest); ok && call.Params != nil {
				call.Params.Name = toolcommand.CanonicalToolName(call.Params.Name)
			}
		}
		return next(ctx, method, request)
	}
}

func (s *Server) filterToolList(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, request)
		if list, ok := result.(*mcpsdk.ListToolsResult); ok && err == nil {
			names := s.ToolNames()
			list.Tools = slices.DeleteFunc(list.Tools, func(tool *mcpsdk.Tool) bool {
				return !slices.Contains(names, tool.Name)
			})
		}
		return result, err
	}
}

func (s *Server) AgentDockContext(ctx context.Context) (app.Result, error) {
	return s.runtime.AgentDockContext(ctx)
}

// AgentDockLocalContext 为 Nexus Bridge 私有操作提供节点本地 Context，
// 返回结构沿用 agentdock_context 的标准工具结果 envelope。
func (s *Server) AgentDockLocalContext(ctx context.Context) (map[string]any, error) {
	if s == nil || s.runtime == nil {
		return nil, errors.New("AgentDock runtime is not initialized")
	}
	result, err := s.runtime.AgentDockLocalContext(ctx)
	return toolEnvelope("agentdock_context", result, err), nil
}

func (s *Server) ToolNames() []string {
	if s == nil || s.runtime == nil {
		return nil
	}
	return s.runtime.ToolNames()
}

func (s *Server) ToolContractHash() string {
	_, _, hash := s.ToolContract()
	return hash
}

func (s *Server) ToolDescriptors() []map[string]any {
	if s == nil || s.runtime == nil {
		return nil
	}
	return s.toolDescriptors(s.ToolNames())
}

// ToolContract returns a single snapshot for the Nexus handshake.
func (s *Server) ToolContract() ([]string, []map[string]any, string) {
	if s == nil || s.runtime == nil {
		return nil, nil, ""
	}
	names := s.ToolNames()
	descriptors := s.toolDescriptors(names)
	hash := s.contractHash
	if len(names) != len(s.descriptors) {
		hash = hashToolDescriptors(descriptors)
	}
	return names, descriptors, hash
}

func (s *Server) toolDescriptors(names []string) []map[string]any {
	descriptors := make([]map[string]any, 0, len(names))
	for _, name := range names {
		descriptors = append(descriptors, maps.Clone(s.descriptors[name]))
	}
	return descriptors
}

func hashToolDescriptors(descriptors []map[string]any) string {
	encoded, err := json.Marshal(descriptors)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded))
}

func (s *Server) Invoke(ctx context.Context, name string, arguments map[string]any) (map[string]any, error) {
	if s == nil || s.runtime == nil {
		return nil, errors.New("AgentDock runtime is not initialized")
	}
	result, err := s.runtime.Call(ctx, name, arguments)
	return toolEnvelope(name, result, err), nil
}

func (s *Server) HTTPHandler() http.Handler {
	return s.httpHandler
}

func (s *Server) ServeStdio(in io.Reader, out io.Writer) error {
	if s == nil || s.sdk == nil {
		return errors.New("MCP server is not initialized")
	}
	// stdio 没有 HTTP 头，用固定标识区分本地管道调用。
	ctx := observability.WithUserAgent(context.Background(), "stdio")
	return s.sdk.Run(ctx, &mcpsdk.IOTransport{
		Reader: readCloser{Reader: in},
		Writer: writeCloser{Writer: out},
	})
}

func (s *Server) registerTool(def ToolDefinition) {
	meta := toolMetadata(def, s.cfg.MCPAppsMode)
	tool := &mcpsdk.Tool{
		Name:         def.Name,
		Title:        def.Title,
		Description:  def.Description,
		InputSchema:  def.InputSchema,
		OutputSchema: def.OutputSchema,
	}
	if def.Annotations != nil {
		tool.Annotations = &mcpsdk.ToolAnnotations{
			Title:           def.Annotations.Title,
			ReadOnlyHint:    def.Annotations.ReadOnlyHint,
			DestructiveHint: cloneBoolPointer(def.Annotations.DestructiveHint),
			IdempotentHint:  def.Annotations.IdempotentHint,
			OpenWorldHint:   cloneBoolPointer(def.Annotations.OpenWorldHint),
		}
	}
	if len(meta) > 0 {
		tool.Meta = mcpsdk.Meta(meta)
	}
	// 使用低层 AddTool：AgentDock 的参数校验、权限错误和结构化输出都由
	// Runtime 统一处理，SDK 只负责协议、会话与传输语义。
	s.sdk.AddTool(tool, func(ctx context.Context, request *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return s.callTool(ctx, def, request)
	})
}

func (s *Server) callTool(ctx context.Context, def ToolDefinition, request *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	name := def.Name
	arguments := map[string]any{}
	if request != nil && request.Params != nil && len(request.Params.Arguments) > 0 && string(request.Params.Arguments) != "null" {
		if err := json.Unmarshal(request.Params.Arguments, &arguments); err != nil {
			// 原始 JSON 尚未进入 Runtime，属于 MCP 协议层错误；不记录请求正文或解析错误内容。
			slog.Warn("mcp tool params invalid", "tool", name)
			return nil, &sdkjsonrpc.Error{Code: sdkjsonrpc.CodeInvalidParams, Message: "tool arguments must be a JSON object"}
		}
	}
	ctx = observability.WithSource(ctx, observability.SourceMCP)
	// 只在 /mcp 这条边界上挂脱敏，不放进 runtime.Call：run_code 内部的嵌套
	// 工具调用必须看到明文，脚本「读 → 算 → 写」的组合语义才能成立；只有整条
	// 脚本返回给客户端时才是出站边界。
	bridge := s.privacyBridge()
	if bridge != nil {
		// 客户端上一轮从结果里抄走的占位符可能回到这一轮参数里（file_edit 的
		// content、bash 的 cmd）。不先还原，占位符就会被当成真实内容写进文件。
		arguments = bridge.RestoreServerArgs(ctx, name, arguments)
	}
	result, err := s.runtime.Call(ctx, name, arguments)
	if bridge != nil {
		result, err = s.maskToolOutcome(ctx, bridge, name, result, err)
	}

	response, buildErr := buildCallToolResult(name, result, err)
	if buildErr != nil {
		return nil, buildErr
	}
	if meta := toolResultMetadata(def, arguments, s.cfg.MCPAppsMode); len(meta) > 0 {
		response.Meta = meta
	}
	if name == "view_image" && !response.IsError {
		meta := toolMetadata(def, s.cfg.MCPAppsMode)
		if meta["ui"] != nil {
			for _, content := range response.Content {
				if _, ok := content.(*mcpsdk.ImageContent); ok {
					// 只有当前模式实际启用 Image 卡片时才追加宿主确认提示；
					// 原图字节和结构化协议始终保持不变。
					response.Meta = mcpsdk.Meta(meta)
					response.Content = append(response.Content, &mcpsdk.TextContent{Text: mcpapps.ImageResultText})
					break
				}
			}
		}
	}
	return response, nil
}

// privacyBridge 返回当前 broker 的 /mcp 边界保护器。broker 随手动 LLM 桥接的
// 开关而重建，所以每次都从 runtime 现取，不缓存实例；隐私未配置时返回 nil，
// 等于不脱敏。
func (s *Server) privacyBridge() *manualllm.PrivacyBridge {
	if s == nil || s.runtime == nil {
		return nil
	}
	if broker := s.runtime.ManualLLM(); broker != nil {
		return broker.PrivacyBridge()
	}
	return nil
}

// maskToolOutcome 在结果进入协议层之前遮蔽敏感值：成功结果遮 result，失败调用
// 遮 error 消息与 ToolError.Details（命令输出和文件内容常原样嵌在错误里）。
//
// 遮蔽失败时的语义和 NexusBridge 不同，这里故意不照抄 fail-closed：
//
//   - 普通工具降级：换成一个不含原文的固定结果。MCP 服务器是无状态、可能被
//     整条工具链反复调用的边界，一次 read_file 遮蔽失败就打断整轮会话，代价
//     远大于收益，客户端可以按更小的范围重试。
//   - run_code 失败关闭：它的 result 是一个完整脚本返回值，降级就等于把整份
//     结果丢掉，比单次 read_file 失败严重得多，所以返回 MCP_PRIVACY_FAILED 让
//     调用方明确知道这次执行的结果不可用。
//
// 两种情况都不产生 JSON-RPC 协议错误：会话保持可用。
func (s *Server) maskToolOutcome(ctx context.Context, bridge *manualllm.PrivacyBridge, name string, result app.Result, callErr error) (app.Result, error) {
	withheld := func() (app.Result, error) {
		if name == coderun.ToolName {
			return nil, &app.ToolError{
				Code:     "MCP_PRIVACY_FAILED",
				Message:  "run_code result could not be protected by privacy masking",
				Category: "privacy",
				Details:  map[string]any{"reason": "privacy masking failed"},
			}
		}
		return nil, &app.ToolError{
			Code:      "PRIVACY_MASK_FAILED",
			Message:   "tool result withheld because privacy masking failed",
			Category:  "privacy",
			Retryable: true,
			Details:   map[string]any{"reason": "privacy masking failed"},
		}
	}
	if callErr != nil {
		message := callErr.Error()
		var details map[string]any
		var toolErr *app.ToolError
		if errors.As(callErr, &toolErr) {
			details = toolErr.Details
		}
		maskedMessage, maskedDetails, maskErr := bridge.MaskServerErrorFields(ctx, name, message, details)
		if maskErr != nil {
			slog.Error("mcp tool error could not be masked", "tool", name, "code", "PRIVACY_MASK_FAILED")
			return withheld()
		}
		return result, withMaskedMessage(callErr, maskedMessage, maskedDetails)
	}
	if result == nil {
		return result, nil
	}
	payload, imageInternals := splitImageInternals(result)
	masked, maskErr := bridge.MaskServerResult(ctx, name, payload)
	if maskErr != nil {
		slog.Error("mcp tool result could not be masked", "tool", name, "code", "PRIVACY_MASK_FAILED")
		return withheld()
	}
	for key, value := range imageInternals {
		masked[key] = value
	}
	return app.Result(masked), nil
}

// splitImageInternals 把 view_image 的图片字节与 MIME 拆出去。base64 不是文本：
// 占位符会把它改写成解不出来的字符串，图就烂了。这两个字段本来也会在
// buildCallToolResult 里被移出协议字段，只是原样带回。
func splitImageInternals(result app.Result) (app.Result, map[string]any) {
	internals := map[string]any{}
	payload := make(app.Result, len(result))
	for key, value := range result {
		if key == "_mcp_image_base64" || key == "_mcp_image_mime_type" {
			internals[key] = value
			continue
		}
		payload[key] = value
	}
	return payload, internals
}

// withMaskedMessage 用遮蔽后的消息和 details 重建错误，保留 code、category 与
// retryable，让客户端的错误分类不受脱敏影响。
func withMaskedMessage(cause error, message string, details map[string]any) error {
	var toolErr *app.ToolError
	if errors.As(cause, &toolErr) {
		masked := *toolErr
		masked.Message = message
		masked.Details = details
		return &masked
	}
	if message == cause.Error() {
		return cause
	}
	return errors.New(message)
}

func toolMetadata(def ToolDefinition, mode config.MCPAppsMode) map[string]any {
	meta := map[string]any{}
	ui := map[string]any{}
	if def.UIBinding != nil {
		if trigger, enabled := def.UIBinding.Trigger(mode); enabled && trigger.Action == "" {
			ui["resourceUri"] = def.UIBinding.ResourceURI
		}
	}
	if len(ui) > 0 {
		meta["ui"] = ui
	}
	if len(def.FileArgRewritePaths) > 0 {
		paths := append([]string(nil), def.FileArgRewritePaths...)
		meta["file_arg_rewrite_paths"] = paths
		meta["openai/fileParams"] = paths
	}
	if len(def.FileResultRewritePaths) > 0 {
		paths := append([]string(nil), def.FileResultRewritePaths...)
		meta["file_result_rewrite_paths"] = paths
		meta["openai/fileResultPaths"] = paths
		meta["openai/fileOutputs"] = paths
	}
	return meta
}

// Action-scoped Apps UI lives on the call result rather than the tool descriptor,
// so unrelated actions on the same action-based tool do not render a widget.
func toolResultMetadata(def ToolDefinition, arguments map[string]any, mode config.MCPAppsMode) mcpsdk.Meta {
	if def.UIBinding == nil {
		return nil
	}
	trigger, enabled := def.UIBinding.Trigger(mode)
	if !enabled || trigger.Action == "" {
		return nil
	}
	action, _ := arguments["action"].(string)
	if action != trigger.Action {
		return nil
	}
	return mcpsdk.Meta{"ui": map[string]any{"resourceUri": def.UIBinding.ResourceURI}}
}

func cloneBoolPointer(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

type readCloser struct{ io.Reader }

func (readCloser) Close() error { return nil }

type writeCloser struct{ io.Writer }

func (writeCloser) Close() error { return nil }

func toolDescriptors(definitions []ToolDefinition, mode config.MCPAppsMode) []map[string]any {
	descriptors := make([]map[string]any, 0, len(definitions))
	for _, def := range definitions {
		descriptor := map[string]any{
			"name":         def.Name,
			"title":        def.Title,
			"description":  def.Description,
			"inputSchema":  def.InputSchema,
			"outputSchema": def.OutputSchema,
		}
		if def.Annotations != nil {
			descriptor["annotations"] = map[string]any{
				"title": def.Annotations.Title, "readOnlyHint": def.Annotations.ReadOnlyHint,
				"destructiveHint": def.Annotations.DestructiveHint, "idempotentHint": def.Annotations.IdempotentHint,
				"openWorldHint": def.Annotations.OpenWorldHint,
			}
		}
		meta := toolMetadata(def, mode)
		if paths, ok := meta["file_arg_rewrite_paths"].([]string); ok {
			descriptor["file_arg_rewrite_paths"] = paths
		}
		if paths, ok := meta["file_result_rewrite_paths"].([]string); ok {
			descriptor["file_result_rewrite_paths"] = paths
		}
		if len(meta) > 0 {
			descriptor["_meta"] = meta
		}
		descriptors = append(descriptors, descriptor)
	}
	return descriptors
}

func buildCallToolResult(name string, result app.Result, callErr error) (*mcpsdk.CallToolResult, error) {
	if callErr != nil {
		payload := toolErrorPayload(name, callErr)
		return &mcpsdk.CallToolResult{
			IsError:           true,
			StructuredContent: payload,
			Content:           []mcpsdk.Content{&mcpsdk.TextContent{Text: pretty(payload)}},
		}, nil
	}
	if name == "view_image" && result != nil {
		if data, _ := result["_mcp_image_base64"].(string); data != "" {
			rawBytes, decodeErr := base64.StdEncoding.DecodeString(data)
			if decodeErr != nil {
				// Non-canonical base64 falls back to the SDK wire decoder to keep edge behavior identical.
				return unmarshalEnvelopeResult(toolEnvelope(name, result, nil))
			}
			mimeType, _ := result["_mcp_image_mime_type"].(string)
			clean := cloneWithoutInternalImage(result)
			return &mcpsdk.CallToolResult{
				IsError:           false,
				StructuredContent: clean,
				Content:           []mcpsdk.Content{&mcpsdk.ImageContent{Data: rawBytes, MIMEType: mimeType}},
			}, nil
		}
	}
	if name == "mcp_tool_call" {
		return unmarshalEnvelopeResult(dynamicMCPToolEnvelope(result))
	}
	var structured any
	if result != nil {
		structured = map[string]any(result)
	}
	return &mcpsdk.CallToolResult{
		IsError:           false,
		StructuredContent: structured,
		Content:           []mcpsdk.Content{&mcpsdk.TextContent{Text: pretty(structured)}},
	}, nil
}

func unmarshalEnvelopeResult(envelope map[string]any) (*mcpsdk.CallToolResult, error) {
	encoded, encodeErr := json.Marshal(envelope)
	if encodeErr != nil {
		return nil, fmt.Errorf("encode MCP tool result: %w", encodeErr)
	}
	var response mcpsdk.CallToolResult
	if decodeErr := json.Unmarshal(encoded, &response); decodeErr != nil {
		return nil, fmt.Errorf("decode MCP tool result: %w", decodeErr)
	}
	return &response, nil
}

func toolErrorPayload(name string, err error) map[string]any {
	payload := map[string]any{"tool": name, "error": err.Error()}
	var toolErr *app.ToolError
	if errors.As(err, &toolErr) {
		payload["code"] = toolErr.Code
		payload["category"] = toolErr.Category
		payload["retryable"] = toolErr.Retryable
		payload["details"] = toolErr.Details
		if toolErr.Code == "PERMISSION_REQUIRED" {
			payload["permission_request"] = map[string]any{
				"tool_name":  name,
				"permission": toolErr.Details["permission"],
				"status":     "required",
			}
		}
	}
	return payload
}

func toolEnvelope(name string, structured any, err error) map[string]any {
	if err != nil {
		payload := toolErrorPayload(name, err)
		return map[string]any{"isError": true, "structuredContent": payload, "content": []map[string]any{{"type": "text", "text": pretty(payload)}}}
	}
	if name == "view_image" {
		payload := asMap(structured)
		if data, _ := payload["_mcp_image_base64"].(string); data != "" {
			mimeType, _ := payload["_mcp_image_mime_type"].(string)
			clean := cloneWithoutInternalImage(payload)
			return map[string]any{"isError": false, "structuredContent": clean, "content": []map[string]any{{"type": "image", "data": data, "mimeType": mimeType}}}
		}
	}
	if name == "mcp_tool_call" {
		return dynamicMCPToolEnvelope(structured)
	}
	return map[string]any{"isError": false, "structuredContent": structured, "content": []map[string]any{{"type": "text", "text": pretty(structured)}}}
}

func dynamicMCPToolEnvelope(structured any) map[string]any {
	payload := asMap(structured)
	remote, _ := payload["result"].(map[string]any)
	isError, _ := remote["isError"].(bool)
	content, ok := remote["content"]
	if !ok {
		content = []map[string]any{{"type": "text", "text": pretty(payload)}}
	}
	return map[string]any{
		"isError":           isError,
		"structuredContent": payload,
		"content":           content,
	}
}

func cloneWithoutInternalImage(value map[string]any) map[string]any {
	clean := make(map[string]any, len(value))
	for key, item := range value {
		if key == "_mcp_image_base64" || key == "_mcp_image_mime_type" || key == "_file_edit_history" {
			continue
		}
		clean[key] = item
	}
	return clean
}

func asMap(value any) map[string]any {
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case app.Result:
		return map[string]any(typed)
	default:
		return map[string]any{}
	}
}

func pretty(value any) string {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}
