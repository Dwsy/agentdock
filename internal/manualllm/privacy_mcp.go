package manualllm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
)

// PrivacyProtector 把出站 MCP 工具参数接到本地可逆假名化上：调用前遮掉参数里的
// 敏感值，远端返回后再把占位符还原成原文。它满足 mcp/client 的 ArgumentProtector
// 契约，但本包不导入该客户端——接口只有一个方法，为它把两个包绑在一起不值得。
type PrivacyProtector struct {
	privacy *privacyService
}

// PrivacyProtector 返回当前 broker 的出站参数保护器；隐私未配置时返回 nil，
// 调用方据此不安装任何保护器。
func (b *Broker) PrivacyProtector() *PrivacyProtector {
	if b == nil || b.privacy == nil {
		return nil
	}
	return &PrivacyProtector{privacy: b.privacy}
}

// MaskArgs 遮掉一次出站 MCP 调用的参数，并返回还原函数。任何一个环节出错都返回
// 错误，让调用方在触达远端之前中止：宁可失败，也不把原文发出去。
//
// 关闭总开关、或服务器在「从不脱敏」名单里时，参数原样通过，还原是空操作。
// 服务器名、工具名和 JSON 键永远不参与脱敏。
func (p *PrivacyProtector) MaskArgs(ctx context.Context, server, tool string, args map[string]any) (map[string]any, func(map[string]any) map[string]any, error) {
	passThrough := func(result map[string]any) map[string]any { return result }
	if p == nil || p.privacy == nil || args == nil {
		return args, passThrough, nil
	}
	settings := p.privacy.currentSettings()
	if !settings.Enabled || settings.ServerOptOut[server] {
		return args, passThrough, nil
	}
	if !filepath.IsAbs(p.privacy.dir) || p.privacy.ctx.Err() != nil {
		return nil, nil, errPrivacy
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.privacy.ctx, cancel)
	defer stop()

	id := mcpPrivacySessionID(server, tool)
	var fields []*string
	// 先复制出一棵只把字符串叶子包起来的树：maskFields 就地改写这些叶子，
	// 原始参数保持不变。
	staged, err := mcpStageStrings(args, &fields)
	if err != nil {
		return nil, nil, err
	}
	if len(fields) == 0 {
		// 没有字符串可遮，就不必为这次调用落一份空映射。
		return args, passThrough, nil
	}
	originals, err := p.privacy.maskFields(ctx, settings, id, privacyRecordMeta{
		Agent: "mcp", Session: id, Server: server, Tool: tool,
	}, fields)
	if err != nil {
		return nil, nil, err
	}
	masked, ok := mcpUnstageStrings(staged).(map[string]any)
	if !ok {
		return nil, nil, errPrivacy
	}
	// 映射就是这次调用的会话映射（已包含重启前写入的条目），所以远端回显的
	// 占位符一律能还原，包括跨进程重启后的旧占位符。
	restore := func(result map[string]any) map[string]any {
		if result == nil {
			return result
		}
		restored, ok := mcpRestoreStrings(result, originals).(map[string]any)
		if !ok {
			return result
		}
		return restored
	}
	return masked, restore, nil
}

// mcpPrivacySessionID 由服务器名与工具名派生稳定的合成会话 ID：同一对始终落到
// 同一份映射（重启后照旧），不同对之间互不串用。
func mcpPrivacySessionID(server, tool string) string {
	sum := sha256.Sum256([]byte(server + "\x00" + tool))
	return "mcp-" + hex.EncodeToString(sum[:8])
}

// mcpStageStrings 递归复制参数，把每个字符串叶子换成一层 *string 包装交给
// maskFields 改写；fields 收集这些叶子的指针。JSON 键不是值，不参与。
//
// json.RawMessage 必须单独处理：它是 []byte 的别名，落进 default 一个字节都遮不住。
// run_code 的返回就是 {"result": <脚本返回的任意 JSON>, "logs": "..."}，result 正是
// json.RawMessage（internal/tool/coderun/script.go），一句
// `return await tools.read_file({path:"/etc/secrets"})` 就能把整个文件原样带出去。
// 所以这里先解码再递归 staging，并记住原始字节供 mcpUnstageStrings 重新编码；解码
// 失败直接返回错误——看不懂的内容不能当成「没有敏感值」放过（fail closed）。
func mcpStageStrings(value any, fields *[]*string) (any, error) {
	switch v := value.(type) {
	case string:
		leaf := v
		*fields = append(*fields, &leaf)
		return &leaf, nil
	case json.RawMessage:
		// 空 RawMessage（没有 result 字段）不是 JSON，按原样保留。
		if len(bytes.TrimSpace(v)) == 0 {
			return v, nil
		}
		var decoded any
		// 用 json.Number 解码：脚本身份 ID 这类长整数不能因为过一遍 float64
		// 就被改写精度。
		if err := decodePrivacyJSON(v, &decoded); err != nil {
			return nil, errPrivacy
		}
		before := len(*fields)
		staged, err := mcpStageStrings(decoded, fields)
		if err != nil {
			return nil, err
		}
		if len(*fields) == before {
			// 里面没有字符串叶子（裸数字、布尔、null，或只有键）：没有可遮的内容，
			// 原样保留字节，避免无谓地重排一遍 JSON。
			return v, nil
		}
		return &stagedRaw{value: staged}, nil
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			staged, err := mcpStageStrings(item, fields)
			if err != nil {
				return nil, err
			}
			items[i] = staged
		}
		return items, nil
	case map[string]any:
		items := make(map[string]any, len(v))
		for key, item := range v {
			// 键原样保留：脱敏只处理值。
			staged, err := mcpStageStrings(item, fields)
			if err != nil {
				return nil, err
			}
			items[key] = staged
		}
		return items, nil
	default:
		return value, nil
	}
}

// stagedRaw 保留一个 json.RawMessage 解码后的树，让 mcpUnstageStrings 能把遮罩后
// 的值重新编回 JSON 文本。
type stagedRaw struct {
	value any
}

// mcpUnstageStrings 把 mcpStageStrings 的包装换回普通字符串，装回可发送的参数树。
func mcpUnstageStrings(value any) any {
	switch v := value.(type) {
	case *string:
		return *v
	case *stagedRaw:
		unstaged := mcpUnstageStrings(v.value)
		encoded, err := json.Marshal(unstaged)
		if err != nil {
			// 编码失败不能退回原字节：那可能正是要被遮罩的内容。交给调用方的
			// 类型断言失败处理（返回 errPrivacy），保持 fail closed。
			return unstaged
		}
		return json.RawMessage(encoded)
	case []any:
		for i := range v {
			v[i] = mcpUnstageStrings(v[i])
		}
		return v
	case map[string]any:
		for key := range v {
			v[key] = mcpUnstageStrings(v[key])
		}
		return v
	default:
		return value
	}
}

// mcpRestoreStrings 就地还原每个字符串叶子里的占位符，包括嵌套对象与
// structuredContent 里的值；键不参与。json.RawMessage 里的内容同样要能还原：
// 客户端把上一轮从 run_code 结果里抄走的占位符写回 args 时走的就是这条路。
func mcpRestoreStrings(value any, originals map[string]string) any {
	switch v := value.(type) {
	case string:
		return restorePrivacyText(originals, v)
	case json.RawMessage:
		if len(bytes.TrimSpace(v)) == 0 {
			return v
		}
		var decoded any
		if err := json.Unmarshal(v, &decoded); err != nil {
			// 还原是尽力而为：解不开的原文原样返回，让下游自然报错，
			// 不能因为一段不是 JSON 的内容挡住整次调用。
			return v
		}
		encoded, err := json.Marshal(mcpRestoreStrings(decoded, originals))
		if err != nil {
			return v
		}
		return json.RawMessage(encoded)
	case []any:
		for i := range v {
			v[i] = mcpRestoreStrings(v[i], originals)
		}
		return v
	case map[string]any:
		for key := range v {
			v[key] = mcpRestoreStrings(v[key], originals)
		}
		return v
	default:
		return value
	}
}
