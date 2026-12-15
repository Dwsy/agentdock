package taskstate

import (
	"testing"
	"time"
)

func TestArchiveCompletedChildAndRestore(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := store.Create("parent", "goal", []string{"verified"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSubtask(parent.ID, "child", "goal", "", "", []string{"verified"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinalReview(child.ID, FinalReviewInput{Status: FinalReviewPass, Summary: "verified", VerifiedFacts: []string{"test"}}); err != nil {
		t.Fatal(err)
	}
	done, err := store.Complete(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Archive(child.ID, "old plan", done.UpdatedAt.Add(-time.Second)); err == nil {
		t.Fatal("stale plan archived a changed task")
	}
	archived, err := store.Archive(child.ID, "matched project report", done.UpdatedAt)
	if err != nil || archived.Archive == nil || archived.Archive.PreviousStatus != StatusCompleted ||
		archived.CompletedAt == nil || !archived.CompletedAt.Equal(*done.CompletedAt) || archived.FinalReview.Status != FinalReviewPass {
		t.Fatalf("archive = %+v; %v", archived, err)
	}
	tasks, counts, _, err := store.ListWithProgressContext(t.Context(), ListFilter{Status: StatusActive})
	if err != nil || len(tasks) != 1 || counts[parent.ID].Archived != 1 || counts[parent.ID].Active != 0 || counts[parent.ID].Completed != 0 {
		t.Fatalf("list = %v, counts = %v; %v", tasks, counts, err)
	}
	if _, err := store.CreateSubtask(child.ID, "grandchild", "goal", "", "", []string{"verified"}, nil, nil); err == nil {
		t.Fatal("archived task accepted a new child")
	}
	restored, err := store.RestoreArchive(child.ID)
	if err != nil || restored.Status != StatusCompleted || restored.Archive != nil || !restored.CompletedAt.Equal(*done.CompletedAt) {
		t.Fatalf("restored = %+v; %v", restored, err)
	}
}
