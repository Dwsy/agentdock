package observability

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TmpFilesDirName 是 tmp 文件柜的操作根目录：<AgentDockHome>/tmp，与命令
// 输出外挂写入方（tool/command attachSpilledOutput）及 spill_cleanup 的
// 扫描目录完全一致。调用方（app 层）负责把 AgentDockHome 拼进来。
const TmpFilesDirName = "tmp"

// TmpFileListLimit 是单次列表返回的文件数上限。总数与总字节始终统计目录
// 里的全部普通文件；超过上限时返回最大的前 N 个并把 Truncated 置位。
const TmpFileListLimit = 500

// TmpFilePreviewMaxBytes 是预览内容返回的字节上限（64 KiB）。文件更大时
// 只返回前缀并把 Truncated 置位，不做分页续读（MVP）。
const TmpFilePreviewMaxBytes = 64 * 1024

// TmpFileKindCommandOutput 标记命令输出外挂文件（command-output-*.txt），
// 分类规则与 spill_cleanup 的 isSpilledOutputFile 共用同一份事实来源：
// 自动过期清理只认这一类，other 类文件只能在文件柜里逐个手动删除。
const TmpFileKindCommandOutput = "command-output"

// TmpFileKindOther 是其余直下普通文件（配置、日志片段、用户误放的文件等）。
const TmpFileKindOther = "other"

// TmpFileErrorCodes 是文件柜的稳定错误码，app 层原样映射成 ToolError.Code，
// 前端按 code 分支展示，不解析 message 文本。
const (
	TmpFileErrInvalidName  = "TMP_FILE_INVALID_NAME"
	TmpFileErrNotFound     = "TMP_FILE_NOT_FOUND"
	TmpFileErrNotRegular   = "TMP_FILE_NOT_REGULAR"
	TmpFileErrBinary       = "TMP_FILE_BINARY"
	TmpFileErrPreviewLarge = "TMP_FILE_PREVIEW_TOO_LARGE"
)

// TmpFileError 是文件柜领域错误：Code 进 API 契约，Message 给人看。
type TmpFileError struct {
	Code    string
	Message string
}

func (e *TmpFileError) Error() string { return e.Message }

func tmpFileError(code, format string, args ...any) *TmpFileError {
	return &TmpFileError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// TmpFileItem 是列表里的一项。字段名即 JSON 契约（snake_case），前端不改名。
type TmpFileItem struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Kind    string    `json:"kind"`
}

// TmpFileList 是目录直下普通文件的柜面视图。TotalCount/TotalBytes 统计
// 全部文件（截断前）；Files 已按 Size 倒序（同大小按 Name 正序保证稳定），
// 最多 TmpFileListLimit 项。
type TmpFileList struct {
	Files      []TmpFileItem `json:"files"`
	TotalCount int           `json:"total_count"`
	TotalBytes int64         `json:"total_bytes"`
	Truncated  bool          `json:"truncated"`
}

// TmpFilePreview 是单个文件的文本预览。Content 长度不超过
// TmpFilePreviewMaxBytes；Truncated 表示源文件比 Content 更长。
type TmpFilePreview struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"mod_time"`
	Kind      string    `json:"kind"`
	Content   string    `json:"content"`
	Truncated bool      `json:"truncated"`
}

// tmpFileKind 按文件名把普通文件分成两类，判定复用 spill 清理的外挂命名规则。
func tmpFileKind(name string) string {
	if isSpilledOutputFile(name) {
		return TmpFileKindCommandOutput
	}
	return TmpFileKindOther
}

// validateTmpFileName 只接受 basename：拒绝空名、. 与 ..、任何路径分隔符、
// NUL 与绝对路径。第一道防线是「名字里根本没有分隔符」，这样 Join(dir,name)
// 天然落在 tmp 直下，不存在 ../ 之类的穿越写法。
func validateTmpFileName(name string) error {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsRune(name, '\x00') ||
		strings.Contains(name, "/") || strings.Contains(name, "\\") ||
		filepath.IsAbs(name) || filepath.Base(name) != name {
		return tmpFileError(TmpFileErrInvalidName, "文件名不合法，只接受「tmp」目录下的纯文件名：%q", name)
	}
	return nil
}

// resolveTmpFile 把 (dir, name) 解析为 tmp 直下的普通文件路径，供预览与
// 单删共用同一条校验链：
//  1. basename 校验（见 validateTmpFileName）；
//  2. Lstat 且只允许普通文件——目录、符号链接（哪怕指向普通文件）、
//     设备/FIFO 一律拒绝；
//  3. EvalSymlinks 后真实路径必须等于「解析后的 tmp 目录/name」，挡住
//     中间目录本身被换成符号链接的逃逸。
//
// 注意 Lstat 与 Open/Remove 之间存在本地 TOCTOU 窗口：能在窗口里换文件
// 的攻击者需要对 tmp 目录有写权限，而该目录的写者本就是本机工具进程；
// MVP 接受这一残余风险，不为此引入 OpenRoot 之类的平台专用路径。
func resolveTmpFile(dir, name string) (string, os.FileInfo, error) {
	if err := validateTmpFileName(name); err != nil {
		return "", nil, err
	}
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || cleanDir == "." {
		return "", nil, tmpFileError(TmpFileErrInvalidName, "「tmp」目录未配置")
	}
	full := filepath.Join(cleanDir, name)
	info, err := os.Lstat(full)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, tmpFileError(TmpFileErrNotFound, "临时文件不存在：%s", name)
		}
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, tmpFileError(TmpFileErrNotRegular, "目标不是普通文件，已拒绝：%s", name)
	}
	if resolvedDir, dirErr := filepath.EvalSymlinks(cleanDir); dirErr == nil {
		resolved, resolveErr := filepath.EvalSymlinks(full)
		if resolveErr != nil || resolved != filepath.Join(resolvedDir, name) {
			return "", nil, tmpFileError(TmpFileErrInvalidName, "临时文件解析后逃出了「tmp」目录：%s", name)
		}
	}
	return full, info, nil
}

// ListTmpFiles 列出 dir 直下的普通文件（不递归）。目录不存在返回空列表
// 而不是错误——文件柜在干净安装上就是空的。单文件在扫描间隙消失或被换掉
// 时跳过该文件，不让一行竞态毁掉整次列表；但不会把它计入总数。
// 符号链接与目录同样不在列表内（其本身不是可管理的普通文件）。
func ListTmpFiles(dir string) (TmpFileList, error) {
	list := TmpFileList{Files: []TmpFileItem{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return list, nil
		}
		return list, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(dir, entry.Name()))
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		list.TotalCount++
		list.TotalBytes += info.Size()
		list.Files = append(list.Files, TmpFileItem{
			Name:    entry.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Kind:    tmpFileKind(entry.Name()),
		})
	}
	sort.Slice(list.Files, func(i, j int) bool {
		if list.Files[i].Size != list.Files[j].Size {
			return list.Files[i].Size > list.Files[j].Size
		}
		return list.Files[i].Name < list.Files[j].Name
	})
	if len(list.Files) > TmpFileListLimit {
		list.Truncated = true
		list.Files = list.Files[:TmpFileListLimit]
	}
	return list, nil
}

// ReadTmpFilePreview 只给文本类小文件做预览：超过上限截断并置 Truncated。
// 二进制判定用 NUL 字节启发式：抽样范围内出现 NUL 就整单拒绝
// （TMP_FILE_BINARY），只回元信息由调用方展示——把二进制塞进 JSON 文本
// 字段只会毁掉渲染。含 ANSI 转义的命令输出没有 NUL，按文本正常返回。
func ReadTmpFilePreview(dir, name string) (TmpFilePreview, error) {
	path, info, err := resolveTmpFile(dir, name)
	if err != nil {
		return TmpFilePreview{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return TmpFilePreview{}, tmpFileError(TmpFileErrNotFound, "临时文件不存在：%s", name)
		}
		return TmpFilePreview{}, err
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, TmpFilePreviewMaxBytes+1))
	if err != nil {
		return TmpFilePreview{}, err
	}
	if bytes.Contains(buf, []byte{0}) {
		return TmpFilePreview{}, tmpFileError(TmpFileErrBinary, "二进制文件不支持预览：%s", name)
	}
	truncated := len(buf) > TmpFilePreviewMaxBytes
	if truncated {
		buf = buf[:TmpFilePreviewMaxBytes]
	}
	return TmpFilePreview{
		Name:      name,
		Size:      info.Size(),
		ModTime:   info.ModTime(),
		Kind:      tmpFileKind(name),
		Content:   string(buf),
		Truncated: truncated,
	}, nil
}

// DeleteTmpFile 只删 tmp 直下的普通文件，返回被删文件的元信息供前端回执。
// 目录、符号链接、越界路径在 resolveTmpFile 处统一拒绝；os.Remove 本身
// 也不会跟随符号链接删除目标——双重保险下删错面的后果被关在子系统里。
func DeleteTmpFile(dir, name string) (TmpFileItem, error) {
	path, info, err := resolveTmpFile(dir, name)
	if err != nil {
		return TmpFileItem{}, err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return TmpFileItem{}, tmpFileError(TmpFileErrNotFound, "临时文件不存在：%s", name)
		}
		return TmpFileItem{}, err
	}
	return TmpFileItem{
		Name:    name,
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Kind:    tmpFileKind(name),
	}, nil
}
