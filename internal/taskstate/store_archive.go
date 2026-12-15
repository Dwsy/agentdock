package taskstate

import (
	"errors"
	"strings"
	"time"
)

// Archive files a task without changing its checkpoints, verification, blocker,
// or completion date. A nonzero expected update time rejects stale batch plans.
func (s *Store) Archive(id, summary string, expectedUpdatedAt time.Time) (Task, error) {
	return s.mutate(id, func(task *Task, now time.Time) error {
		if !expectedUpdatedAt.IsZero() && !task.UpdatedAt.Equal(expectedUpdatedAt) {
			return errors.New("task changed after archive review")
		}
		switch task.Status {
		case StatusActive, StatusBlocked, StatusCompleted:
		default:
			return errors.New("only active, blocked, or completed tasks can be archived")
		}
		summary = strings.TrimSpace(summary)
		if summary == "" {
			return errors.New("archive summary is required")
		}
		if err := validateTextLimit("archive summary", summary, maxTaskEventSummaryBytes); err != nil {
			return err
		}
		task.Archive = &ArchiveInfo{PreviousStatus: task.Status, ArchivedAt: now, Summary: summary}
		task.Status = StatusArchived
		appendTaskEvent(task, Event{Type: "archived", Summary: summary, CreatedAt: now})
		return nil
	})
}

// RestoreArchive returns the task to the status it had before archiving.
func (s *Store) RestoreArchive(id string) (Task, error) {
	return s.mutate(id, func(task *Task, now time.Time) error {
		if task.Status != StatusArchived || task.Archive == nil {
			return errors.New("task does not have a restorable archive")
		}
		switch task.Archive.PreviousStatus {
		case StatusActive, StatusBlocked, StatusCompleted:
		default:
			return errors.New("invalid pre-archive status")
		}
		task.Status = task.Archive.PreviousStatus
		task.Archive = nil
		appendTaskEvent(task, Event{Type: "archive_restored", Summary: "restored to " + string(task.Status), CreatedAt: now})
		return nil
	})
}
