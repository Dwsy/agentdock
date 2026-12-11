package observability

import (
	"path/filepath"
	"strings"
)

const (
	// TraceFullBytes 是全文旁路的单侧上限。预览契约（8 KiB）不能动：
	// 正文留在旁路文件里按需读取。
	// 256 KiB 是“够排障”和“脱敏成本”的折中：脱敏正则约 65 ms/MiB，
	// 单侧截到 256 KiB 后 Record 路径的同步脱敏被钳在几十毫秒内。
	TraceFullBytes = 256 << 10
	// Flush the pending full records before their payloads exceed this budget.
	traceFullPendingBytes = 8 << 20
)

// TraceFullCommand 是命令类工具全文副本的三个自由文本字段。
// 退出码、字节数等元数据已在预览记录里，不重复保存。
type TraceFullCommand struct {
	Command string `json:"command,omitempty"`
	Stdout  string `json:"stdout,omitempty"`
	Stderr  string `json:"stderr,omitempty"`
}

// TraceFullRecord 是单条调用的全文副本（脱敏后，单侧上限 TraceFullBytes）。
// 只有预览会被截断的记录才写全文：小 payload 的预览本身就是全文，
// 重复落盘只浪费磁盘。与预览同为按天 JSONL，存于 <root>/full/。
type TraceFullRecord struct {
	ID                uint64            `json:"id"`
	Arguments         string            `json:"arguments,omitempty"`
	Result            string            `json:"result,omitempty"`
	Error             string            `json:"error,omitempty"`
	Command           *TraceFullCommand `json:"command,omitempty"`
	FullTruncated     bool              `json:"full_truncated,omitempty"`
	FileDiff          string            `json:"file_diff,omitempty"`
	FileDiffTruncated bool              `json:"file_diff_truncated,omitempty"`
}

// fullDir 返回全文旁路目录；与预览文件同级，清理逻辑各自按天删除。
func (s *TraceStore) fullDir() string { return filepath.Join(s.root, "full") }

// traceNeedsFullCopy 判断预览是否会被截断。只有命中时才值得付全文脱敏与磁盘成本。
func traceNeedsFullCopy(record TraceRecord) bool {
	if len(record.Arguments) > TracePreviewBytes || len(record.Result) > TracePreviewBytes {
		return true
	}
	if record.Command != nil {
		return len(record.Command.Command) > TraceCommandTextBytes ||
			len(record.Command.Stdout) > TraceCommandTextBytes ||
			len(record.Command.Stderr) > TraceCommandTextBytes
	}
	return false
}

// buildTraceFull 在预览截断之前捕获全文副本。脱敏与截断语义复用预览路径
// （tracePreviewWith），只是上限更大：全文同样不允许出现未脱敏字节落盘，
// 截断处同样补 “…(truncated)” 标记。包级入口恆開啟命令脫敏。
func buildTraceFull(record TraceRecord, fileDiff string) TraceFullRecord {
	return buildTraceFullWithRedact(record, fileDiff, true)
}

// buildTraceFullWithRedact 是帶命令脫敏開關的內部版本：開啟時 Error 全文、
// Command 三字段與 FileDiff 走 redactCommandPayload；關閉時這三處直通原文
// （仍按 TraceFullBytes 截斷並保留 truncated 標記）。Arguments/Result 仍走
// redactTracePayload 通用脫敏，不受此開關影響。
func buildTraceFullWithRedact(record TraceRecord, fileDiff string, commandRedactEnabled bool) TraceFullRecord {
	commandRedact := commandRedactFunc(commandRedactEnabled)
	full := TraceFullRecord{ID: record.ID}

	arguments, argsTruncated := tracePreviewWith(record.Arguments, TraceFullBytes, redactTracePayload)
	result, resultTruncated := tracePreviewWith(record.Result, TraceFullBytes, redactTracePayload)
	errorText, errorTruncated := tracePreviewWith(record.Error, TraceFullBytes, commandRedact)
	full.Arguments, full.Result, full.Error = arguments, result, errorText
	truncated := argsTruncated || resultTruncated || errorTruncated

	if record.Command != nil {
		command := TraceFullCommand{}
		var commandTruncated, stdoutTruncated, stderrTruncated bool
		command.Command, commandTruncated = traceCommandPreviewWith(record.Command.Command, TraceFullBytes, commandRedactEnabled)
		command.Stdout, stdoutTruncated = traceCommandPreviewWith(record.Command.Stdout, TraceFullBytes, commandRedactEnabled)
		command.Stderr, stderrTruncated = traceCommandPreviewWith(record.Command.Stderr, TraceFullBytes, commandRedactEnabled)
		full.Command = &command
		truncated = truncated || commandTruncated || stdoutTruncated || stderrTruncated
	}
	full.FileDiff, full.FileDiffTruncated = FileDiffPreviewWithRedact(fileDiff, TraceFullBytes, commandRedactEnabled)
	full.FullTruncated = truncated || full.FileDiffTruncated
	return full
}

// FileDiffPreview applies the existing trace redaction to a bounded diff. The
// caller stores truncation separately so the diff retains its unified format.
// 導出簽名恆開啟命令脫敏，與歷史行為逐字一致；需要跟隨 TraceStore 配置
// 的調用方（runtime_file_changes / runtime_observability）改用
// FileDiffPreviewWithRedact 傳入 store 的開關。
func FileDiffPreview(diff string, limit int) (string, bool) {
	return FileDiffPreviewWithRedact(diff, limit, true)
}

// FileDiffPreviewWithRedact 是帶命令脫敏開關的版本：關閉時 diff 直通原文
// （仍按 limit 截斷），開啟時與 FileDiffPreview 完全一致。
func FileDiffPreviewWithRedact(diff string, limit int, commandRedactEnabled bool) (string, bool) {
	text, truncated := tracePreviewWith(diff, limit, commandRedactFunc(commandRedactEnabled))
	if truncated {
		text = strings.TrimSuffix(text, traceTruncatedMarker)
	}
	return strings.Clone(text), truncated
}

func (full TraceFullRecord) payloadBytes() int {
	size := len(full.Arguments) + len(full.Result) + len(full.Error) + len(full.FileDiff)
	if full.Command != nil {
		size += len(full.Command.Command) + len(full.Command.Stdout) + len(full.Command.Stderr)
	}
	return size
}

// FullRecord reads a retained record's full payload from the pending buffer or sidecar.
func (s *TraceStore) FullRecord(id uint64) (TraceFullRecord, bool) {
	if s == nil || s.mode != TraceModeDisk || id == 0 {
		return TraceFullRecord{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := len(s.pendingFull) - 1; i >= 0; i-- {
		record := s.pendingFull[i]
		if record.ID == id {
			if record.Command != nil {
				command := *record.Command
				record.Command = &command
			}
			return record, true
		}
	}
	location, ok := s.archive.full[id]
	if !ok || s.archive.recordByID(id) == nil {
		return TraceFullRecord{}, false
	}
	var reader traceArchiveReader
	defer reader.close()
	var record TraceFullRecord
	if reader.read(s.fullDir(), location, &record) && record.ID == id {
		return record, true
	}
	return TraceFullRecord{}, false
}
