package contract

// InputObject 构造内建工具的根输入对象。结构已知的工具默认拒绝未知字段；
// 真正动态的字段应在对应 property 上显式声明 additionalProperties。
func InputObject(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = append([]string(nil), required...)
	}
	return schema
}

// OutputObject 保持结果根对象可扩展。输出字段用于帮助客户端理解稳定结果，
// 但运行时允许能力在不破坏旧客户端的前提下增加新的领域字段。
func OutputObject(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": true,
	}
	if len(required) > 0 {
		schema["required"] = append([]string(nil), required...)
	}
	return schema
}

func String(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func Integer(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func BoundedInteger(description string, minimum, maximum int) map[string]any {
	return map[string]any{
		"type":        "integer",
		"description": description,
		"minimum":     minimum,
		"maximum":     maximum,
	}
}

func Boolean(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func StringArray(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "string"},
	}
}

func ObjectArray(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": true,
		},
	}
}

func OpenObject(description string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"description":          description,
		"additionalProperties": true,
	}
}

// IntentMaxLength 是「为什么调用这个工具」说明的字符上限。三个会被人工
// 审阅的高价值工具（bash / file_edit / run_code）共用同一个上限，控制面板
// 才能用同一套单行渲染，不必按工具切换截断规则。
const IntentMaxLength = 280

// IntentDescription is the short trace-label guidance shared by AgentDock tools.
const IntentDescription = "Optional short purpose, e.g. 'Verify pagination'. Do not repeat commands, paths, or steps."

// BoundedString 构造带上限的字符串字段。上限让模型侧说明保持一句话，
// 也保证 trace 预览不会被一段自由文本挤满。
func BoundedString(description string, maxLength int) map[string]any {
	return map[string]any{
		"type":        "string",
		"description": description,
		"maxLength":   maxLength,
	}
}
