package command

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

func TestObserveSessionWaitBounds(t *testing.T) {
	svc, _ := newCommandTestService(t)
	for _, wait := range []int{-1, 46} {
		_, err := svc.Observe(t.Context(), SessionObserveRequest{Action: "status", WaitSeconds: wait})
		var toolErr *ToolError
		if !errors.As(err, &toolErr) || toolErr.Code != "INVALID_ARGUMENT" {
			t.Fatalf("wait_seconds=%d error = %v, want INVALID_ARGUMENT", wait, err)
		}
	}
	// List stays immediate and does not require a session ID, even with a wait value.
	result, err := svc.Observe(t.Context(), SessionObserveRequest{Action: "list", WaitSeconds: 45})
	if err != nil || result["count"] != 0 {
		t.Fatalf("empty list = %#v, %v", result, err)
	}
}

func TestObserveSessionWaitReturnsFinalOutputEarly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	svc, _ := newCommandTestService(t)
	id := startObserveTestCommand(t, svc, "read -r line; printf 'done:%s' \"$line\"")
	s, _ := svc.sessions.Get(id)

	type outcome struct {
		result Result
		err    error
	}
	finished := make(chan outcome, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	go func() {
		result, err := svc.Observe(ctx, SessionObserveRequest{Action: "status", SessionID: id, WaitSeconds: 45})
		finished <- outcome{result, err}
	}()
	select {
	case got := <-finished:
		t.Fatalf("returned before receiving stdin: %#v", got)
	default:
	}
	if err := s.Write("ready\n"); err != nil {
		t.Fatal(err)
	}
	got := <-finished
	if got.err != nil || got.result["status"] != "exited" || got.result["stdout"] != "done:ready" {
		t.Fatalf("final observation = %#v, %v", got.result, got.err)
	}
}

func TestObserveSessionWaitBudgetDoesNotStopCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	svc, _ := newCommandTestService(t)
	id := startObserveTestCommand(t, svc, "read -r line; printf 'done:%s' \"$line\"")
	s, _ := svc.sessions.Get(id)

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	request := SessionObserveRequest{Action: "status", SessionID: id}
	immediateCtx, stopImmediate := context.WithTimeout(ctx, 500*time.Millisecond)
	defer stopImmediate()
	immediate, err := svc.Observe(immediateCtx, request)
	if err != nil || immediateCtx.Err() != nil || immediate["status"] != "running" {
		t.Fatalf("default observation = %#v, %v; context = %v", immediate, err, immediateCtx.Err())
	}
	request.WaitSeconds = 1
	started := time.Now()
	result, err := svc.Observe(ctx, request)
	if err != nil || result["status"] != "running" || result["timed_out"] != false || time.Since(started) < time.Second {
		t.Fatalf("timed observation = %#v, %v after %s", result, err, time.Since(started))
	}
	if err := s.Write("after-budget\n"); err != nil {
		t.Fatal(err)
	}
	request.WaitSeconds = 3
	result, err = svc.Observe(ctx, request)
	if err != nil || result["status"] != "exited" || result["stdout"] != "done:after-budget" {
		t.Fatalf("later observation = %#v, %v", result, err)
	}
}

func TestObserveSessionWaitCancellationPreservesUnreadOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	svc, _ := newCommandTestService(t)
	id := startObserveTestCommand(t, svc, "read -r line; printf '%s' \"$line\"; read -r end; printf ':%s' \"$end\"")
	s, _ := svc.sessions.Get(id)
	if err := s.Write("keep-this\n"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	req := SessionObserveRequest{Action: "status", SessionID: id, WaitSeconds: 45}
	res, err := svc.Observe(ctx, req)
	if res != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled observation = %#v, %v", res, err)
	}
	if err := s.Write("still-running\n"); err != nil {
		t.Fatal(err)
	}
	finalCtx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	res, err = svc.Observe(finalCtx, req)
	if err != nil || res["stdout"] != "keep-this:still-running" {
		t.Fatalf("observation after cancellation = %#v, %v", res, err)
	}
}

func startObserveTestCommand(t *testing.T, svc *Service, cmd string) string {
	t.Helper()
	timeout := 10_000
	result, err := svc.Exec(t.Context(), ExecRequest{Cmd: cmd, TTY: true, ExecutionMode: "async", TimeoutMS: &timeout})
	if err != nil || result["status"] != "running" {
		t.Fatalf("start command = %#v, %v", result, err)
	}
	id, _ := result["session_id"].(string)
	if id == "" {
		t.Fatal("missing session ID")
	}
	return id
}
