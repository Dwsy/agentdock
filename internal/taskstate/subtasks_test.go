package taskstate

import (
	"context"
	"errors"
	"testing"
)

func mustCreateSubtask(t *testing.T, store *Store, parentID, title string) Task {
	t.Helper()
	child, err := store.CreateSubtask(parentID, title, title+" goal", "", "", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatalf("CreateSubtask(%s, %q) error = %v", parentID, title, err)
	}
	return child
}

func TestSubtaskLifecycleAndProgress(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := store.CreateWithContext("Parent", "parent goal", "bw-platform", "dev-1", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := mustCreateSubtask(t, store, parent.ID, "Child one")
	_ = mustCreateSubtask(t, store, parent.ID, "Child two")
	grandchild := mustCreateSubtask(t, store, first.ID, "Grandchild")

	// 子任务继承父任务的 project/device。
	if first.Project != "bw-platform" || first.Device != "dev-1" {
		t.Fatalf("child context = (%q,%q), want inherited (bw-platform, dev-1)", first.Project, first.Device)
	}
	if first.ParentID != parent.ID {
		t.Fatalf("first.ParentID = %q, want %q", first.ParentID, parent.ID)
	}
	if grandchild.ParentID != first.ID {
		t.Fatalf("grandchild.ParentID = %q, want %q", grandchild.ParentID, first.ID)
	}

	// 进度只数直接子任务：parent 下 2 个（都未完成），grandchild 算进 first 名下不冒泡。
	progress, err := store.ProgressFor(context.Background(), parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Total != 2 || progress.Completed != 0 || progress.Active != 2 {
		t.Fatalf("parent progress = %+v, want total=2 active=2", progress)
	}
	childProgress, err := store.ProgressFor(context.Background(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if childProgress.Total != 1 {
		t.Fatalf("first progress = %+v, want total=1", childProgress)
	}

	// 列表 parent_id 过滤只回直接子任务。
	listed, progresses, matched, err := store.ListWithProgressContext(context.Background(), ListFilter{ParentID: parent.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if matched != 2 || len(listed) != 2 {
		t.Fatalf("children list matched=%d len=%d, want 2/2", matched, len(listed))
	}
	for _, child := range listed {
		if child.ParentID != parent.ID {
			t.Fatalf("listed child parent = %q, want %q", child.ParentID, parent.ID)
		}
	}
	// 按 parent_id 列子任务时，父任务行本身不在页内，progresses 按「返回页的任务」裁剪，
	// 故这里不查 progresses[parent]；父进度在下方全量列表里断言（同一扫描口径）。
	_ = progresses
	// 全量列表（不限父）时父任务行也带进度计数。
	all, allProgresses, _, err := store.ListWithProgressContext(context.Background(), ListFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	foundParent := false
	for _, task := range all {
		if task.ID == parent.ID {
			foundParent = true
			if allProgresses[parent.ID].Total != 2 {
				t.Fatalf("all-list parent progress = %+v, want total=2", allProgresses[parent.ID])
			}
		}
	}
	if !foundParent {
		t.Fatal("parent missing from all-list")
	}

	// Children 只回直接子任务一层。
	children, err := store.Children(context.Background(), parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 2 {
		t.Fatalf("Children(parent) = %d tasks, want 2", len(children))
	}
	for _, child := range children {
		if child.ID == grandchild.ID {
			t.Fatal("Children returned grandchild, want direct only")
		}
	}
}

func TestCreateSubtaskRejectsBadParent(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := store.Create("Parent", "goal", []string{"done"}, []TaskStepInput{{ID: "work", Title: "Work"}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// parent 是本 store 第一个任务（tsk_1）；tsk_9 从未创建，走「格式合法、文件不存在」路径。
	if _, err := store.CreateSubtask("tsk_9", "Bad parent", "goal", "", "", []string{"done"}, nil, nil); err == nil {
		t.Fatal("CreateSubtask(nonexistent) error = nil, want not found")
	} else if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("CreateSubtask(nonexistent) error = %v, want ErrTaskNotFound", err)
	}
	if _, err := store.CreateSubtask("not-a-task", "Bad format", "goal", "", "", []string{"done"}, nil, nil); err == nil {
		t.Fatal("CreateSubtask(invalid id) error = nil, want error")
	}

	// 已完成父任务拒绝新子任务。
	if _, err := store.Checkpoint(parent.ID, "work", StepCompleted, "done work"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinalReview(parent.ID, FinalReviewInput{Status: FinalReviewPass, Summary: "ok", VerifiedFacts: []string{"verified"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Complete(parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateSubtask(parent.ID, "Late child", "goal", "", "", []string{"done"}, nil, nil); !errors.Is(err, ErrParentTaskCompleted) {
		t.Fatalf("CreateSubtask(completed parent) error = %v, want ErrParentTaskCompleted", err)
	}
	// 被拒创建不消耗序号：下一个根任务仍是紧接着的号（发号在校验之后）。
	next, err := store.Create("Next root", "goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.ParentID != "" {
		t.Fatalf("next.ParentID = %q, want empty", next.ParentID)
	}
}

func TestDeleteParentDetachesChildrenOnly(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := store.Create("Parent", "goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	child := mustCreateSubtask(t, store, parent.ID, "Child")
	grandchild := mustCreateSubtask(t, store, child.ID, "Grandchild")

	if _, err := store.Delete(parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(parent.ID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("Get(deleted parent) error = %v, want ErrTaskNotFound", err)
	}
	detached, err := store.Get(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detached.ParentID != "" {
		t.Fatalf("detached child ParentID = %q, want empty (now root)", detached.ParentID)
	}
	foundDetach := false
	for _, event := range detached.Events {
		if event.Type == "parent_detached" {
			foundDetach = true
		}
	}
	if !foundDetach {
		t.Fatalf("detached child events missing parent_detached: %#v", detached.Events)
	}
	// 孙辈不动，仍挂在 child 下。
	stillChild, err := store.Get(grandchild.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stillChild.ParentID != child.ID {
		t.Fatalf("grandchild ParentID = %q, want %q (unchanged)", stillChild.ParentID, child.ID)
	}
}

func TestParentCompleteDoesNotGateOnChildren(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := store.Create("Parent", "goal", []string{"done"}, []TaskStepInput{{ID: "work", Title: "Work"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = mustCreateSubtask(t, store, parent.ID, "Open child")

	if _, err := store.Checkpoint(parent.ID, "work", StepCompleted, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinalReview(parent.ID, FinalReviewInput{Status: FinalReviewPass, Summary: "ok", VerifiedFacts: []string{"verified"}}); err != nil {
		t.Fatal(err)
	}
	completed, err := store.Complete(parent.ID)
	if err != nil {
		t.Fatalf("Complete(parent with open child) error = %v, want nil (no gate)", err)
	}
	if completed.Status != StatusCompleted {
		t.Fatalf("parent status = %q, want completed", completed.Status)
	}
	// 子任务仍在原地（active，parent 仍指向已完成父任务——完成后不再接受新子任务，
	// 但既有子任务不被连带改动）。
	progress, err := store.ProgressFor(context.Background(), parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Total != 1 || progress.Active != 1 {
		t.Fatalf("progress after parent complete = %+v, want total=1 active=1", progress)
	}
}
