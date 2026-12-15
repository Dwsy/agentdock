package taskstate

import (
	"errors"
	"time"
)

const (
	SchemaVersion     = 1
	FinalReviewPass   = "pass"
	FinalReviewFailed = "failed"

	// MaxListLimit 是任务列表/统计接口允许的最大条数。控制面板以「全量」为目标，
	// 设一个宽松上限既覆盖实际任务量，又避免异常参数撑爆内存与响应体。
	MaxListLimit = 10000

	maxTaskTitleBytes        = 512
	maxTaskGoalBytes         = 16 << 10
	maxTaskConditionBytes    = 4 << 10
	maxTaskConditions        = 64
	maxTaskStepTitleBytes    = 512
	maxTaskSummaryBytes      = 8 << 10
	maxTaskReviewItemBytes   = 4 << 10
	maxTaskReviewItems       = 64
	maxTaskEvents            = 256
	maxTaskEventSummaryBytes = 4 << 10
	maxTaskStateFileBytes    = 8 << 20
)

var ErrTaskNotFound = errors.New("task not found")

// ErrParentTaskCompleted 表示父任务已完成完成态，不再接受新子任务。
// 已完成任务不可变（requireMutable），挂在它下面的子任务会变成无法更新进度的孤儿进度，
// 所以在创建时直接拒绝，而不是让子任务静默变成事实上的根任务。
var ErrParentTaskCompleted = errors.New("parent task is completed")

type Phase string

const (
	PhaseCheck    Phase = "check"
	PhaseExecute  Phase = "execute"
	PhaseVerify   Phase = "verify"
	PhaseCloseout Phase = "closeout"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusBlocked   Status = "blocked"
	StatusCompleted Status = "completed"
	StatusArchived  Status = "archived"
)

type Condition struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

type FinalReviewInput struct {
	Status        string   `json:"status"`
	Summary       string   `json:"summary"`
	VerifiedFacts []string `json:"verified_facts,omitempty"`
	OpenRisks     []string `json:"open_risks,omitempty"`
	MissingChecks []string `json:"missing_checks,omitempty"`
}

type FinalReview struct {
	// ReviewRevision was written by older cores and must survive archival.
	ReviewRevision string    `json:"review_revision,omitempty"`
	Status         string    `json:"status"`
	Summary        string    `json:"summary"`
	VerifiedFacts  []string  `json:"verified_facts,omitempty"`
	OpenRisks      []string  `json:"open_risks,omitempty"`
	MissingChecks  []string  `json:"missing_checks,omitempty"`
	ReviewedAt     time.Time `json:"reviewed_at"`
}

type Event struct {
	Type      string    `json:"type"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

// ArchiveInfo stores the progress review separately from the task's own outcome.
type ArchiveInfo struct {
	PreviousStatus Status    `json:"previous_status"`
	ArchivedAt     time.Time `json:"archived_at"`
	Summary        string    `json:"summary"`
}

type Task struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Title         string `json:"title"`
	Goal          string `json:"goal"`
	// ParentID 是父任务 ID（单父树，仿 GitHub 子 issue）；空为根任务。
	// 子任务有独立状态机与完成条件，父任务不因子任务未完成而被门禁，
	// 仅在列表/摘要里汇总子任务进度；删父任务时子任务的 ParentID 清空变根。
	ParentID        string              `json:"parent_id,omitempty"`
	Project         string              `json:"project,omitempty"`
	Device          string              `json:"device,omitempty"`
	Status          Status              `json:"status"`
	Phase           Phase               `json:"phase"`
	Conditions      []Condition         `json:"conditions"`
	Template        *TemplateSelection  `json:"template,omitempty"` // 仅用于读取旧任务状态。
	SourceTemplates []TemplateReference `json:"source_templates,omitempty"`
	Steps           []TaskStep          `json:"steps,omitempty"`
	Events          []Event             `json:"events"`
	Blocker         string              `json:"blocker,omitempty"`
	Summary         string              `json:"summary,omitempty"`
	FinalReview     *FinalReview        `json:"final_review,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
	Archive         *ArchiveInfo        `json:"archive,omitempty"`
	CompletedAt     *time.Time          `json:"completed_at,omitempty"`
}
