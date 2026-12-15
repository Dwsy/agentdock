package taskstate

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// SubtaskProgress 是直接子任务（不含更深后代）的进度汇总，与 GitHub 子 issue
// 的「已关闭 X/Y」同口径：只数直接儿子，孙辈算进儿子的子树里，不冒泡到祖父。
// 父任务完成不看这个数（不门禁），它只是展示与对账依据。
type SubtaskProgress struct {
	Total     int `json:"total"`
	Completed int `json:"completed"`
	Active    int `json:"active"`
	Blocked   int `json:"blocked"`
	Archived  int `json:"archived"`
}

// ProgressFor 按 parent_id 扫描直接子任务并汇总状态计数。
// 字典序无关、只看 ParentID 与 Status。列表场景不要逐个父任务各扫一遍：
// ListFilteredContext 已在同一次扫描里数好每个父任务的进度（见其返回的 progresses），
// 这里只给 get 详情等单任务场景用。
func (s *Store) ProgressFor(ctx context.Context, parentID string) (SubtaskProgress, error) {
	release, err := s.acquireStoreLockContext(ctx)
	if err != nil {
		return SubtaskProgress{}, err
	}
	defer release()
	var progress SubtaskProgress
	if err := s.scanTasksLocked(ctx, func(task *Task) error {
		if task.ParentID != parentID {
			return nil
		}
		progress.Total++
		switch task.Status {
		case StatusCompleted:
			progress.Completed++
		case StatusBlocked:
			progress.Blocked++
		case StatusArchived:
			progress.Archived++
		default:
			progress.Active++
		}
		return nil
	}); err != nil {
		return SubtaskProgress{}, err
	}
	return progress, nil
}

// Children 返回直接子任务的完整记录（按 UpdatedAt 倒序，与列表同口径）。
// 供 get 详情附带子任务摘要、以及测试验证树形关系；需要整棵子树时调用方
// 再对每个子任务递归枚举——服务层不预取全树，避免一次扫描扛下全库。
func (s *Store) Children(ctx context.Context, parentID string) ([]Task, error) {
	release, err := s.acquireStoreLockContext(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	var children []Task
	if err := s.scanTasksLocked(ctx, func(task *Task) error {
		if task.ParentID == parentID {
			children = append(children, cloneTask(*task))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sortTasksByUpdatedDesc(children)
	return children, nil
}

// detachChildrenLocked 在删除父任务前，把直接子任务的 parent_id 清空变根。
// 子任务有独立状态机，父任务消失后它们继续以根任务身份推进（与 GitHub 删除
// 父 issue 后子 issue 保留的行为一致）；孙辈不动，仍挂在各自的父任务下。
// 全部修改在同一把 store 锁内完成，与删文件原子衔接，没有中间不一致窗口。
func (s *Store) detachChildrenLocked(parentID string, now time.Time) error {
	var children []Task
	if err := s.scanTasksLocked(context.Background(), func(task *Task) error {
		if task.ParentID == parentID {
			children = append(children, *task)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, child := range children {
		detached := child
		detached.ParentID = ""
		detached.UpdatedAt = now
		appendTaskEvent(&detached, Event{Type: "parent_detached", Summary: "parent task " + parentID + " deleted; now a root task", CreatedAt: now})
		if err := s.saveLocked(detached); err != nil {
			return fmt.Errorf("detach child task %s: %w", child.ID, err)
		}
	}
	return nil
}

func sortTasksByUpdatedDesc(tasks []Task) {
	// 与 ListFilteredContext 同口径：UpdatedAt 倒序。
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt) })
}
