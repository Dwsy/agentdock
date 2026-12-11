package app

import (
	"slices"

	mcpcontract "github.com/uvwt/agentdock-protocol/mcpcontract"
	"github.com/uvwt/agentdock/internal/config"
	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
	toolfile "github.com/uvwt/agentdock/internal/tool/file"
	toolmcp "github.com/uvwt/agentdock/internal/tool/mcp"
	toolmedia "github.com/uvwt/agentdock/internal/tool/media"
	toolplugin "github.com/uvwt/agentdock/internal/tool/plugin"
	toolskill "github.com/uvwt/agentdock/internal/tool/skill"
	tooltask "github.com/uvwt/agentdock/internal/tool/task"
)

func staticToolContract(
	name string,
	input func(string) (map[string]any, bool),
	output func(string) (map[string]any, bool),
) (ToolContract, bool) {
	inputSchema, ok := input(name)
	if !ok {
		return ToolContract{}, false
	}
	outputSchema, ok := output(name)
	if !ok {
		return ToolContract{}, false
	}
	return ToolContract{InputSchema: inputSchema, OutputSchema: outputSchema}, true
}

func canonicalToolContract(name string, _ config.Config) (ToolContract, bool) {
	inputSchema, ok := mcpcontract.InputSchema(name)
	if !ok {
		return ToolContract{}, false
	}
	if name == mcpcontract.ToolAgentDockContext {
		return ToolContract{InputSchema: inputSchema, OutputSchema: mcpcontract.LocalAgentDockContextOutputSchema()}, true
	}
	outputSchema, ok := mcpcontract.OutputSchema(name)
	if !ok {
		return ToolContract{}, false
	}
	inputSchema, outputSchema = canonicalProtocolSchemas(name, inputSchema, outputSchema)
	return ToolContract{InputSchema: inputSchema, OutputSchema: outputSchema}, true
}

// canonicalProtocolSchemas 应用协议 schema 的本地临时覆盖；契约漂移测试和运行时共用，
// 待协议包移除向量字段后删除。
func canonicalProtocolSchemas(name string, inputSchema, outputSchema map[string]any) (map[string]any, map[string]any) {
	switch name {
	case mcpcontract.ToolRecallMaintain:
		return withoutRecallVectorSchema(inputSchema, outputSchema)
	case mcpcontract.ToolWorkflowTemplateManage:
		return withoutWorkflowVectorSchema(inputSchema, outputSchema)
	default:
		return inputSchema, outputSchema
	}
}

// 临时覆盖：协议包 v0.9.0 仍在此处暴露向量 action 和字段，本地先裁剪成词法能力；
// 待协议包移除向量字段后删除这几个函数和 canonicalToolContract 里的调用。
func removeSchemaEnumValues(schema map[string]any, property string, removed ...string) {
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return
	}
	field, ok := props[property].(map[string]any)
	if !ok {
		return
	}
	values, ok := field["enum"].([]string)
	if !ok {
		return
	}
	kept := make([]string, 0, len(values))
	for _, value := range values {
		if !slices.Contains(removed, value) {
			kept = append(kept, value)
		}
	}
	field["enum"] = kept
}

func removeSchemaProperties(schema map[string]any, names ...string) {
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return
	}
	for _, name := range names {
		delete(props, name)
	}
}

// 临时覆盖：待协议包移除向量字段后删除。
func withoutRecallVectorSchema(input, output map[string]any) (map[string]any, map[string]any) {
	removeSchemaEnumValues(input, "action", "embedding_status", "reindex", "reindex_cards")
	return input, output
}

// 临时覆盖：待协议包移除向量字段后删除。
func withoutWorkflowVectorSchema(input, output map[string]any) (map[string]any, map[string]any) {
	removeSchemaEnumValues(input, "action", "vector_index")
	removeSchemaProperties(output,
		"vector_search_enabled", "vector_index_status", "vector_index_items",
		"vector_index_available", "content", "embedding_model",
	)
	return input, output
}

func fileToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolfile.InputSchema, toolfile.OutputSchema)
}

func commandToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolcommand.InputSchema, toolcommand.OutputSchema)
}

func taskToolContract(name string, cfg config.Config) (ToolContract, bool) {
	inputSchema, ok := tooltask.InputSchema(name, cfg)
	if !ok {
		return ToolContract{}, false
	}
	outputSchema, ok := tooltask.OutputSchema(name, cfg)
	if !ok {
		return ToolContract{}, false
	}
	return ToolContract{InputSchema: inputSchema, OutputSchema: outputSchema}, true
}

func skillToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolskill.InputSchema, toolskill.OutputSchema)
}

func pluginToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolplugin.InputSchema, toolplugin.OutputSchema)
}

func mcpToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolmcp.InputSchema, toolmcp.OutputSchema)
}

func mediaToolContract(name string, _ config.Config) (ToolContract, bool) {
	return staticToolContract(name, toolmedia.InputSchema, toolmedia.OutputSchema)
}
