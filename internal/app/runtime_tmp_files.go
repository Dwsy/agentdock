package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/uvwt/agentdock/internal/observability"
)

// 本文件是 tmp 文件柜的 app 层薄封装：目录、文件分类、预览截断与路径校验
// 的事实来源都在 observability（与 spill 自动清理共用前缀规则），这里只
// 负责拼 <AgentDockHome>/tmp、套 Runtime Result 信封、把领域错误码映射
// 成 runtimeapi 既有的 ToolError 形状（Code/Message/Category）。
// 路由与鉴权在 runtimeapi/httpx，不在这里新开口子。

func (r *Runtime) tmpDir() string {
	return filepath.Join(r.cfg.AgentDockHome, observability.TmpFilesDirName)
}

func tmpFileToolError(err error) error {
	var domain *observability.TmpFileError
	if errors.As(err, &domain) {
		category := "validation"
		if domain.Code == observability.TmpFileErrNotFound {
			category = "not_found"
		}
		return &ToolError{Code: domain.Code, Message: domain.Message, Category: category}
	}
	return err
}

// RuntimeTmpFiles 列出 tmp 直下普通文件：总数/总字节为全量口径，
// files 按大小倒序、最多 500 条，超出时 truncated=true。
func (r *Runtime) RuntimeTmpFiles(context.Context) (Result, error) {
	list, err := observability.ListTmpFiles(r.tmpDir())
	if err != nil {
		return nil, err
	}
	return Result{
		"ok":          true,
		"source":      runtimeAPISource,
		"action":      "list",
		"files":       list.Files,
		"total_count": list.TotalCount,
		"total_bytes": list.TotalBytes,
		"truncated":   list.Truncated,
	}, nil
}

// RuntimeTmpFilePreview 预览单个文本小文件（上限 64 KiB，超出 truncated）。
// 二进制内容拒绝：返回 TMP_FILE_BINARY 且只带元信息，前端据此提示「二进制」。
func (r *Runtime) RuntimeTmpFilePreview(name string) (Result, error) {
	preview, err := observability.ReadTmpFilePreview(r.tmpDir(), name)
	if err != nil {
		if domainErr, ok := err.(*observability.TmpFileError); ok && domainErr.Code == observability.TmpFileErrBinary {
			return nil, &ToolError{
				Code:     domainErr.Code,
				Message:  domainErr.Message,
				Category: "validation",
				Details:  map[string]any{"name": strings.TrimSpace(name), "kind": observability.TmpFileKindOther},
			}
		}
		return nil, tmpFileToolError(err)
	}
	return Result{
		"ok":        true,
		"source":    runtimeAPISource,
		"action":    "preview",
		"name":      preview.Name,
		"size":      preview.Size,
		"mod_time":  preview.ModTime,
		"kind":      preview.Kind,
		"content":   preview.Content,
		"truncated": preview.Truncated,
	}, nil
}

// RuntimeTmpFileDelete 删除单个直下普通文件（目录/符号链接/越界一律拒绝）。
func (r *Runtime) RuntimeTmpFileDelete(name string) (Result, error) {
	deleted, err := observability.DeleteTmpFile(r.tmpDir(), name)
	if err != nil {
		return nil, tmpFileToolError(err)
	}
	return Result{
		"ok":          true,
		"source":      runtimeAPISource,
		"action":      "delete",
		"name":        deleted.Name,
		"size":        deleted.Size,
		"kind":        deleted.Kind,
		"freed_bytes": deleted.Size,
	}, nil
}

// RuntimeTmpFileCleanupExpired 复用 spill 保留天数逻辑做批量清理：只删
// 已过期的 command-output-*.txt 外挂文件，other 类一律保留（逐个手删）。
// retention=0 沿用 CleanupExpiredSpillOutputs 的「永久保留」语义，直接
// 返回 deleted=0，前端据此提示已关自动清理。
func (r *Runtime) RuntimeTmpFileCleanupExpired(context.Context) (Result, error) {
	retention := r.cfg.OutputSpillRetentionDays
	deleted, freed, err := observability.CleanupExpiredSpillOutputs(r.tmpDir(), retention)
	if err != nil {
		return nil, err
	}
	result := Result{
		"ok":             true,
		"source":         runtimeAPISource,
		"action":         "cleanup_expired",
		"deleted":        deleted,
		"freed_bytes":    freed,
		"retention_days": retention,
	}
	if retention <= 0 {
		result["hint"] = "已设置永久保留，不自动清理"
	}
	return result, nil
}
