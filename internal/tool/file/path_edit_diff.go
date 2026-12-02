package file

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// errNoPreview 表示跳过展示用 diff，调用方应当忽略而不是报错。
var errNoPreview = errors.New("no diff preview available")

// readTextForPreview 为路径类操作读取正文；任何不适合生成展示 diff 的情况
// 都返回 errNoPreview。diff 只是历史展示，绝不能阻断删除/移动事务。
func readTextForPreview(absPath string) (string, error) {
	read, err := readBoundedFile(absPath, int64(maxTextFileReadBytes))
	if err != nil || read.TooLarge || read.Info.IsDir() || looksBinary(read.Data) || !utf8.Valid(read.Data) {
		return "", errNoPreview
	}
	return string(read.Data), nil
}

// textFileDeletionDiff 为删除操作生成 full -> empty 的 unified diff。
// 只在 trace 开启（capture hook 存在）时调用。
func textFileDeletionDiff(absPath, displayPath string, request EditRequest) (string, bool, diffStats, error) {
	content, err := readTextForPreview(absPath)
	if err != nil {
		return "", false, diffStats{}, err
	}
	maxDiffBytes := boundedInt(intValue(request.MaxDiffBytes, 65536), 65536, 1, maxTextOutputBytes)
	return unifiedDiffPreview(displayPath, content, "", maxDiffBytes, request.captureDiff)
}

// textFileMoveDiff 为移动操作生成 rename 分节的 unified diff。
// 源与目标路径同处一个分节，UI 的 fileDiffPreview 会用路径或 move_to 命中。
func textFileMoveDiff(absPath, sourceDisplay, destDisplay string, request EditRequest) (string, bool, diffStats, error) {
	content, err := readTextForPreview(absPath)
	if err != nil {
		return "", false, diffStats{}, err
	}
	// 纯 rename 没有内容行，UI 只能看到一行元数据。附一段无变化的 hunk
	// 让预览能展示移动的文件正文；路径同时匹配源与目标。
	diff := fmt.Sprintf(
		"diff --git a/%s b/%s\nsimilarity index 100%%\nrename from %s\nrename to %s\n--- a/%s\n+++ b/%s\n",
		sourceDisplay, destDisplay, sourceDisplay, destDisplay, sourceDisplay, destDisplay,
	) + unchangedHunk(content)
	maxDiffBytes := boundedInt(intValue(request.MaxDiffBytes, 65536), 65536, 1, maxTextOutputBytes)
	preview := editDiffPreview(diff, maxDiffBytes, request.captureDiff)
	return preview.Text, preview.Truncated, diffStats{FilesChanged: 1}, nil
}

// unchangedHunk 把正文按原文输出为 context 行的 hunk 头与行。
// 末尾补换行保证末行也有 LF，避免预览解析把它当截断头。
func unchangedHunk(content string) string {
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "@@ -1,%d +1,%d @@\n", len(lines), len(lines))
	for _, line := range lines {
		b.WriteString(" ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
