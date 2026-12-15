package observability

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	toolcore "github.com/uvwt/agentdock/internal/tool/core"
)

// TraceStore 保存工具调用的入参/出参副本，供桌面端人工排障。
// 它与 Recorder 刻意分离：Recorder 是低开销聚合指标，永远不接触 Payload；
// 追踪正文在落盘前脱敏，并按单条记录的预览和全文契约保留。
type TraceStore struct {
	mu      sync.RWMutex
	mode    TraceMode
	max     int
	records []TraceRecord
	// buf provides reusable backing storage for memory stores with an explicit cap.
	buf    []TraceRecord
	nextID uint64
	root   string
	retain time.Duration
	// commandRedactDisabled 為 true 時，Record 僅跳過 redactCommandPayload
	// 這層命令專用脫敏：Command/Stdout/Stderr 預覽與全文、Error 全文、
	// FileDiffPreview 直通原文（仍按上限截斷並保留 truncated 標記）。
	// Arguments/Result 的通用脫敏（redactTracePayload）與 preview Error 的
	// RedactSecrets 不受影響。零值 false 即「開啟脫敏」——這是刻意的
	// 反向約定：Retention 零值=不清理是安全默認，這裡零值必須=開啟，
	// 免得直接構造 &TraceStore{} 的測試/調用方順手關掉脫敏。
	commandRedactDisabled bool
	// archiveAfter 是压缩归档阈值：超过它的日文件转成 .jsonl.zst。
	// 零值关闭归档。必须小于 retain，否则文件在被压缩前就被清理掉。
	archiveAfter time.Duration
	pending      []TraceRecord
	archive      traceArchive
	// pendingFull 保存预览会被截断记录的全文副本（已脱敏），由 flushLocked
	// 与预览一起刷盘到 full/<day>.jsonl，只按需回读。
	pendingFull      []TraceFullRecord
	pendingFullBytes int
	// 图片预览与 JSON trace 分离保存：disk 模式写入私有 images/ sidecar，
	// memory 模式只保留有总量上限的最近图片，避免大块二进制进入记录环。
	imagePreviews     map[uint64]traceImagePreviewData
	imagePreviewBytes int
	closed            bool
	writeFailed       bool
	stop              chan struct{}
	done              chan struct{}
	closeOne          sync.Once
	closeErr          error

	flushEvery time.Duration
	bufferSize int

	diskBytesMu      sync.Mutex
	diskBytesAt      time.Time
	diskBytesRootMod int64
	diskBytesRootCnt int
	diskBytesFullMod int64
	diskBytesFullCnt int
	diskBytes        int64
}

type TraceMode string

const (
	TraceModeOff    TraceMode = "off"
	TraceModeMemory TraceMode = "memory"
	TraceModeDisk   TraceMode = "disk"
)

const (
	// TracePreviewBytes 是通用 Arguments/Result 单侧预览上限。
	TracePreviewBytes = 8 << 10
	// TraceCommandTextBytes 是 bash 的命令/stdout/stderr 单侧预览上限。
	// 与通用预览同一量级，限制每条命令记录的预览大小。
	TraceCommandTextBytes = 8 << 10
	// traceRedactionScanBytes 是脱敏正则的扫描窗口。脱敏对每个字节都要跑一遍
	// 规则，实测 1 MiB 命令输出约 65 ms；先把原始文本裁到保留窗口的两倍
	// （留出脱敏收缩的余量），再脱敏、再裁到预览上限，
	// 避免大输出阻塞工具返回路径。
	traceRedactionScanBytes = 2 * TracePreviewBytes
	traceQueryLimit         = 500
	traceDefaultLimit       = 100
	traceTruncatedMarker    = "…(truncated)"
)

// TraceOptions configures call record storage.
type TraceOptions struct {
	Mode TraceMode
	Root string
	// Retention applies to disk archive dates. Zero disables expiry.
	Retention time.Duration
	// ArchiveAfter compresses disk archive days older than it into .jsonl.zst.
	// Zero disables archiving. Compressed days stay queryable.
	ArchiveAfter  time.Duration
	BufferSize    int
	FlushInterval time.Duration
	// MaxRecords caps memory mode when positive. Disk mode ignores it.
	MaxRecords int
	// CommandRedactEnabled 控制命令專用脫敏（redactCommandPayload）：
	// true 時維持歷史行為（遮蔽 Bearer 憑據、命令裡的 password= 等）；
	// false 時命令/錯誤/diff 預覽與全文直通原文。
	// 用 *bool 而非 bool：零值 nil 表示「未顯式設置」，NewTraceStore 視為
	// 開啟。這與 Retention 的「零值=不清理」是反向約定——那邊零值不開啟
	// 任何收集，這裡零值若關閉脫敏，測試裡隨手構造 TraceOptions 就會
	// 意外洩漏明文。請用 &false 需要關閉時才顯式傳入。
	CommandRedactEnabled *bool
}

// FileChange 是 file_edit 调用产生的文件级变更摘要。
// Diff 是工具返回的 unified diff 预览（再次截断），用于控制面板的历史预览；
// 它不替代文件系统快照，也不保证能重放变更。
type FileChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	// MoveTo 是 move 的目标路径；其他动作为空。
	MoveTo string `json:"move_to,omitempty"`
	// ProjectRoot 是路径向上探测到的项目根（.git/go.mod 等标记），
	// 供文件历史按项目分组；探测失败时是文件的父目录。
	ProjectRoot string `json:"project_root,omitempty"`
	Insertions  int    `json:"insertions,omitempty"`
	Deletions   int    `json:"deletions,omitempty"`
	Diff        string `json:"diff,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
}

// FileChangeEntry 是文件历史视图的扁平投影：一次调用可能影响多个文件
// （patch/move），因此按文件拆成条目，但保留同一个 trace id 与时间。
type FileChangeEntry struct {
	ID          uint64    `json:"id"`
	TraceID     string    `json:"trace_id,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
	Tool        string    `json:"tool"`
	Source      string    `json:"source"`
	UserAgent   string    `json:"user_agent,omitempty"`
	StartedAt   time.Time `json:"started_at"`
	Success     bool      `json:"success"`
	Path        string    `json:"path"`
	Action      string    `json:"action"`
	MoveTo      string    `json:"move_to,omitempty"`
	ProjectRoot string    `json:"project_root,omitempty"`
	Insertions  int       `json:"insertions,omitempty"`
	Deletions   int       `json:"deletions,omitempty"`
	Diff        string    `json:"diff,omitempty"`
	Truncated   bool      `json:"truncated,omitempty"`
}

// TraceRecord 是一条可读的工具调用证据。Arguments/Result 是截断后的 JSON
// 文本而不是 json.RawMessage：截断会破坏 JSON 合法性，UI 只需要原文预览。
type TraceRecord struct {
	ID            uint64    `json:"id"`
	Tool          string    `json:"tool"`
	Source        string    `json:"source"`
	UserAgent     string    `json:"user_agent,omitempty"`
	TaskID        string    `json:"task_id,omitempty"`
	StartedAt     time.Time `json:"started_at"`
	DurationMS    float64   `json:"duration_ms"`
	Success       bool      `json:"success"`
	ErrorCode     string    `json:"error_code,omitempty"`
	ErrorCategory string    `json:"error_category,omitempty"`
	TraceID       string    `json:"trace_id,omitempty"`
	// UpstreamHeaders 是本次调用所属上游会话的客户端请求头（自 Nexus 转发而来，
	// 键全小写）。它与 UserAgent 不重叠：UserAgent 是本机看到的传输标识，
	// 这里是最初发起请求的客户端提供的来源信息。
	UpstreamHeaders UpstreamHeaders `json:"upstream_headers,omitempty"`
	// Intent 是模型为本次调用写的「为什么调用它」的说明（bash / file_edit /
	// run_code）。与 Arguments 不同，它是给人看的自由文本而不是工具入参，
	// 所以单独成字段：summary 投影会保留它，控制面板才能在不拉详情的情况下
	// 显示调用动机。
	Intent string `json:"intent,omitempty"`
	// ArgsSummary 是列表页专用的一小段入参摘要（动作 + 关键字段），
	// Summary() 投影保留它：完整 Arguments 会让 100 条列表膨胀到 MB 级，
	// 但只丢不留的话，task_manage 这类「结果几乎一样、区别全在入参」的
	// 调用在列表里完全分不出来。字段在落盘时由 Arguments 派生并脱敏截断，
	// 旧记录没有时为空，前端降级为只显示工具名。
	ArgsSummary string `json:"args_summary,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
	Result      string `json:"result,omitempty"`
	Error       string `json:"error,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	// Command 只在命令类工具（bash 等）非空：它把命令、cwd 与输出
	// 拆成有上限的独立字段，UI 才能分段渲染并标出到底哪一侧被截断。
	Command *CommandTrace `json:"command,omitempty"`
	// FileChanges 只在 file_edit 成功时非空；关闭 trace 时不产生。
	FileChanges []FileChange `json:"file_changes,omitempty"`
	// ImagePreview 是图片预览 sidecar 的轻量元数据；图片字节不进入 JSONL。
	ImagePreview *TraceImagePreview `json:"image_preview,omitempty"`
	// ImagePreviewData 与 ImagePreviewMimeType 仅供 Record 写入 sidecar，禁止序列化。
	ImagePreviewData     []byte `json:"-"`
	ImagePreviewMimeType string `json:"-"`
}

type TraceQuery struct {
	Query  string
	Tool   string
	Source string
	TaskID string
	Status string
	// Outcome includes command results. Status filters only tool-call success.
	Outcome string
	Limit   int
	// Summary 只返回列表摘要：去掉 Arguments/Result 与命令输出正文，
	// 让“100 条记录”的控制面板请求保持在几十 KB 而不是几 MB。
	Summary bool
	// Projects 请求为摘要页附带按记录 ID 索引的项目路径。
	Projects bool
	// Cursor 表示调用方显式请求 ID 游标分页；未置位时完全保持旧列表行为。
	// 磁盘回放可能按 StartedAt 而不是 ID 排序，游标路径必须自己按 ID 排序，
	// 否则翻页会跳记录。
	Cursor bool
	// BeforeID 是游标上界：只返回 ID 小于它的记录。Cursor 为 true 且
	// BeforeID 为 0 表示游标第一页（无上界，仍按 ID 降序）。
	BeforeID uint64
}

type TraceStatus struct {
	Mode          TraceMode `json:"mode"`
	Root          string    `json:"root,omitempty"`
	RetentionDays int       `json:"retention_days,omitempty"`
	ArchiveDays   int       `json:"archive_days,omitempty"`
	MaxRecords    int       `json:"max_records"`
	Count         int       `json:"count"`
	Buffered      int       `json:"buffered"`
	WriteFailed   bool      `json:"write_failed,omitempty"`
}

// NewTraceStore 在 mode=off 时返回 nil，调用方无需再判断开关。
func NewTraceStore(options TraceOptions) (*TraceStore, error) {
	if options.Mode == "" || options.Mode == TraceModeOff {
		return nil, nil
	}
	if options.BufferSize <= 0 {
		options.BufferSize = 32
	}
	if options.FlushInterval <= 0 {
		options.FlushInterval = time.Second
	}
	store := &TraceStore{
		mode:          options.Mode,
		bufferSize:    options.BufferSize,
		flushEvery:    options.FlushInterval,
		imagePreviews: make(map[uint64]traceImagePreviewData),
	}
	// 零值語義：nil（未顯式設置）或 true 都開啟脫敏；只有顯式 &false 才關閉。
	// 存反向布爾到 commandRedactDisabled，使 &TraceStore{} 的零值也是開啟，
	// 與 Retention 零值=不清理的約定方向相反，見字段註釋。
	if options.CommandRedactEnabled != nil && !*options.CommandRedactEnabled {
		store.commandRedactDisabled = true
	}
	if options.Mode == TraceModeMemory {
		store.max = max(0, options.MaxRecords)
		return store, nil
	}
	if options.Mode != TraceModeDisk {
		return nil, fmt.Errorf("unsupported trace mode %q", options.Mode)
	}
	if strings.TrimSpace(options.Root) == "" {
		return nil, errors.New("trace root is required for disk mode")
	}
	if err := os.MkdirAll(options.Root, 0o700); err != nil {
		return nil, fmt.Errorf("create trace root: %w", err)
	}
	store.root = options.Root
	store.retain = options.Retention
	store.archiveAfter = options.ArchiveAfter
	store.stop = make(chan struct{})
	store.done = make(chan struct{})
	store.archive.full = make(map[uint64]traceArchiveLocation)
	if err := store.loadArchive(store.retentionCutoff()); err != nil {
		return nil, err
	}
	store.cleanupExpired()
	go store.flushLoop()
	return store, nil
}

func (s *TraceStore) Mode() TraceMode {
	if s == nil {
		return TraceModeOff
	}
	return s.mode
}

// RootDir returns the on-disk trace root. Empty unless the store is in disk
// mode; callers that need a sibling directory (e.g. persisted run_code
// scripts) must handle the empty case themselves.
func (s *TraceStore) RootDir() string {
	if s == nil || s.mode != TraceModeDisk {
		return ""
	}
	return s.root
}

// CommandRedactEnabled 報告命令專用脫敏是否開啟。nil receiver 與
// &TraceStore{} 零值都視為開啟，與 TraceOptions 的零值語義一致。
func (s *TraceStore) CommandRedactEnabled() bool {
	return s == nil || !s.commandRedactDisabled
}

// DiskBytes 统计 trace 根目录下全部 JSONL 保留文件的总字节数，
// 供阈值告警评估磁盘占用。memory/off 模式恒为 0。
// 归档后的 .jsonl.zst 按压缩后体积计入：告警要反映真实占用。
func (s *TraceStore) DiskBytes() int64 {
	if s == nil || s.mode != TraceModeDisk || s.root == "" {
		return 0
	}
	const diskBytesTTL = 2 * time.Second
	rootMod, rootCnt := dirJSONLFingerprint(s.root)
	fullMod, fullCnt := dirJSONLFingerprint(s.fullDir())

	s.diskBytesMu.Lock()
	if !s.diskBytesAt.IsZero() &&
		time.Since(s.diskBytesAt) < diskBytesTTL &&
		s.diskBytesRootMod == rootMod &&
		s.diskBytesRootCnt == rootCnt &&
		s.diskBytesFullMod == fullMod &&
		s.diskBytesFullCnt == fullCnt {
		cached := s.diskBytes
		s.diskBytesMu.Unlock()
		return cached
	}
	s.diskBytesMu.Unlock()

	total := sumJSONLBytes(s.root) + sumJSONLBytes(s.fullDir())

	s.diskBytesMu.Lock()
	s.diskBytes = total
	s.diskBytesRootMod = rootMod
	s.diskBytesRootCnt = rootCnt
	s.diskBytesFullMod = fullMod
	s.diskBytesFullCnt = fullCnt
	s.diskBytesAt = time.Now()
	s.diskBytesMu.Unlock()
	return total
}

func (s *TraceStore) invalidateDiskBytes() {
	s.diskBytesMu.Lock()
	s.diskBytesAt = time.Time{}
	s.diskBytesMu.Unlock()
}

func dirJSONLFingerprint(dir string) (int64, int) {
	info, err := os.Stat(dir)
	if err != nil {
		return 0, 0
	}
	f, err := os.Open(dir)
	if err != nil {
		return info.ModTime().UnixNano(), 0
	}
	names, err := f.Readdirnames(-1)
	_ = f.Close()
	if err != nil {
		return info.ModTime().UnixNano(), 0
	}
	count := 0
	for _, name := range names {
		if isTraceArchiveName(name) {
			count++
		}
	}
	return info.ModTime().UnixNano(), count
}

func sumJSONLBytes(dir string) int64 {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !isTraceArchiveName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total
}

func (s *TraceStore) Status() TraceStatus {
	if s == nil {
		return TraceStatus{Mode: TraceModeOff}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	status := TraceStatus{Mode: s.mode, Root: s.root, MaxRecords: s.max, Count: s.recordCountLocked(), Buffered: len(s.pending), WriteFailed: s.writeFailed}
	if s.retain > 0 {
		status.RetentionDays = int(s.retain / (24 * time.Hour))
	}
	if s.archiveAfter > 0 {
		status.ArchiveDays = int(s.archiveAfter / (24 * time.Hour))
	}
	return status
}

// Record 只保存预览：两侧各最多 TracePreviewBytes，超限立即截断并标记。
// 任何序列化/脱敏失败都不影响真实工具调用结果。
func (s *TraceStore) Record(record TraceRecord) uint64 {
	return s.RecordWithFileDiff(record, "")
}

// RecordWithFileDiff records the preview and optionally stores a file diff in
// the disk sidecar. The original diff stays outside the trace record itself.
func (s *TraceStore) RecordWithFileDiff(record TraceRecord, fileDiff string) uint64 {
	if s == nil {
		return 0
	}
	// 全文副本必须在预览截断之前捕获；只给会被截断的记录写旁路，
	// 小 payload 的预览本身就是全文。
	var full *TraceFullRecord
	if s.mode == TraceModeDisk && (fileDiff != "" || traceNeedsFullCopy(record)) {
		built := buildTraceFullWithRedact(record, fileDiff, s.CommandRedactEnabled())
		full = &built
	}
	record.Arguments, record.Truncated = tracePreview(record.Arguments)
	// 列表摘要必须在脱敏之后从预览派生：直接截原文会把凭据带进列表。
	if record.ArgsSummary == "" {
		record.ArgsSummary = argsSummaryFromPreview(record.Tool, record.Arguments)
	}
	result, truncated := tracePreview(record.Result)
	record.Result = result
	if truncated {
		record.Truncated = true
	}
	if record.Command != nil && record.Command.trimWithRedact(s.CommandRedactEnabled()) {
		record.Truncated = true
	}
	record.Error = toolcore.RedactSecrets(record.Error, nil)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0
	}
	s.nextID++
	record.ID = s.nextID
	if len(record.ImagePreviewData) > 0 && record.StartedAt.IsZero() {
		record.StartedAt = time.Now().UTC()
	}
	record.ImagePreview = s.storeImagePreviewLocked(record.ID, record.StartedAt, record.ImagePreviewData, record.ImagePreviewMimeType)
	record.ImagePreviewData = nil
	record.ImagePreviewMimeType = ""
	if s.mode == TraceModeMemory {
		s.recordMemoryLocked(record)
		s.mu.Unlock()
		return record.ID
	}
	if full != nil {
		size := full.payloadBytes()
		if !s.writeFailed && s.pendingFullBytes+size > traceFullPendingBytes {
			s.flushLocked()
		}
		// ID 在锁内分配，全文旁路必须用同一条记录的 ID 才能按 detail 回读。
		full.ID = record.ID
		s.pendingFull = append(s.pendingFull, *full)
		s.pendingFullBytes += size
	}
	s.pending = append(s.pending, record)
	if !s.writeFailed && (len(s.pending) >= s.bufferSize || s.pendingFullBytes >= traceFullPendingBytes) {
		s.flushLocked()
	}
	id := record.ID
	s.mu.Unlock()
	return id
}

func (s *TraceStore) recordMemoryLocked(record TraceRecord) {
	if s.max == 0 || len(s.records) < s.max {
		s.records = append(s.records, record)
	} else {
		evict := len(s.records) - s.max + 1
		evicted := s.records[:evict]
		for i, old := range evicted {
			s.removeImagePreviewLocked(old)
			evicted[i] = TraceRecord{}
		}
		if cap(s.records) > len(s.records) {
			s.records = append(s.records[evict:], record)
		} else {
			if len(s.buf) < 2*s.max {
				s.buf = make([]TraceRecord, 2*s.max)
			}
			n := copy(s.buf, s.records[evict:])
			s.buf[n] = record
			clear(s.buf[n+1:])
			s.records = s.buf[:n+1]
		}
	}
}

// tracePreview 先裁扫描窗口再脱敏，最后裁到预览上限。顺序不能反：
// 脱敏代价与输入长度成正比，先对 MB 级文本跑正则会卡住调用方。
func tracePreview(value string) (string, bool) {
	return tracePreviewWith(value, TracePreviewBytes, redactTracePayload)
}

func tracePreviewLimit(value string, limit int) (string, bool) {
	return tracePreviewWith(value, limit, redactTracePayload)
}

// traceCommandPreview 在通用脱敏之外补命令行凭据规则；通用规则只认
// KEY=value，而 curl -H "Authorization: Bearer ..." 这类写法匹配不到。
func traceCommandPreview(value string, limit int) (string, bool) {
	return traceCommandPreviewWith(value, limit, true)
}

// traceCommandPreviewWith 是命令预览的统一分发：开启时走
// redactCommandPayload，关闭时完全直通原文（不套 redactTracePayload）。
// 必须直通而非退回通用脱敏：PASSWORD= 这类 KEY=value 会被通用层
// RedactSecrets 的 (password|token|secret)= 规则遮掉，退回通用层就不满足
// 「关闭时原文保留」。Arguments/Result 走的 redactTracePayload 与 Record
// 里预览 Error 的 RedactSecrets 仍不受此开关影响。
// 截断与 truncated 标记由 tracePreviewWith 照常处理，两态一致。
func traceCommandPreviewWith(value string, limit int, redactEnabled bool) (string, bool) {
	if !redactEnabled {
		return tracePreviewWith(value, limit, identityRedact)
	}
	return tracePreviewWith(value, limit, redactCommandPayload)
}

func identityRedact(value string) string { return value }

// commandRedactFunc 返回命令脱敏开关对应的函数，供需要把脱敏器作为参数
// 传递的调用方使用（buildTraceFull、FileDiffPreview 的带参版本）。
func commandRedactFunc(enabled bool) func(string) string {
	if !enabled {
		return identityRedact
	}
	return redactCommandPayload
}

func tracePreviewWith(value string, limit int, redact func(string) string) (string, bool) {
	truncated := false
	// 扫描窗口是上限的两倍（留脱敏收缩余量），但不低于
	// traceRedactionScanBytes：全文旁路用更大的上限时窗口必须跟着放大，
	// 否则“全文”会被隐式钉在 16 KiB。
	scan := max(traceRedactionScanBytes, 2*limit)
	if len(value) > scan {
		value = value[:scan]
		truncated = true
	}
	value = redact(value)
	if len(value) > limit {
		value = traceCut(value, limit)
		truncated = true
	}
	if truncated {
		value += traceTruncatedMarker
	}
	return value, truncated
}

// JSON 参数里的凭据是 "token": "..." 形式，不带等号，默认命令输出规则
// 匹配不到。这里在通用脱敏之后补一层 JSON 键值脱敏，只影响 trace 预览。
var traceJSONSecretPattern = regexp.MustCompile(`(?i)"(token|password|secret|api[_-]?key|authorization|access[_-]?token|refresh[_-]?token|private[_-]?key)"\s*:\s*"(?:[^"\\]|\\.)*"`)

func redactTracePayload(value string) string {
	out := toolcore.RedactSecrets(value, nil)
	if strings.IndexByte(out, ':') < 0 || strings.IndexByte(out, '"') < 0 || !hasAnyTraceSecretKeyword(out) {
		return out
	}
	out = traceJSONSecretPattern.ReplaceAllStringFunc(out, traceJSONSecretReplacement)
	return traceJSONOpenSecretPattern.ReplaceAllStringFunc(out, traceJSONSecretReplacement)
}

func hasAnyTraceSecretKeyword(s string) bool {
	return containsFold(s, "token") ||
		containsFold(s, "password") ||
		containsFold(s, "secret") ||
		containsFold(s, "key") ||
		containsFold(s, "authorization")
}

// traceJSONOpenSecretPattern 处理“截断正好落在敏感值中间”的尾巴：预截断后
// 未闭合的字符串匹配不到键值规则，若不额外抹掉，预览会把凭据前缀带出去。
// 只匹配到文本结尾的未闭合值，合法 JSON 不会命中。
var traceJSONOpenSecretPattern = regexp.MustCompile(`(?i)"(token|password|secret|api[_-]?key|authorization|access[_-]?token|refresh[_-]?token|private[_-]?key)"\s*:\s*"(?:[^"\\]|\\.)*$`)

func traceJSONSecretReplacement(match string) string {
	index := strings.Index(match, ":")
	if index < 0 {
		return "***"
	}
	return match[:index+1] + `"***"`
}

// RecordByID 返回保留窗口内指定 ID 的完整记录，供详情页按需读取；
// 列表接口只带摘要，避免一次拉取全部大 payload。
func (s *TraceStore) RecordByID(id uint64) (TraceRecord, bool) {
	if s == nil || id == 0 {
		return TraceRecord{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.recordByIDLocked(id)
}

func (s *TraceStore) recordByIDLocked(id uint64) (TraceRecord, bool) {
	records := s.records
	if s.mode == TraceModeDisk {
		records = s.pending
	}
	if i := traceRecordUpperBound(records, id); i < len(records) && records[i].ID == id {
		return records[i], true
	}
	if entry := s.archive.recordByID(id); entry != nil {
		var reader traceArchiveReader
		defer reader.close()
		var record TraceRecord
		if reader.read(s.root, entry.traceArchiveLocation, &record) && record.ID == id {
			return record, true
		}
	}
	return TraceRecord{}, false
}

func (s *TraceStore) recordCountLocked() int {
	return len(s.records) + len(s.pending) + len(s.archive.legacy)
}

func traceRecordUpperBound(records []TraceRecord, before uint64) int {
	if before == 0 {
		return len(records)
	}
	return sort.Search(len(records), func(i int) bool { return records[i].ID >= before })
}

// visitRecordsLocked walks newest first and stops when visit returns false.
// A disk query can use indexed metadata to skip reading unrelated payloads.
func (s *TraceStore) visitRecordsLocked(cursor bool, before uint64, accept func(*traceArchiveRecord) bool, visit func(TraceRecord) bool) {
	records := s.records
	if s.mode == TraceModeDisk {
		records = s.pending
	}
	end := len(records)
	if cursor {
		end = traceRecordUpperBound(records, before)
	}
	for i := end - 1; i >= 0; i-- {
		if !visit(records[i]) {
			return
		}
	}
	s.archive.visit(s.root, cursor, before, accept, visit)
}

// Query 从新到旧过滤，保证 UI 打开即看到最近一次调用。
func (s *TraceStore) Query(query TraceQuery) []TraceRecord {
	if s == nil {
		return nil
	}
	query.Cursor = false // Query retains the legacy order. QueryPage supports cursors.
	return s.filterRecords(query, traceQueryLimitOf(query.Limit))
}

// QueryPage returns a page and reports whether another matching record exists.
// Cursor pages use descending IDs with BeforeID as an exclusive upper bound.
func (s *TraceStore) QueryPage(query TraceQuery) ([]TraceRecord, bool) {
	if s == nil {
		return nil, false
	}
	limit := traceQueryLimitOf(query.Limit)
	records := s.filterRecords(query, limit+1)
	if len(records) > limit {
		return records[:limit], true
	}
	return records, false
}

func traceQueryLimitOf(limit int) int {
	if limit <= 0 {
		return traceDefaultLimit
	}
	if limit > traceQueryLimit {
		return traceQueryLimit
	}
	return limit
}

// ExportRecords returns matching previews in legacy list order. A nonpositive
// limit returns all matches. Callers needing bounded batches can use QueryPage
// with Cursor enabled to export in descending ID order.
func (s *TraceStore) ExportRecords(query TraceQuery) []TraceRecord {
	if s == nil {
		return []TraceRecord{}
	}
	query.Cursor = false
	out := s.filterRecords(query, query.Limit)
	if out == nil {
		return []TraceRecord{}
	}
	return out
}

func (s *TraceStore) filterRecords(query TraceQuery, limit int) []TraceRecord {
	needle := strings.ToLower(strings.TrimSpace(query.Query))
	toolFilter := strings.TrimSpace(query.Tool)
	sourceFilter := strings.TrimSpace(query.Source)
	taskIDFilter := strings.TrimSpace(query.TaskID)
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))
	outcomeFilter := strings.ToLower(strings.TrimSpace(query.Outcome))
	if !validTraceStatusFilter(statusFilter) || !validTraceOutcomeFilter(outcomeFilter) {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	capacity := limit
	if capacity <= 0 {
		capacity = traceQueryLimit
	}
	out := make([]TraceRecord, 0, min(capacity, s.recordCountLocked()))
	var accept func(*traceArchiveRecord) bool
	if toolFilter != "" || taskIDFilter != "" {
		accept = func(entry *traceArchiveRecord) bool {
			if toolFilter != "" && entry.tool != toolFilter {
				return false
			}
			if taskIDFilter != "" && entry.taskID != taskIDFilter {
				return false
			}
			return true
		}
	}
	s.visitRecordsLocked(query.Cursor, query.BeforeID, accept, func(record TraceRecord) bool {
		if !traceRecordMatches(record, needle, toolFilter, sourceFilter, taskIDFilter, statusFilter, outcomeFilter) {
			return true
		}
		if query.Summary {
			record = record.Summary()
		}
		out = append(out, record)
		return limit <= 0 || len(out) < limit
	})
	return out
}

func validTraceStatusFilter(statusFilter string) bool {
	switch statusFilter {
	case "", "all", "success", "error":
		return true
	default:
		return false
	}
}

func validTraceOutcomeFilter(outcomeFilter string) bool {
	return outcomeFilter == "" || outcomeFilter == "success" || outcomeFilter == "error"
}

func traceRecordMatches(record TraceRecord, needle, toolFilter, sourceFilter, taskIDFilter, statusFilter, outcomeFilter string) bool {
	if toolFilter != "" && record.Tool != toolFilter {
		return false
	}
	if sourceFilter != "" && string(record.Source) != sourceFilter {
		return false
	}
	if taskIDFilter != "" && record.TaskID != taskIDFilter {
		return false
	}
	switch statusFilter {
	case "success":
		if !record.Success {
			return false
		}
	case "error":
		if record.Success {
			return false
		}
	}
	if outcomeFilter != "" && traceRecordOutcome(record) != outcomeFilter {
		return false
	}
	return needle == "" || traceMatches(record, needle)
}

func traceRecordOutcome(record TraceRecord) string {
	if !record.Success {
		return "error"
	}
	command := record.Command
	if command == nil {
		return "success"
	}
	if command.TimedOut || command.Status == "timeout" || command.Status == "killed" {
		return "error"
	}
	// Async snapshots can still say running after terminal evidence is available.
	if command.CommandOK != nil {
		if *command.CommandOK {
			return "success"
		}
		return "error"
	}
	if command.ExitCode != nil {
		if *command.ExitCode == 0 {
			return "success"
		}
		return "error"
	}
	if command.Status == "running" {
		return "running"
	}
	return "success"
}

// Clear discards pending records and deletes the retained archive and sidecars.
// It counts records that were visible before the clear, including pending writes.
func (s *TraceStore) Clear() (int, error) {
	if s == nil {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cleared := s.recordCountLocked()
	s.records = nil
	s.buf = nil
	s.pending = nil
	s.pendingFull = nil
	s.pendingFullBytes = 0
	s.writeFailed = false
	s.imagePreviews = make(map[uint64]traceImagePreviewData)
	s.imagePreviewBytes = 0
	if s.mode != TraceModeDisk {
		return cleared, nil
	}
	s.archive = traceArchive{full: make(map[uint64]traceArchiveLocation)}
	s.invalidateDiskBytes()
	return cleared, errors.Join(
		removeTraceArchiveFiles(s.root, ""),
		removeTraceArchiveFiles(s.fullDir(), ""),
		s.clearImagePreviewsLocked(),
	)
}

// Summary 去掉正文只保留摘要。这里复制 Command 与 FileChanges
// 而不是原地修改：记录本身仍在保留窗口里，摘要投影不能破坏后续详情读取。
func (record TraceRecord) Summary() TraceRecord {
	// 旧记录落盘时还没有 ArgsSummary：投影时从已脱敏预览现场派生，
	// 这样存量 trace 在列表里也能分出动作，不必等新调用攒够。
	if record.ArgsSummary == "" {
		record.ArgsSummary = argsSummaryFromPreview(record.Tool, record.Arguments)
	}
	record.Arguments = ""
	record.Result = ""
	if record.Command != nil {
		command := *record.Command
		command.Command = ""
		command.Stdout = ""
		command.Stderr = ""
		record.Command = &command
	}
	// FileChanges 的 Diff 与命令输出同属正文：列表页只需要路径与增删计数，
	// 保留 diff 会让 100 条记录多传几百 KB，违背 summary 模式的体积约定。
	// Truncated 保留，UI 据此知道详情里还有被截断的 diff 可看。
	if len(record.FileChanges) > 0 {
		changes := make([]FileChange, len(record.FileChanges))
		copy(changes, record.FileChanges)
		for index := range changes {
			changes[index].Diff = ""
		}
		record.FileChanges = changes
	}
	return record
}

func traceMatches(record TraceRecord, needle string) bool {
	if len(needle) != 0 && needle[0] >= '0' && needle[0] <= '9' && strings.Contains(strconv.FormatUint(record.ID, 10), needle) {
		return true
	}
	if containsFold(record.Tool, needle) ||
		containsFold(string(record.Source), needle) ||
		containsFold(record.UserAgent, needle) ||
		containsFold(record.TaskID, needle) ||
		containsFold(record.ErrorCode, needle) ||
		containsFold(record.TraceID, needle) ||
		containsFold(record.Error, needle) ||
		containsFold(record.Intent, needle) ||
		containsFold(record.Arguments, needle) ||
		containsFold(record.Result, needle) {
		return true
	}
	if record.Command != nil && commandMatchesFold(record.Command, needle) {
		return true
	}
	return false
}

func commandMatchesFold(c *CommandTrace, needle string) bool {
	return containsFold(c.Summary, needle) ||
		containsFold(c.Command, needle) ||
		containsFold(c.Workdir, needle) ||
		containsFold(c.Runtime, needle) ||
		containsFold(c.SessionID, needle) ||
		containsFold(c.Status, needle) ||
		containsFold(c.Action, needle) ||
		containsFold(c.SkillRef, needle) ||
		containsFold(c.Stdout, needle) ||
		containsFold(c.Stderr, needle)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// containsFold reports whether haystack contains lowercase needle case-insensitively
// without allocating on ASCII inputs, falling back to strings.ToLower for non-ASCII UTF-8.
func containsFold(haystack, needleLower string) bool {
	if needleLower == "" {
		return true
	}
	if len(haystack) < len(needleLower) {
		return false
	}
	if isASCII(needleLower) {
		prefix := lowercaseASCIIPrefix(haystack)
		if prefix == len(haystack) {
			return strings.Contains(haystack, needleLower)
		}
		if haystack[prefix] < utf8.RuneSelf && isASCII(haystack[prefix+1:]) {
			return containsASCIIFold(haystack, needleLower)
		}
	}
	return strings.Contains(strings.ToLower(haystack), needleLower)
}

// lowercaseASCIIPrefix returns the number of leading bytes without A-Z or
// non-ASCII characters. For ASCII bytes, adding 0x80 minus a threshold sets
// the high bit at or above that threshold, without carrying into another byte.
func lowercaseASCIIPrefix(text string) int {
	const (
		onePerByte = 0x0101010101010101
		highBits   = 0x8080808080808080
		atLeastA   = onePerByte * (0x80 - 'A')
		pastZ      = onePerByte * (0x80 - ('Z' + 1))
	)
	scanned := 0
	for len(text)-scanned >= 8 {
		word := binary.LittleEndian.Uint64([]byte(text[scanned : scanned+8]))
		if word&highBits != 0 || ((word+atLeastA)&^(word+pastZ))&highBits != 0 {
			break
		}
		scanned += 8
	}
	for ; scanned < len(text); scanned++ {
		c := text[scanned]
		if c >= utf8.RuneSelf || 'A' <= c && c <= 'Z' {
			break
		}
	}
	return scanned
}

func containsASCIIFold(haystack, needleLower string) bool {
	n := len(needleLower)
	limit := len(haystack) - n
	first := needleLower[0]
	for i := 0; i <= limit; i++ {
		c := haystack[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			hc := haystack[i+j]
			if hc >= 'A' && hc <= 'Z' {
				hc += 'a' - 'A'
			}
			if hc != needleLower[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// TaskRecords 返回指定 task_id 的调用记录（新到旧），供任务活动聚合。
// 这里必须精确匹配任务 ID：自由文本 Query 是子串搜索，会把碰巧包含
// 同名子串的其他调用混进任务活动里。
func (s *TraceStore) TaskRecords(taskID string) []TraceRecord {
	if s == nil {
		return nil
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return []TraceRecord{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TraceRecord, 0)
	accept := func(entry *traceArchiveRecord) bool { return entry.taskID == taskID }
	s.visitRecordsLocked(false, 0, accept, func(record TraceRecord) bool {
		if record.TaskID == taskID {
			out = append(out, record)
		}
		return true
	})
	return out
}

// FileChanges 返回当前保留窗口内的文件变更条目（新到旧）。
// 过滤基于路径子串，大小写不敏感；limit<=0 使用默认值。
func (s *TraceStore) FileChanges(query string, limit int) []FileChangeEntry {
	return s.fileChanges(query, traceQueryLimitOf(limit), false)
}

// FileChangeSummaries 返回文件变更的计数与路径，供 Web 汇总使用。多读取一条
// 区分恰好到达上限与确实还有历史，避免把样本误报为全部。
func (s *TraceStore) FileChangeSummaries(query string) ([]FileChangeEntry, bool) {
	const limit = 10000
	changes := s.fileChanges(query, limit+1, true)
	if len(changes) > limit {
		return changes[:limit], true
	}
	return changes, false
}

func (s *TraceStore) fileChanges(query string, limit int, summary bool) []FileChangeEntry {
	if s == nil {
		return nil
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FileChangeEntry, 0, min(limit, s.recordCountLocked()))
	accept := func(entry *traceArchiveRecord) bool { return entry.hasFileChanges }
	s.visitRecordsLocked(false, 0, accept, func(record TraceRecord) bool {
		for j := len(record.FileChanges) - 1; j >= 0; j-- {
			change := record.FileChanges[j]
			if needle != "" {
				if strings.IndexByte(needle, '\n') >= 0 {
					if !strings.Contains(strings.ToLower(change.Path+"\n"+change.MoveTo+"\n"+change.Action+"\n"+change.Diff), needle) {
						continue
					}
				} else if !containsFold(change.Path, needle) && !containsFold(change.MoveTo, needle) && !containsFold(change.Action, needle) && !containsFold(change.Diff, needle) {
					continue
				}
			}
			diff := change.Diff
			if summary {
				diff = ""
			}
			out = append(out, FileChangeEntry{
				ID: record.ID, TraceID: record.TraceID, TaskID: record.TaskID, Tool: record.Tool, Source: record.Source,
				StartedAt: record.StartedAt, Success: record.Success,
				Path: change.Path, Action: change.Action,
				MoveTo: change.MoveTo, ProjectRoot: change.ProjectRoot,
				Insertions: change.Insertions, Deletions: change.Deletions,
				Diff: diff, Truncated: change.Truncated,
			})
			if len(out) >= limit {
				return false
			}
		}
		return true
	})
	return out
}

// ToolNames 返回当前窗口内出现过的工具名，供 UI 构建筛选器。
func (s *TraceStore) ToolNames() []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]struct{}{}
	for _, record := range s.records {
		seen[record.Tool] = struct{}{}
	}
	for _, record := range s.pending {
		seen[record.Tool] = struct{}{}
	}
	for _, entry := range s.archive.legacy {
		seen[entry.tool] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *TraceStore) Close() error {
	if s == nil {
		return nil
	}
	s.closeOne.Do(func() {
		if s.mode == TraceModeDisk {
			close(s.stop)
			<-s.done
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closed = true
		if s.mode == TraceModeDisk {
			s.closeErr = s.flushLocked()
		}
	})
	return s.closeErr
}

func (s *TraceStore) flushLoop() {
	ticker := time.NewTicker(s.flushEvery)
	defer ticker.Stop()
	defer close(s.done)
	cleanup := time.NewTicker(6 * time.Hour)
	defer cleanup.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.mu.Lock()
			s.flushLocked()
			s.mu.Unlock()
		case <-cleanup.C:
			s.cleanupExpired()
		}
	}
}

// Callers hold the write lock so reads see entries either pending or indexed.
// On an I/O error the timer retries uncommitted records without duplicating
// the prefix already written and indexed.
func (s *TraceStore) flushLocked() error {
	if len(s.pending) == 0 && len(s.pendingFull) == 0 {
		return nil
	}
	name := traceDay(time.Now()) + ".jsonl"
	written, previewErr := appendTraceArchive(s.root, name, s.pending, s.archive.add)
	s.pending = tracePendingSuffix(s.pending, written)
	fullErr := s.flushFullLocked(name)
	s.invalidateDiskBytes()
	err := errors.Join(previewErr, fullErr)
	if err != nil && !s.writeFailed {
		slog.Warn("write trace archive", "error", err)
	}
	s.writeFailed = err != nil
	return err
}

func tracePendingSuffix[T any](pending []T, written int) []T {
	clear(pending[:written])
	if written == len(pending) {
		return pending[:0]
	}
	return pending[written:]
}

func (s *TraceStore) flushFullLocked(name string) error {
	if len(s.pendingFull) == 0 {
		return nil
	}
	if err := os.MkdirAll(s.fullDir(), 0o700); err != nil {
		return err
	}
	written, err := appendTraceArchive(s.fullDir(), name, s.pendingFull, func(record TraceFullRecord, location traceArchiveLocation) {
		s.archive.full[record.ID] = location
		s.pendingFullBytes -= record.payloadBytes()
	})
	s.pendingFull = tracePendingSuffix(s.pendingFull, written)
	return err
}

func (s *TraceStore) retentionCutoff() string {
	if s.retain <= 0 {
		return ""
	}
	return traceDay(time.Now().Add(-s.retain))
}

func (s *TraceStore) cleanupExpired() {
	if s == nil || s.mode != TraceModeDisk || s.root == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// 先归档再清理：归档阈值必然小于保留阈值，否则压缩永远轮不到。
	s.archiveExpiredLocked()
	cutoff := s.retentionCutoff()
	if cutoff == "" {
		s.invalidateDiskBytes()
		return
	}
	_ = removeTraceArchiveFiles(s.root, cutoff)
	_ = removeTraceArchiveFiles(s.fullDir(), cutoff)
	s.archive.removeBefore(cutoff)
	s.cleanImagePreviews(cutoff)
	s.invalidateDiskBytes()
}

func traceDay(t time.Time) string { return t.Format("2006-01-02") }
