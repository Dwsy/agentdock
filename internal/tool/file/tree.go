package file

import (
	"sort"
	"strings"
)

// treeNode 是目录树的一个节点。children 用 map 存，输出前再排序，
// 保证同一份条目集合渲染出稳定的树。
type treeNode struct {
	name     string
	isDir    bool
	children map[string]*treeNode
}

// renderTree 把扁平的目录条目渲染成紧凑树文本：每行一个节点，
// 目录以 '/' 结尾，缩进每层 2 个空格。条目里的路径前缀在树形结构里
// 只出现一次，比平铺「path」字段省 token——一个 200 条目的浅层列表
// 从约 28KB 降到 4KB 量级。
//
// 条目按「path」字段切分，中间层目录即使自身没被匹配到（例如
// entry_type=file）也会作为结构节点出现，否则文件会失去归属目录。
func renderTree(entries []map[string]any) string {
	root := &treeNode{isDir: true, children: map[string]*treeNode{}}
	for _, entry := range entries {
		rel, _ := entry["path"].(string)
		if rel == "" {
			continue
		}
		parts := strings.Split(rel, "/")
		node := root
		for index, part := range parts {
			if part == "" {
				continue
			}
			child, ok := node.children[part]
			if !ok {
				child = &treeNode{name: part, isDir: true, children: map[string]*treeNode{}}
				node.children[part] = child
			}
			node = child
			if index == len(parts)-1 {
				kind, _ := entry["type"].(string)
				node.isDir = kind != "file"
			}
		}
	}
	var builder strings.Builder
	writeTreeNodes(&builder, root, 0)
	return builder.String()
}

// writeTreeNodes 按「目录优先、名字升序」输出子节点。
func writeTreeNodes(builder *strings.Builder, node *treeNode, depth int) {
	for _, child := range sortedTreeChildren(node) {
		builder.WriteString(strings.Repeat("  ", depth))
		builder.WriteString(child.name)
		if child.isDir {
			builder.WriteByte('/')
		}
		builder.WriteByte('\n')
		writeTreeNodes(builder, child, depth+1)
	}
}

func sortedTreeChildren(node *treeNode) []*treeNode {
	children := make([]*treeNode, 0, len(node.children))
	for _, child := range node.children {
		children = append(children, child)
	}
	sort.Slice(children, func(i, j int) bool {
		if children[i].isDir != children[j].isDir {
			return children[i].isDir
		}
		return children[i].name < children[j].name
	})
	return children
}

// entriesFromAny 把 JSON 解码出来的条目数组还原成 map 列表。
// WSL helper 的响应经过 json.Unmarshal 后条目是 []any，需要逐个转回 map。
func entriesFromAny(value any) []map[string]any {
	raw, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	entries := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if entry, ok := item.(map[string]any); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

// stringSliceFromAny 把 JSON 解码出来的字符串数组还原成 []string。
func stringSliceFromAny(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}
	return values
}
