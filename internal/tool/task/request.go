package task

import "github.com/uvwt/agentdock/internal/taskstate"

type StepRequest struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type CreateRequest struct {
	Title                string        `json:"title"`
	Goal                 string        `json:"goal"`
	ParentID             string        `json:"parent_id,omitempty"`
	Project              string        `json:"project,omitempty"`
	Device               string        `json:"device,omitempty"`
	CompletionConditions []string      `json:"completion_conditions"`
	Steps                []StepRequest `json:"steps,omitempty"`
	TemplateID           string        `json:"template_id,omitempty"`
	SourceTemplateIDs    []string      `json:"source_template_ids,omitempty"`
}

func (r CreateRequest) ManageRequest() ManageRequest {
	return ManageRequest{
		Action:               "create",
		Title:                r.Title,
		Goal:                 r.Goal,
		ParentID:             r.ParentID,
		Project:              r.Project,
		Device:               r.Device,
		CompletionConditions: r.CompletionConditions,
		Steps:                r.Steps,
		TemplateID:           r.TemplateID,
		SourceTemplateIDs:    r.SourceTemplateIDs,
	}
}

// ManageRequest 只表达 task_manage 对模型公开的输入字段。
// 持久化状态中的 phase 等内部字段在规范化阶段由 Task 域模型补齐，不能从边界注入。
type ManageRequest struct {
	Action string `json:"action"`
	Title  string `json:"title,omitempty"`
	Goal   string `json:"goal,omitempty"`
	// ParentID 只在 create（创建子任务）与 list（只看直接子任务）时有意义；
	// 其他动作带了直接报错，不静默忽略——和 query/path 只对 list 的现有规则一致。
	ParentID             string        `json:"parent_id,omitempty"`
	Project              string        `json:"project,omitempty"`
	Device               string        `json:"device,omitempty"`
	CompletionConditions []string      `json:"completion_conditions,omitempty"`
	Steps                []StepRequest `json:"steps,omitempty"`
	TemplateID           string        `json:"template_id,omitempty"`
	SourceTemplateIDs    []string      `json:"source_template_ids,omitempty"`
	Status               string        `json:"status,omitempty"`
	Query                string        `json:"query,omitempty"`
	Path                 string        `json:"path,omitempty"`
	Limit                *int          `json:"limit,omitempty"`
	TaskID               string        `json:"task_id,omitempty"`
	StepID               string        `json:"step_id,omitempty"`
	CompletedStepIDs     *[]string     `json:"completed_step_ids,omitempty"`
	CurrentStepID        string        `json:"current_step_id,omitempty"`
	Summary              string        `json:"summary,omitempty"`
	Verified             []string      `json:"verified,omitempty"`
	Risks                []string      `json:"risks,omitempty"`
}

// WorkflowRequest 是 workflow_template_manage 的强类型输入。
type WorkflowRequest struct {
	Action             string              `json:"action"`
	TemplateID         string              `json:"template_id,omitempty"`
	TemplateIDs        []string            `json:"template_ids,omitempty"`
	TemplateVersion    string              `json:"template_version,omitempty"`
	TemplateStatus     string              `json:"template_status,omitempty"`
	Goal               string              `json:"goal,omitempty"`
	Device             string              `json:"device,omitempty"`
	Type               string              `json:"type,omitempty"`
	Template           *taskstate.Template `json:"template,omitempty"`
	AllowLongTemplate  *bool               `json:"allow_long_template,omitempty"`
	LongTemplateReason string              `json:"long_template_reason,omitempty"`
}

func intValue(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}
