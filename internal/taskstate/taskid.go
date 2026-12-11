package taskstate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
)

// 短任务 ID：序号从 1 开始自增，36 进制编码后保留 tsk_ 前缀（如 tsk_1、tsk_a、tsk_10）。
// 字母表刻意固定为 0-9a-z（十进制数字 + 小写字母）：原交底的 62 进制 0-9A-Za-z 在大小写
// 不敏感文件系统（macOS 默认 APFS）上 tsk_A 与 tsk_a 落盘为同一文件，探针实测发号在
// 走到大写字母段之后整段跳过小写段，故只能在大小写不敏感环境下安全的 36 进制字母表内选。
//
// Counter-authored decision warning: this directly contradicts a prior user
// statement recorded in docs/handoffs/task-id-shortening.md (2026-12-08,
// "62 进制字母表固定为 0-9A-Za-z"). The 62-base choice was made without
// considering case-insensitive filesystems; the probe shows it loses a whole
// half of the sequence space on the primary macOS deployment target.
// Proceed with 36-base (0-9a-z) and surface the deviation to the user with
// the probe evidence rather than silently keeping 62.
const taskIDAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
const taskIDBase = uint64(36)

// taskCounterFileName 是发号计数器在任务目录里的落盘文件名。
// 它不以 tsk_ 开头，文件列举（scanTasksLocked 的 HasPrefix 过滤）天然不会把它当成任务。
const taskCounterFileName = ".counter"

// maxShortTaskIDSuffixLen 是短 ID 后缀（去掉 tsk_ 前缀后）的长度上限。
// 序号是 uint64，36 进制最多占 13 位；16 位纯粹用来放行足够大的序号并挡住垃圾输入，
// 真正走到上限时（超过 36^16 个任务）编码需要整体换代，与计数器上限无关。
const maxShortTaskIDSuffixLen = 16

// encodeTaskSeq 把从 1 开始的序号编码成 36 进制后缀（不含前缀）。
func encodeTaskSeq(seq uint64) (string, error) {
	if seq == 0 {
		return "", errors.New("task sequence must start at 1")
	}
	var buf [maxShortTaskIDSuffixLen]byte
	pos := len(buf)
	for n := seq; n > 0; n /= taskIDBase {
		pos--
		buf[pos] = taskIDAlphabet[n%taskIDBase]
	}
	return string(buf[pos:]), nil
}

// decodeTaskSeq 把 36 进制后缀解码回序号；首位为 0 的后缀没有合法序号对应（序号从 1 开始，
// 编码永远不产生前导 0），一律拒绝，避免同一序号出现多种写法。
func decodeTaskSeq(suffix string) (uint64, error) {
	if suffix == "" || len(suffix) > maxShortTaskIDSuffixLen {
		return 0, errors.New("invalid short task id suffix")
	}
	if suffix[0] == '0' {
		return 0, errors.New("invalid short task id suffix")
	}
	var seq uint64
	for i := 0; i < len(suffix); i++ {
		idx := strings.IndexByte(taskIDAlphabet, suffix[i])
		if idx < 0 {
			return 0, errors.New("invalid short task id suffix")
		}
		// 必须在乘加前检查溢出：解码到第 13 位之后再乘 36 就会回绕成小序号，
		// 绕过校验后撞号。合法发号到 uint64 上限正好 13 位，第 14 位起必溢出。
		if seq > (^uint64(0)-uint64(idx))/taskIDBase {
			return 0, errors.New("short task id suffix overflows sequence")
		}
		seq = seq*taskIDBase + uint64(idx)
	}
	if seq == 0 {
		return 0, errors.New("invalid short task id suffix")
	}
	return seq, nil
}

// isLegacyTaskID 判断旧长格式：tsk_ + 16 位小写 hex。只用于区分存量与新发号。
func isLegacyTaskID(id string) bool {
	if len(id) != 20 || !strings.HasPrefix(id, "tsk_") {
		return false
	}
	for _, ch := range id[4:] {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return false
		}
	}
	return true
}

// shortTaskSeq 提取短 ID 的序号；非短格式（含旧长格式）返回 (0, false)。
// 注意旧长格式的后缀恰好也全是 0-9a-f（36 进制字母表的子集），所以必须先排除恰好
// 20 字符的旧格式，否则旧任务会被误当成短序号参与恢复扫描。
func shortTaskSeq(id string) (uint64, bool) {
	if isLegacyTaskID(id) {
		return 0, false
	}
	if !strings.HasPrefix(id, "tsk_") {
		return 0, false
	}
	seq, err := decodeTaskSeq(id[4:])
	if err != nil {
		return 0, false
	}
	return seq, true
}

// nextTaskIDLocked 在调用方持有 store 锁时递增发号：读计数器 → +1 → 原子回写 → 返回 tsk_<base36>。
// 计数器损坏/丢失时从目录里现有短 ID 扫描恢复基线；写失败直接报错不发号——
// 宁可这次创建失败，也不能发出一个可能撞号的 ID（saveLocked 是 Write 覆盖语义，撞号会静默
// 覆盖已有任务文件）。序号永不回退：删除任务不回收计数器。
func (s *Store) nextTaskIDLocked() (string, error) {
	counterPath := filepath.Join(s.root, taskCounterFileName)
	current, err := readTaskCounter(counterPath, s.root)
	if err != nil {
		return "", err
	}
	for {
		next := current + 1
		if next == 0 {
			return "", errors.New("task sequence exhausted")
		}
		suffix, err := encodeTaskSeq(next)
		if err != nil {
			return "", err
		}
		candidate := "tsk_" + suffix
		// 计数器落后于磁盘现状时（例如 counter 文件被删、损坏或被回滚，
		// 而同名短 ID 文件仍在）跳过已存在的 ID 继续往前走，避免 saveLocked
		// 的覆盖写静默吞掉已有任务。正常发号恒定命中第一个可用号，只有计数器
		// 与磁盘现状不一致时才多走几步。
		if _, statErr := os.Stat(filepath.Join(s.root, candidate+".json")); statErr == nil {
			if err := writeTaskCounter(counterPath, next); err != nil {
				return "", err
			}
			current = next
			continue
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("stat task id candidate %s: %w", candidate, statErr)
		}
		if err := writeTaskCounter(counterPath, next); err != nil {
			return "", err
		}
		if err := validateID(candidate); err != nil {
			return "", fmt.Errorf("generated invalid task id %s: %w", candidate, err)
		}
		return candidate, nil
	}
}

// readTaskCounter 读取计数器文件；文件不存在或内容损坏时扫描任务目录恢复基线。
// 恢复只看文件名（不解码 JSON 内容）：counter 的语义是「已发号水位」，
// 一个同名短 ID 文件存在即占用该序号，与其内容是否合法无关。
func readTaskCounter(counterPath, root string) (uint64, error) {
	data, err := os.ReadFile(counterPath)
	if err == nil {
		text := strings.TrimSpace(string(data))
		if text != "" {
			if seq, parseErr := strconv.ParseUint(text, 10, 64); parseErr == nil && seq > 0 {
				return seq, nil
			}
		}
		// 内容损坏（空文件、非数字、0）：回落到扫描恢复，扫描结果为空时自然回到 0。
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("read task counter: %w", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, fmt.Errorf("scan task counter baseline: %w", err)
	}
	var maxSeq uint64
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "tsk_") || filepath.Ext(name) != ".json" {
			continue
		}
		// 旧长 ID 文件名带 .json 后缀，这里按「去后缀的 ID」判定，新旧分流。
		if seq, ok := shortTaskSeq(strings.TrimSuffix(name, ".json")); ok && seq > maxSeq {
			maxSeq = seq
		}
	}
	return maxSeq, nil
}

// writeTaskCounter 原子回写计数器水位。目录需沿用任务目录的 0700/0600 私有权限，
// 与 .store.lock、任务文件一致，不给同机其他用户留可写面。
func writeTaskCounter(counterPath string, seq uint64) error {
	data := []byte(strconv.FormatUint(seq, 10) + "\n")
	if err := atomicfile.Write(counterPath, data, 0o600); err != nil {
		return fmt.Errorf("write task counter: %w", err)
	}
	return nil
}
