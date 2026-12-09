package taskstate

import (
	"context"
	"sort"
	"strings"
)

// ListFilter 是任务列表的过滤条件，零值表示「全部任务、默认上限」。
//
// 多个条件同时给出时取交集，全部大小写不敏感：
//   - Query 覆盖 title / goal / summary / project，与 Web 控制台的任务搜索同一口径；
//   - Path 匹配 project（规则见 matchTaskProjectPath）或任务路径索引里的文件路径；
//   - Any 是宽搜索：Query、Path、索引三者任一命中即可。
type ListFilter struct {
	Status Status
	Query  string
	Path   string
	// Any 是「宽搜索」：关键词、项目路径、索引里的文件路径任一命中即可。
	// Web 控制台只有一个搜索框，用它；模型侧用 Query / Path 精确控制。
	Any   string
	Limit int
}

// ListFilteredContext 返回命中过滤条件的任务，按 UpdatedAt 倒序。
// matched 是限量前的命中总数：调用方据此区分「就这么多」和「被 limit 截断」。
func (s *Store) ListFilteredContext(ctx context.Context, filter ListFilter) ([]Task, int, error) {
	release, err := s.acquireStoreLockContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer release()
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	} else if limit > MaxListLimit {
		limit = MaxListLimit
	}
	needle := strings.ToLower(strings.TrimSpace(filter.Query))
	path := normalizeProjectPath(filter.Path)
	any := strings.ToLower(strings.TrimSpace(filter.Any))
	anyPath := normalizeProjectPath(any)
	// 索引反查每次只做一遍：按路径或宽搜索时把所有命中的任务 ID 取出来，
	// 扫描阶段只做集合判断。
	var indexed map[string]struct{}
	if s.pathIndex != nil {
		lookup := path
		if lookup == "" {
			lookup = anyPath
		}
		if lookup != "" {
			hits, err := s.pathIndex.TasksForPath(lookup)
			if err != nil {
				return nil, 0, err
			}
			indexed = hits
		}
	}
	inIndex := func(taskID string) bool {
		_, ok := indexed[taskID]
		return ok
	}
	var matched []*Task
	if err := s.scanTasksLocked(ctx, func(task *Task) error {
		if filter.Status != "" && task.Status != filter.Status {
			return nil
		}
		if needle != "" && !taskMatchesQuery(task, needle) {
			return nil
		}
		if any != "" {
			if !taskMatchesQuery(task, any) && !matchTaskProjectPath(task.Project, anyPath) && !inIndex(task.ID) {
				return nil
			}
		}
		if path != "" && !matchTaskProjectPath(task.Project, path) && !inIndex(task.ID) {
			return nil
		}
		matched = append(matched, task)
		return nil
	}); err != nil {
		return nil, 0, err
	}
	hitCount := len(matched)
	sort.Slice(matched, func(i, j int) bool { return matched[i].UpdatedAt.After(matched[j].UpdatedAt) })
	if len(matched) > limit {
		matched = matched[:limit]
	}
	tasks := make([]Task, len(matched))
	for i, task := range matched {
		tasks[i] = cloneTask(*task)
	}
	return tasks, hitCount, nil
}

// normalizeProjectPath 统一路径/项目定位串：小写、正斜杠、去重复斜杠、去尾部
// 斜杠。CreateWithContext 已把新任务的 project 统一成小写，这里再兜一次是为
// 兼容历史数据与 Windows 风格路径。
func normalizeProjectPath(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "\\", "/")
	for strings.Contains(value, "//") {
		value = strings.ReplaceAll(value, "//", "/")
	}
	if len(value) > 1 {
		value = strings.TrimRight(value, "/")
	}
	return value
}

// matchTaskProjectPath 判断任务 project 是否命中路径定位串。
//
// project 在实践中既可能是项目根路径（/users/x/dev/bw-platform），也可能只是
// 短名（bw-platform），所以命中任一条件即算匹配：
//  1. project 就是这个路径；
//  2. project 是给定路径的祖先目录——调用方拿具体文件路径问「这属于哪个任务」；
//  3. 定位串是 project 的子串——拿短名或路径片段筛同族项目；
//  4. project 的目录名与给定路径的某一段相同——project 只记了短名、调用方给的
//     是完整文件路径时的兜底。
//
// 祖先判定按路径分段，/a/bw 不算 /a/bw-platform 的祖先。空 project 不参与匹配。
func matchTaskProjectPath(project, path string) bool {
	project = normalizeProjectPath(project)
	if project == "" || path == "" {
		return false
	}
	if project == path {
		return true
	}
	if strings.HasPrefix(path, project+"/") {
		return true
	}
	if strings.Contains(project, path) {
		return true
	}
	name := project
	if idx := strings.LastIndex(project, "/"); idx >= 0 {
		name = project[idx+1:]
	}
	if name == "" {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == name {
			return true
		}
	}
	return false
}

// taskMatchesQuery 与 Web 控制台 taskMatchesQuery 保持同一字段口径：
// title / goal / summary / project。控制台额外用 project 的展示名再匹配一次，
// 服务端 project 已是小写原文，包含匹配即可覆盖。
func taskMatchesQuery(task *Task, needle string) bool {
	for _, value := range []string{task.Title, task.Goal, task.Summary, task.Project} {
		if strings.Contains(strings.ToLower(value), needle) {
			return true
		}
	}
	return false
}
