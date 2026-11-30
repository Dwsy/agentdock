package file

import (
	"strings"

	"github.com/uvwt/agentdock/internal/textutil"

	"github.com/bmatcuk/doublestar/v4"
)

type textMeta struct {
	Start           int    `json:"start_line"`
	End             int    `json:"end_line"`
	Total           int    `json:"total_lines"`
	NextStartLine   int    `json:"next_start_line,omitempty"`
	Truncated       bool   `json:"truncated"`
	TruncatedReason string `json:"truncated_reason,omitempty"`
}

func sliceText(content string, startLine, endLine, maxBytes int) (string, textMeta) {
	return sliceTextCapped(content, startLine, endLine, maxBytes, 0)
}

// countReturnedLines 统计一段文本会占用多少行号：
// 结尾换行不额外占一行，与 read_file 返回的行范围口径一致。
func countReturnedLines(value string) int {
	if value == "" {
		return 0
	}
	lines := strings.Count(value, "\n")
	if !strings.HasSuffix(value, "\n") {
		lines++
	}
	return lines
}

// headCap 是「行数或字节先到为准」的裁剪结果，Reason 记录真正先命中的那个上限。
type headCap struct {
	Text   string
	Lines  int
	Reason string
}

// capHead 单趟扫描，同时判断行数与字节上限，先命中者生效并记录原因，绝不留半行。
// 仅当首行单独超过 maxBytes 时才退化为按 UTF-8 边界截断该行，避免返回空内容。
func capHead(value string, maxBytes, maxLines int) headCap {
	if value == "" {
		return headCap{}
	}
	if maxLines <= 0 && maxBytes <= 0 {
		return headCap{Text: value, Lines: countReturnedLines(value)}
	}
	pos, lineNo, used := 0, 0, 0
	for pos < len(value) {
		nl := strings.IndexByte(value[pos:], '\n')
		lineEnd, consume := len(value), len(value)-pos
		if nl >= 0 {
			lineEnd = pos + nl
			consume = nl + 1
		}
		if maxLines > 0 && lineNo+1 > maxLines {
			return headCap{Text: value[:pos], Lines: lineNo, Reason: "max_lines"}
		}
		if maxBytes > 0 && used+consume > maxBytes {
			if lineNo == 0 {
				// 首行就超过字节预算：截到 UTF-8 边界，报一行，否则模型拿到空内容无从续读。
				kept := textutil.SafeTruncateString(value[pos:lineEnd], maxBytes).Text
				return headCap{Text: kept, Lines: 1, Reason: "max_bytes"}
			}
			return headCap{Text: value[:pos], Lines: lineNo, Reason: "max_bytes"}
		}
		used += consume
		lineNo++
		pos += consume
	}
	return headCap{Text: value, Lines: lineNo}
}

// sliceTextCapped 按 startLine/endLine 取片段，再按「maxLines 行或 maxBytes 字节先到为准」裁剪。
func sliceTextCapped(content string, startLine, endLine, maxBytes, maxLines int) (string, textMeta) {
	if startLine < 1 {
		startLine = 1
	}
	lineNum := 1
	startByte := 0
	endByte := len(content)
	hasEnd := false
	for offset := 0; ; {
		rel := strings.IndexByte(content[offset:], '\n')
		if rel < 0 {
			break
		}
		nl := offset + rel
		if lineNum == endLine {
			endByte = nl
			hasEnd = true
		}
		lineNum++
		if lineNum == startLine {
			startByte = nl + 1
		}
		offset = nl + 1
	}
	total := lineNum
	if endLine <= 0 || endLine > total {
		endLine = total
		endByte = len(content)
		hasEnd = true
	}
	// Guard both start > total and inverted ranges (start > end) against slice panics.
	if startLine > total || startLine > endLine {
		return "", textMeta{Start: startLine, End: endLine, Total: total}
	}
	if !hasEnd || endLine == total {
		endByte = len(content)
	}
	capped := capHead(content[startByte:endByte], maxBytes, maxLines)
	meta := textMeta{Start: startLine, End: endLine, Total: total}
	if capped.Reason != "" {
		meta.Truncated = true
		meta.TruncatedReason = capped.Reason
		meta.End = startLine + capped.Lines - 1
		if meta.End < startLine {
			meta.End = startLine
		}
		meta.NextStartLine = meta.End + 1
	}
	return capped.Text, meta
}

func truncateString(value string, maxBytes int) string {
	return textutil.SafeTruncateString(value, maxBytes).Text
}

func contextAround(lines []string, index, n int) ([]string, []string) {
	if n <= 0 {
		return nil, nil
	}
	start := index - n
	if start < 0 {
		start = 0
	}
	end := index + n + 1
	if end > len(lines) {
		end = len(lines)
	}
	return append([]string(nil), lines[start:index]...), append([]string(nil), lines[index+1:end]...)
}

func looksBinary(data []byte) bool {
	limit := len(data)
	if limit > 8192 {
		limit = 8192
	}
	for i := 0; i < limit; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}

// skippedDirNames 是两个目录内核（fd 与 Go 回退）共用的固定跳过名单：
// include_ignored=false 时这些名字的条目既不进结果也不下钻。
var skippedDirNames = []string{
	".git", ".reference", "node_modules", "target", "dist", "build",
	".venv", "venv", ".tox", ".mypy_cache", ".pytest_cache", ".ruff_cache", "__pycache__",
}

func shouldSkipDir(name string) bool {
	switch name {
	case ".git", ".reference", "node_modules", "target", "dist", "build",
		".venv", "venv", ".tox", ".mypy_cache", ".pytest_cache", ".ruff_cache", "__pycache__":
		return true
	default:
		return false
	}
}

func matchesAny(path string, patterns []string) bool {
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if ok := globMatch(pattern, path); ok {
			return true
		}
	}
	return false
}

func globMatch(pattern, path string) bool {
	// 工作空间路径统一使用 slash。这里使用 doublestar 是为了避免继续维护
	// 自写 glob 逻辑；**/*.go、internal/**/*.go 这类常见代码检索模式由成熟库处理。
	path = strings.TrimPrefix(path, "./")
	pattern = strings.TrimPrefix(pattern, "./")
	ok, _ := doublestar.Match(pattern, path)
	return ok
}
