package taskstate

import (
	"errors"
	"fmt"
	"strings"
)

func (s *Store) Create(title, goal string, conditionTexts []string, steps []TaskStepInput, sourceTemplates []TemplateReference) (Task, error) {
	return s.CreateWithContext(title, goal, "", "", conditionTexts, steps, sourceTemplates)
}

func (s *Store) CreateWithContext(title, goal, project, device string, conditionTexts []string, steps []TaskStepInput, sourceTemplates []TemplateReference) (Task, error) {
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

	// 发号与落盘收敛到 createLocked，CreateSubtask 复用同一段尾逻辑，避免两份发号代码漂移。
	return s.createLocked(title, goal, project, device, "", conditionTexts, steps, sourceTemplates)
}
