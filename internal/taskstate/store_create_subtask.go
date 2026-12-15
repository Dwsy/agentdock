package taskstate

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// CreateSubtask 在父任务下创建一个子任务：先在锁内校验父任务存在且未完成，
// 再以父任务的 project/device 为默认（显式传入的 project/device 优先，空则继承），全部走同一校验。
// 父任务存在性与「已完成拒绝」必须在发号前完成：子任务有独立状态机，
// 挂在已完成父任务下会让进度汇总永远卡在未满额，所以宁可创建失败也不发号。
func (s *Store) CreateSubtask(parentID, title, goal, project, device string, conditionTexts []string, steps []TaskStepInput, sourceTemplates []TemplateReference) (Task, error) {
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return Task{}, errors.New("parent task id is required")
	}
	if err := validateID(parentID); err != nil {
		return Task{}, err
	}
	release, err := s.acquireStoreLock()
	if err != nil {
		return Task{}, err
	}
	defer release()

	title = strings.TrimSpace(title)
	goal = strings.TrimSpace(goal)
	project = strings.ToLower(strings.TrimSpace(project))
	device = strings.TrimSpace(device)
	if title == "" || goal == "" {
		return Task{}, errors.New("task title and goal are required")
	}
	if err := validateTextLimit("task title", title, maxTaskTitleBytes); err != nil {
		return Task{}, err
	}
	if err := validateTextLimit("task goal", goal, maxTaskGoalBytes); err != nil {
		return Task{}, err
	}
	if len(project) > 256 || len(device) > 256 {
		return Task{}, errors.New("task project/device context is too long")
	}
	conditionTexts = normalizeTexts(conditionTexts)
	if len(conditionTexts) == 0 {
		return Task{}, errors.New("at least one completion condition is required")
	}
	if len(conditionTexts) > maxTaskConditions {
		return Task{}, fmt.Errorf("task completion conditions cannot exceed %d", maxTaskConditions)
	}
	for _, condition := range conditionTexts {
		if err := validateTextLimit("task completion condition", condition, maxTaskConditionBytes); err != nil {
			return Task{}, err
		}
	}

	parent, err := s.loadLocked(parentID)
	if err != nil {
		return Task{}, err
	}
	if parent.Status == StatusArchived {
		return Task{}, errors.New("archived parent must be restored before adding subtasks")
	}
	if parent.Status == StatusCompleted {
		return Task{}, fmt.Errorf("%w: %s", ErrParentTaskCompleted, parentID)
	}
	if project == "" {
		project = parent.Project
	}
	if device == "" {
		device = parent.Device
	}

	// 复用 CreateWithContext 的锁内发号与落盘：这里不再重复 acquireStoreLock（同进程信号量会自死锁），
	// 校验与归一化已在同一把锁内完成，直接走 createLocked 尾段。
	return s.createLocked(title, goal, project, device, parentID, conditionTexts, steps, sourceTemplates)
}

// createLocked 是「已持 store 锁」前提下的创建尾段：入参已被 CreateWithContext /
// CreateSubtask 归一化过（title/goal/project/device/conditions/steps/templates），
// 这里只做发号、组装与落盘。parentID 为空时创建根任务。
func (s *Store) createLocked(title, goal, project, device, parentID string, conditionTexts []string, steps []TaskStepInput, sourceTemplates []TemplateReference) (Task, error) {
	now := time.Now().UTC()
	taskSteps, err := normalizeTaskSteps(steps, now)
	if err != nil {
		return Task{}, err
	}
	templateRefs, err := normalizeTemplateReferences(sourceTemplates)
	if err != nil {
		return Task{}, err
	}
	// 发号必须在 store 锁内：read counter → +1 → 原子回写 → 保存任务文件一气完成，
	// 锁（内存 sem + .store.lock）串行化并发创建，序号才不会撞号或乱序回退。
	id, err := s.nextTaskIDLocked()
	if err != nil {
		return Task{}, err
	}
	phase := PhaseCheck
	if len(taskSteps) > 0 {
		phase = taskSteps[0].Phase
	}
	task := Task{
		SchemaVersion:   SchemaVersion,
		ID:              id,
		Title:           title,
		Goal:            goal,
		ParentID:        parentID,
		Project:         project,
		Device:          device,
		Status:          StatusActive,
		Phase:           phase,
		Conditions:      make([]Condition, 0, len(conditionTexts)),
		SourceTemplates: templateRefs,
		Steps:           taskSteps,
		Events:          []Event{{Type: "created", Summary: "task created", CreatedAt: now}},
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if len(templateRefs) > 0 {
		ids := make([]string, 0, len(templateRefs))
		for _, ref := range templateRefs {
			ids = append(ids, ref.ID+"@"+ref.Version)
		}
		appendTaskEvent(&task, Event{Type: "templates_selected", Summary: strings.Join(ids, ", "), CreatedAt: now})
	}
	for i, text := range conditionTexts {
		task.Conditions = append(task.Conditions, Condition{ID: fmt.Sprintf("cond_%02d", i+1), Text: text, CreatedAt: now})
	}
	if err := s.saveLocked(task); err != nil {
		return Task{}, err
	}
	return task, nil
}
