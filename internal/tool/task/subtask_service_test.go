package task

import (
	"context"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/taskstate"
)

func newSubtaskTestService(t *testing.T) (*Service, *taskstate.Store) {
	t.Helper()
	store, err := taskstate.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(func() config.Config { return config.Config{} }, store), store
}

func TestManageCreateSubtaskInheritsAndListsChildren(t *testing.T) {
	service, _ := newSubtaskTestService(t)
	ctx := context.Background()

	parentResult, err := service.Manage(ctx, ManageRequest{
		Action: "create", Title: "Parent", Goal: "parent goal",
		Project: "bw-platform", Device: "dev-1",
		CompletionConditions: []string{"done"},
	})
	if err != nil {
		t.Fatal(err)
	}
	parentID, _ := parentResult["task_id"].(string)
	if parentID == "" {
		t.Fatalf("parent create result missing task_id: %#v", parentResult)
	}

	childResult, err := service.Manage(ctx, ManageRequest{
		Action: "create", Title: "Child", Goal: "child goal", ParentID: parentID,
		CompletionConditions: []string{"done"},
	})
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := childResult["task_id"].(string)
	if childID == "" {
		t.Fatalf("child create result missing task_id: %#v", childResult)
	}
	if summary, ok := childResult["task_summary"].(map[string]any); !ok || summary["parent_id"] != parentID {
		t.Fatalf("child summary = %#v, want parent_id=%s", childResult["task_summary"], parentID)
	}

	// list parent_id 只回直接子任务，项上带 parent_id。
	listResult, err := service.Manage(ctx, ManageRequest{Action: "list", ParentID: parentID})
	if err != nil {
		t.Fatal(err)
	}
	tasks, _ := listResult["tasks"].([]map[string]any)
	if len(tasks) != 1 || tasks[0]["id"] != childID {
		t.Fatalf("children list = %#v, want only %s", tasks, childID)
	}
	if tasks[0]["parent_id"] != parentID {
		t.Fatalf("child list item parent_id = %v, want %s", tasks[0]["parent_id"], parentID)
	}

	// get 父任务附直接子任务摘要 + 进度。
	getResult, err := service.Manage(ctx, ManageRequest{Action: "get", TaskID: parentID})
	if err != nil {
		t.Fatal(err)
	}
	subtasks, _ := getResult["subtasks"].([]map[string]any)
	if len(subtasks) != 1 || subtasks[0]["id"] != childID {
		t.Fatalf("get subtasks = %#v, want only %s", subtasks, childID)
	}
	progress, _ := getResult["subtask_progress"].(map[string]any)
	if progress["total"] != 1 || progress["completed"] != 0 {
		t.Fatalf("get subtask_progress = %#v, want total=1 completed=0", progress)
	}

	// 全量列表里父任务项带进度（已完成数/总数）。
	allResult, err := service.Manage(ctx, ManageRequest{Action: "list"})
	if err != nil {
		t.Fatal(err)
	}
	allTasks, _ := allResult["tasks"].([]map[string]any)
	found := false
	for _, item := range allTasks {
		if item["id"] == parentID {
			found = true
			prog, _ := item["subtask_progress"].(map[string]any)
			if prog["total"] != 1 {
				t.Fatalf("parent list item progress = %#v, want total=1", prog)
			}
		}
	}
	if !found {
		t.Fatal("parent missing from all-task list")
	}

	// parent_id 带到非 create/list 动作上直接拒绝，不静默忽略。
	if _, err := service.Manage(ctx, ManageRequest{Action: "get", TaskID: parentID, ParentID: parentID}); err == nil {
		t.Fatal("get with parent_id error = nil, want rejection")
	}
	// 格式非法的 parent_id 在 create 上直接拒绝。
	if _, err := service.Manage(ctx, ManageRequest{
		Action: "create", Title: "Bad", Goal: "goal", ParentID: "nope",
		CompletionConditions: []string{"done"},
	}); err == nil {
		t.Fatal("create with invalid parent_id error = nil, want rejection")
	}
	// 父任务不存在时 create 拒绝（服务层透传 store 的校验）。
	if _, err := service.Manage(ctx, ManageRequest{
		Action: "create", Title: "Orphan", Goal: "goal", ParentID: "tsk_zzzzzzzzzzzzzzzz",
		CompletionConditions: []string{"done"},
	}); err == nil {
		t.Fatal("create with missing parent error = nil, want rejection")
	}
}

func TestTaskCreateToolAcceptsParentID(t *testing.T) {
	service, store := newSubtaskTestService(t)
	parent, err := store.CreateWithContext("Parent", "goal", "bw-platform", "dev-1", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := CreateRequest{
		Title: "Via tool", Goal: "tool goal", ParentID: parent.ID,
		CompletionConditions: []string{"done"},
	}
	result, err := service.Manage(context.Background(), request.ManageRequest())
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := result["task_id"].(string)
	child, err := store.Get(childID)
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentID != parent.ID {
		t.Fatalf("child.ParentID = %q, want %q", child.ParentID, parent.ID)
	}
	if child.Project != "bw-platform" {
		t.Fatalf("child.Project = %q, want inherited bw-platform", child.Project)
	}
}
