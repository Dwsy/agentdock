package file

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/uvwt/agentdock/internal/workspace"
)

func (svc *Service) ReadFile(ctx context.Context, request ReadRequest) (Result, error) {
	selection, err := selectFileRuntime(request.RuntimeOptions)
	if err != nil {
		return nil, err
	}
	if request.Path == "" {
		return nil, toolError("INVALID_ARGUMENT", "path is required", "validation")
	}
	if selection.isWSL() {
		return svc.readFileWSL(ctx, request, selection)
	}

	rawPath := request.Path
	absPath := ""
	displayPath := ""
	releaseSkill := func() {}
	if strings.HasPrefix(rawPath, "skill://") {
		var err error
		absPath, displayPath, releaseSkill, err = svc.resolveSkillResource(ctx, rawPath)
		if err != nil {
			return nil, err
		}
		if releaseSkill == nil {
			releaseSkill = func() {}
		}
		defer releaseSkill()
	} else {
		p, err := svc.ws.ResolveExisting(rawPath)
		if err != nil {
			return nil, err
		}
		absPath = p.Abs
		displayPath = p.Display
	}
	read, err := readBoundedFile(absPath, int64(maxTextFileReadBytes))
	if err != nil {
		return nil, err
	}
	if read.Info.IsDir() {
		return nil, toolError("IS_DIRECTORY", "cannot read directory", "validation")
	}
	if read.TooLarge {
		return nil, toolErrorDetails(
			"FILE_TOO_LARGE",
			"text file exceeds the read_file input limit",
			"validation",
			map[string]any{"path": displayPath, "size_bytes": read.Size, "max_size_bytes": maxTextFileReadBytes},
		)
	}
	data := read.Data
	if looksBinary(data) {
		return nil, toolError("BINARY_FILE", "binary file read blocked for text tool", "validation")
	}
	if !utf8.Valid(data) {
		return nil, toolError("ENCODING_UNSUPPORTED", "file is not valid utf-8", "validation")
	}
	maxBytes, maxLines := svc.readOutputCaps(request.MaxBytes)
	content, meta := sliceTextCapped(string(data), intValue(request.StartLine, 1), intValue(request.EndLine, 0), maxBytes, maxLines)
	result := Result{"path": displayPath, "content": content, "encoding": "utf-8", "size_bytes": len(data), "truncated": meta.Truncated, "start_line": meta.Start, "end_line": meta.End, "total_lines": meta.Total}
	if meta.NextStartLine > 0 {
		result["next_start_line"] = meta.NextStartLine
	}
	if meta.TruncatedReason != "" {
		result["truncated_reason"] = meta.TruncatedReason
	}
	svc.applyRTKReadFilter(ctx, result)
	return addFileRuntimeResult(result, selection), nil
}

type treeOptions struct {
	MaxDepth        int
	MaxEntries      int
	Patterns        []string
	ExcludePatterns []string
	EntryType       string
	IncludeHidden   bool
	IncludeIgnored  bool
	Format          string
}

func parseTreeOptions(request TreeRequest) (treeOptions, error) {
	patterns := append([]string(nil), request.Patterns...)
	if len(patterns) == 0 {
		patterns = []string{"**/*"}
	}
	entryType := request.EntryType
	if entryType == "" {
		entryType = "any"
	}
	switch entryType {
	case "any", "file", "directory":
	default:
		return treeOptions{}, toolError("INVALID_ARGUMENT", "entry_type must be any, file, or directory", "validation")
	}
	format := request.Format
	if format == "" {
		format = TreeFormatTree
	}
	switch format {
	case TreeFormatTree, TreeFormatEntries:
	default:
		return treeOptions{}, toolError("INVALID_ARGUMENT", "format must be tree or entries", "validation")
	}
	return treeOptions{
		MaxDepth:        boundedInt(intValue(request.MaxDepth, 1), 1, 1, 20),
		MaxEntries:      boundedInt(intValue(request.MaxEntries, 200), 200, 1, 5000),
		Patterns:        patterns,
		ExcludePatterns: append([]string(nil), request.ExcludePatterns...),
		EntryType:       entryType,
		IncludeHidden:   request.IncludeHidden,
		IncludeIgnored:  request.IncludeIgnored,
		Format:          format,
	}, nil
}

func (svc *Service) TreeDir(ctx context.Context, request TreeRequest) (Result, error) {
	selection, err := selectFileRuntime(request.RuntimeOptions)
	if err != nil {
		return nil, err
	}
	opts, err := parseTreeOptions(request)
	if err != nil {
		return nil, err
	}
	if selection.isWSL() {
		return svc.treeDirWSL(ctx, request, selection, opts)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	path := request.Path
	if path == "" {
		path = "."
	}
	root, err := svc.ws.ResolveExisting(path)
	if err != nil {
		return nil, err
	}
	rootInfo, err := os.Stat(root.Abs)
	if err != nil {
		return nil, err
	}
	if !rootInfo.IsDir() {
		return nil, toolError("NOT_A_DIRECTORY", "tree_dir path is not a directory", "validation")
	}

	if entries, truncated, skipped, available, err := svc.treeDirFD(ctx, root, opts); available {
		return addFileRuntimeResult(treeResult(root.Display, "fd", entries, truncated, skipped, opts.Format, opts.MaxDepth), selection), err
	}
	entries, truncated, skipped, err := svc.treeDirGo(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	return addFileRuntimeResult(treeResult(root.Display, "go_fallback", entries, truncated, skipped, opts.Format, opts.MaxDepth), selection), nil
}

// treeResult 组装 tree_dir 的输出。tree 形态只回紧凑树文本，entries 形态回结构化数组，
// 两者互斥：同一份数据不重复付两次 token。
//
// max_depth 一并回传：树里的目录节点只在遍历到的那一层展开，调用方看到
// 「目录名下面没有子节点」时需要知道是深度截断还是目录本来就是空的。
func treeResult(displayPath, engine string, entries []map[string]any, truncated bool, skipped []string, format string, maxDepth int) Result {
	if skipped == nil {
		skipped = []string{}
	}
	result := Result{
		"path":          displayPath,
		"engine":        engine,
		"entry_count":   len(entries),
		"max_depth":     maxDepth,
		"truncated":     truncated,
		"partial":       len(skipped) > 0,
		"skipped_paths": skipped,
	}
	if format == TreeFormatEntries {
		result["entries"] = entries
		return result
	}
	result["tree"] = renderTree(entries)
	return result
}

// treeDirGo 是 tree_dir 的 Go 回退内核，也是 fd 不可用时的回滚路径。
func (svc *Service) treeDirGo(ctx context.Context, root workspace.Path, opts treeOptions) ([]map[string]any, bool, []string, error) {
	ignore := loadIgnoreMatcher(svc.ws.Root())

	items := make([]map[string]any, 0, min(opts.MaxEntries, 200))
	skippedPaths := make([]string, 0)
	truncated := false
	walkErr := filepath.WalkDir(root.Abs, func(abs string, entry os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if abs == root.Abs {
				return walkErr
			}
			if errors.Is(walkErr, os.ErrPermission) {
				if rel, relErr := relativePathFromRoot(root.Abs, abs); relErr == nil {
					skippedPaths = append(skippedPaths, rel)
				}
				if entry != nil && entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			return walkErr
		}
		if abs == root.Abs {
			return nil
		}

		rel, err := relativePathFromRoot(root.Abs, abs)
		if err != nil {
			return fmt.Errorf("resolve directory entry %s: %w", abs, err)
		}
		depth := strings.Count(rel, "/") + 1
		if depth > opts.MaxDepth {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		isDir := entry.IsDir()
		isHidden := hiddenRelativePath(rel)
		if !opts.IncludeHidden && isHidden {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		if !opts.IncludeIgnored {
			ignoreRel, relErr := svc.ws.Relative(abs)
			if relErr != nil {
				return fmt.Errorf("resolve ignored directory entry %s: %w", abs, relErr)
			}
			if shouldSkipDir(entry.Name()) || ignore.Ignored(ignoreRel, isDir) {
				if isDir {
					return filepath.SkipDir
				}
				return nil
			}
		}

		kind := "file"
		if isDir {
			kind = "directory"
		}
		includeEntry := (opts.EntryType == "any" || opts.EntryType == kind) && matchesAny(rel, opts.Patterns) && !matchesAny(rel, opts.ExcludePatterns)
		if includeEntry {
			// 只有真正看到第 max_entries+1 个匹配项时才标记截断，避免“刚好达到上限”被误报。
			if len(items) >= opts.MaxEntries {
				truncated = true
				return filepath.SkipAll
			}
			info, err := entry.Info()
			if err != nil {
				if errors.Is(err, os.ErrPermission) {
					skippedPaths = append(skippedPaths, rel)
					if isDir {
						return filepath.SkipDir
					}
					return nil
				}
				return fmt.Errorf("inspect directory entry %s: %w", abs, err)
			}
			items = append(items, map[string]any{
				"name":       entry.Name(),
				"path":       rel,
				"type":       kind,
				"size_bytes": info.Size(),
				"modified":   info.ModTime().UTC().Format(time.RFC3339Nano),
				"is_hidden":  isHidden,
			})
		}

		if isDir && depth >= opts.MaxDepth {
			return filepath.SkipDir
		}
		return nil
	})
	if walkErr != nil {
		return nil, false, nil, walkErr
	}

	sort.Slice(items, func(i, j int) bool { return fmt.Sprint(items[i]["path"]) < fmt.Sprint(items[j]["path"]) })
	return items, truncated, skippedPaths, nil
}

func hiddenRelativePath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if workspace.Hidden(part) {
			return true
		}
	}
	return false
}
