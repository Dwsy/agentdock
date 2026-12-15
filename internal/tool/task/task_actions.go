package task

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/taskstate"
)

var taskActions = []string{"create", "list", "get", "checkpoint", "block", "resume", "final_review", "complete", "archive", "restore_archive"}

var workflowTemplateActions = []string{"publish", "retire", "list", "get", "get_many", "match"}

type taskManageInput struct {
	Action               string
	Title                string
	Goal                 string
	ParentID             string
	Project              string
	Device               string
	CompletionConditions []string
	Steps                []taskstate.TaskStepInput
	TemplateID           string
	SourceTemplateIDs    []string
	Status               string
	Query                string
	Path                 string
	Limit                int
	TaskID               string
	StepID               string
	CompletedStepIDs     []string
	CompletedStepIDsSet  bool
	CurrentStepID        string
	Summary              string
	Verified             []string
	Risks                []string
}

type workflowTemplateInput struct {
	Action               string
	TemplateID           string
	TemplateIDs          []string
	TemplateVersion      string
	TemplateStatus       string
	Goal                 string
	Device               string
	Type                 string
	Template             taskstate.Template
	AllowLongTemplateSet bool
	AllowLongTemplate    bool
	LongTemplateReason   string
}

type workflowTemplatePublishRequest struct {
	Template taskstate.Template `json:"template"`
}

type workflowTemplateMatchRequest struct {
	Goal   string `json:"goal"`
	Device string `json:"device"`
	Type   string `json:"type"`
}

func normalizeTaskManageRequest(request ManageRequest) taskManageInput {
	steps := make([]taskstate.TaskStepInput, len(request.Steps))
	for i, step := range request.Steps {
		steps[i] = taskstate.TaskStepInput{ID: step.ID, Title: step.Title}
	}

	input := taskManageInput{
		Action:               strings.ToLower(strings.TrimSpace(request.Action)),
		Title:                request.Title,
		Goal:                 request.Goal,
		ParentID:             strings.TrimSpace(request.ParentID),
		Project:              strings.ToLower(strings.TrimSpace(request.Project)),
		Device:               strings.TrimSpace(request.Device),
		CompletionConditions: append([]string(nil), request.CompletionConditions...),
		Steps:                steps,
		TemplateID:           strings.TrimSpace(request.TemplateID),
		SourceTemplateIDs:    append([]string(nil), request.SourceTemplateIDs...),
		Status:               strings.ToLower(strings.TrimSpace(request.Status)),
		Query:                strings.TrimSpace(request.Query),
		Path:                 strings.TrimSpace(request.Path),
		Limit:                intValue(request.Limit, 50),
		TaskID:               request.TaskID,
		StepID:               request.StepID,
		CurrentStepID:        request.CurrentStepID,
		Summary:              request.Summary,
		Verified:             append([]string(nil), request.Verified...),
		Risks:                append([]string(nil), request.Risks...),
	}
	if request.CompletedStepIDs != nil {
		input.CompletedStepIDsSet = true
		input.CompletedStepIDs = append([]string(nil), (*request.CompletedStepIDs)...)
	}
	return input
}

func normalizeWorkflowRequest(request WorkflowRequest) workflowTemplateInput {
	input := workflowTemplateInput{
		Action:             strings.ToLower(strings.TrimSpace(request.Action)),
		TemplateID:         strings.TrimSpace(request.TemplateID),
		TemplateIDs:        append([]string(nil), request.TemplateIDs...),
		TemplateVersion:    strings.TrimSpace(request.TemplateVersion),
		TemplateStatus:     strings.TrimSpace(request.TemplateStatus),
		Goal:               request.Goal,
		Device:             request.Device,
		Type:               request.Type,
		LongTemplateReason: strings.TrimSpace(request.LongTemplateReason),
	}
	if request.AllowLongTemplate != nil {
		input.AllowLongTemplateSet = true
		input.AllowLongTemplate = *request.AllowLongTemplate
	}
	if request.Template != nil {
		input.Template = *request.Template
	}
	if input.Action == "publish" {
		input.applyTemplateGuardrails()
	}
	return input
}

func (input workflowTemplateInput) escapedTemplatePath(action string) string {
	id := url.PathEscape(input.TemplateID)
	version := url.PathEscape(input.TemplateVersion)
	if action == "" {
		return fmt.Sprintf("/v1/workflow-templates/%s/%s", id, version)
	}
	return fmt.Sprintf("/v1/workflow-templates/%s/%s/%s", id, version, action)
}

func (input *workflowTemplateInput) applyTemplateGuardrails() {
	if input.AllowLongTemplateSet {
		input.Template.AllowLongTemplate = input.AllowLongTemplate
	}
	if input.LongTemplateReason != "" {
		input.Template.LongTemplateReason = input.LongTemplateReason
	}
}

const (
	// 筛选条件的长度上限。超长输入只会在全库扫描里白跑一遍，错误应当场暴露；
	// 256 覆盖任务标题的量级，1024 覆盖常规绝对路径。
	maxTaskListQueryRunes = 256
	maxTaskListPathRunes  = 1024
)

// validateTaskListFilter 只校验长度。匹配语义（大小写、路径前缀）归 taskstate，
// 服务层不复制一份规则，避免两边漂移。
func validateTaskListFilter(query, path string) error {
	if len([]rune(query)) > maxTaskListQueryRunes {
		return toolErrorDetails("INVALID_ARGUMENT", fmt.Sprintf("query must be at most %d characters", maxTaskListQueryRunes), "validation", map[string]any{"query_length": len([]rune(query))})
	}
	if len([]rune(path)) > maxTaskListPathRunes {
		return toolErrorDetails("INVALID_ARGUMENT", fmt.Sprintf("path must be at most %d characters", maxTaskListPathRunes), "validation", map[string]any{"path_length": len([]rune(path))})
	}
	return nil
}

func (s *Service) Manage(ctx context.Context, request ManageRequest) (Result, error) {
	input := normalizeTaskManageRequest(request)
	// query / path 只对 list 有意义。静默忽略会让调用方以为筛选生效了，
	// 所以直接报错，让它改 action 或去掉参数。
	if input.Action != "list" && (input.Query != "" || input.Path != "") {
		return nil, toolErrorDetails("INVALID_ARGUMENT", "query and path only apply to action=list", "validation", map[string]any{"action": input.Action})
	}
	// parent_id 只对 create（挂到父任务）与 list（只看直接子任务）有意义，
	// 其余动作带了直接报错，和 query/path 的现有规则保持一致。
	if input.Action != "create" && input.Action != "list" && input.ParentID != "" {
		return nil, toolErrorDetails("INVALID_ARGUMENT", "parent_id only applies to action=create or action=list", "validation", map[string]any{"action": input.Action})
	}
	if input.ParentID != "" {
		if err := taskstate.ValidateTaskID(input.ParentID); err != nil {
			return nil, toolErrorDetails("INVALID_ARGUMENT", "invalid parent_id", "validation", map[string]any{"parent_id": input.ParentID})
		}
	}
	var task taskstate.Task
	var err error
	switch input.Action {
	case "create":
		steps := append([]taskstate.TaskStepInput(nil), input.Steps...)
		conditions := append([]string(nil), input.CompletionConditions...)
		var sourceTemplates []taskstate.TemplateReference
		if input.TemplateID != "" && len(input.SourceTemplateIDs) > 0 {
			return nil, taskToolError(fmt.Errorf("template_id and source_template_ids cannot be used together"))
		}
		if input.TemplateID != "" {
			template, fetchErr := s.nexusActiveWorkflowTemplate(ctx, input.TemplateID)
			if fetchErr != nil {
				return nil, fetchErr
			}
			if len(steps) == 0 {
				steps = taskStepInputsFromTemplate(template)
			}
			conditions = append(append([]string{}, template.CompletionConditions...), conditions...)
			sourceTemplates = []taskstate.TemplateReference{{ID: template.ID, Version: template.Version, Hash: template.Hash}}
		}
		if len(input.SourceTemplateIDs) > 0 {
			if len(input.SourceTemplateIDs) < 2 || len(input.SourceTemplateIDs) > 3 {
				return nil, taskToolError(fmt.Errorf("source_template_ids must contain 2 or 3 template ids"))
			}
			if len(steps) == 0 || len(conditions) == 0 {
				return nil, toolErrorDetails("TEMPLATE_COMPOSITION_REQUIRED", "multiple source templates require composed steps and completion_conditions", "validation", map[string]any{"source_template_ids": input.SourceTemplateIDs})
			}
			templates, fetchErr := s.nexusActiveWorkflowTemplates(ctx, input.SourceTemplateIDs)
			if fetchErr != nil {
				return nil, fetchErr
			}
			sourceTemplates = templateReferences(templates)
		}
		if input.ParentID != "" {
			task, err = s.tasks.CreateSubtask(input.ParentID, input.Title, input.Goal, input.Project, input.Device, conditions, steps, sourceTemplates)
		} else {
			task, err = s.tasks.CreateWithContext(input.Title, input.Goal, input.Project, input.Device, conditions, steps, sourceTemplates)
		}
		if err != nil {
			return nil, taskToolError(err)
		}
		result := Result{
			"action": input.Action, "task_id": task.ID, "task_summary": compactTaskSummary(task), "state_dir": s.tasks.Root(),
			"next_required_action": "Use checkpoint at meaningful recovery points; completed_step_ids/current_step_id can update several steps atomically. Use block only for a real blocker. After all steps and real verification are complete, call final_review, then complete.",
		}
		return result, nil
	case "list":
		status := taskstate.Status(input.Status)
		if status != "" && status != taskstate.StatusActive && status != taskstate.StatusBlocked && status != taskstate.StatusCompleted && status != taskstate.StatusArchived {
			return nil, toolErrorDetails("INVALID_STATUS", "unsupported task status filter", "validation", map[string]any{"status": status, "allowed": []string{"active", "blocked", "completed", "archived"}})
		}
		if err := validateTaskListFilter(input.Query, input.Path); err != nil {
			return nil, err
		}
		tasks, progresses, matched, listErr := s.tasks.ListWithProgressContext(ctx, taskstate.ListFilter{
			Status: status, Query: input.Query, Path: input.Path, ParentID: input.ParentID, Limit: input.Limit,
		})
		if listErr != nil {
			return nil, taskToolError(listErr)
		}
		items := make([]map[string]any, 0, len(tasks))
		for _, item := range tasks {
			items = append(items, compactTaskListItem(item, progresses[item.ID]))
		}
		return Result{"action": input.Action, "tasks": items, "count": len(items), "matched_count": matched, "state_dir": s.tasks.Root()}, nil
	case "get":
		task, err = s.tasks.Get(input.TaskID)
		if err != nil {
			return nil, taskToolError(err)
		}
		result := Result{"action": input.Action, "task": task, "state_dir": s.tasks.Root()}
		// 详情附直接子任务摘要（只一层，不预取整棵子树）：调用方要孙辈自己再 get。
		// 子任务列表失败不拖垮详情——拿到父任务本身已是有效结果，附带信息缺失单独上报。
		children, childErr := s.tasks.Children(ctx, task.ID)
		if childErr != nil {
			result["subtasks_error"] = childErr.Error()
		} else if len(children) > 0 {
			summaries := make([]map[string]any, 0, len(children))
			for _, child := range children {
				summaries = append(summaries, compactTaskListItem(child, taskstate.SubtaskProgress{}))
			}
			result["subtasks"] = summaries
			result["subtask_progress"] = subtaskProgressResult(task, progressesOf(children))
		}
		return result, nil
	case "checkpoint":
		singleStepMode := strings.TrimSpace(input.StepID) != "" || input.Status != ""
		batchMode := input.CompletedStepIDsSet || strings.TrimSpace(input.CurrentStepID) != ""
		if singleStepMode && batchMode {
			return nil, toolErrorDetails("VALIDATION_ERROR", "single-step and batch checkpoint fields cannot be combined", "validation", map[string]any{
				"single_step_fields": []string{"step_id", "status"},
				"batch_fields":       []string{"completed_step_ids", "current_step_id"},
			})
		}
		if batchMode {
			task, err = s.tasks.BatchCheckpoint(input.TaskID, input.CompletedStepIDs, input.CurrentStepID, input.Summary)
		} else {
			task, err = s.tasks.Checkpoint(input.TaskID, input.StepID, input.Status, input.Summary)
		}
	case "block":
		task, err = s.tasks.Block(input.TaskID, input.Summary)
	case "resume":
		task, err = s.tasks.Resume(input.TaskID, input.Summary)
	case "final_review":
		review := taskstate.FinalReviewInput{Status: input.Status, Summary: input.Summary, VerifiedFacts: input.Verified, OpenRisks: input.Risks}
		task, err = s.tasks.FinalReview(input.TaskID, review)
	case "complete":
		task, err = s.tasks.Complete(input.TaskID)
	case "archive":
		task, err = s.tasks.Archive(input.TaskID, input.Summary, time.Time{})
	case "restore_archive":
		task, err = s.tasks.RestoreArchive(input.TaskID)
	default:
		return nil, toolErrorDetails("INVALID_ACTION", "unsupported task_manage action", "validation", map[string]any{"action": input.Action, "allowed": taskActions})
	}
	if err != nil {
		return nil, taskToolError(err)
	}
	// 与 Runtime 任务写操作同一套事件投影：checkpoint/complete 成功后发布 task 事件。
	if input.Action == "checkpoint" || input.Action == "complete" || input.Action == "archive" || input.Action == "restore_archive" {
		s.notifyTaskEvent(task)
	}
	return Result{"action": input.Action, "task_id": task.ID, "task_summary": compactTaskSummary(task), "state_dir": s.tasks.Root()}, nil
}
