package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == HelperCommand {
		os.Exit(HelperMain())
	}
	os.Exit(m.Run())
}

func TestRunCodeCancellationStopsHelperAndChildCall(t *testing.T) {
	type key struct{}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), key{}, "parent value"))
	defer cancel()
	called := make(chan bool, 1)
	childErr := make(chan error, 1)
	finished := make(chan error, 1)
	go func() {
		_, err := Run(ctx, Request{Code: `await tools.wait();`}, func(ctx context.Context, name string, _ map[string]any) (any, error) {
			called <- ctx.Value(key{}) == "parent value" && name == "wait"
			<-ctx.Done()
			childErr <- ctx.Err()
			return nil, ctx.Err()
		})
		finished <- err
	}()
	select {
	case inherited := <-called:
		if !inherited {
			t.Fatal("tool did not inherit the request context")
		}
	case err := <-finished:
		t.Fatalf("script exited before calling the tool: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("tool call did not start")
	}
	cancel()
	for _, result := range []<-chan error{finished, childErr} {
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context cancellation, got %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("cancellation did not propagate")
		}
	}
}

func TestRunCodeDeadlineStopsBusyHelper(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Run(ctx, Request{Code: `for (;;) {}`}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("busy helper returned after %s with %v", time.Since(start), err)
	}
}

func TestRunCodeHelperMemoryLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Retain and touch the backing store until the separate heap watchdog fires.
	_, err := Run(ctx, Request{Code: `const buf = new Uint8Array(160 * 1024 * 1024); for (;;) { buf[0]++; }`}, nil)
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("expected memory limit exit, got %v", err)
	}
}

func TestRunCodeBudgets(t *testing.T) {
	call := func(_ context.Context, _ string, _ map[string]any) (any, error) { return 1, nil }
	for _, tc := range []struct{ name, code, result, err string }{
		{"total", `let ok = 0; for (let i=0; i<36; i++) { try { ok += await tools.count(); } catch {} } return ok;`, `32`, ""},
		{"concurrent", `return (await Promise.allSettled(Array.from({length: 12}, () => tools.count()))).filter(p => p.status === 'fulfilled').length;`, `8`, ""},
		{"serialization reentry", `return await tools.count({toJSON() { tools.count(); return {}; }});`, `1`, ""},
		{"large result", `return 'x'.repeat(70000);`, "", "return only the fields you need"},
		{"large formatted result", `let v = 0; for (let i=0; i<250; i++) v = [v]; return v;`, "", "return only the fields you need"},
		{"large logs", `console.log('🚀'.repeat(10000)); return 1;`, `1`, ""},
		{"syntax", `return (`, "", "parse code"},
		{"unsettled promise", `return new Promise(() => {});`, "", "never settled"},
		{"no return", ``, "", "code must contain"},
		{"implicit undefined", `console.log('hi');`, `null`, ""},
		{"result toJSON", `return {toJSON() { tools.count(); return 1; }};`, "", "serializing the script result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Run(context.Background(), Request{Code: tc.code}, call)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("expected %q, got %v", tc.err, err)
				}
				return
			}
			if err != nil || string(out.Result) != tc.result {
				t.Fatalf("expected %s, got %s, %v", tc.result, out.Result, err)
			}
			if tc.name == "large logs" && (len(out.Logs) > maxLogBytes || !strings.HasSuffix(out.Logs, "[truncated]")) {
				t.Fatalf("logs were not truncated, got %d bytes", len(out.Logs))
			}
		})
	}
}

func TestRunCodePromiseAllRunsToolsConcurrently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	go func() {
		for range 2 {
			select {
			case <-started:
			case <-ctx.Done():
				return
			}
		}
		close(release)
	}()
	out, err := Run(ctx, Request{Code: `return await Promise.all([tools.wait({x: 1}), tools.wait({x: 2})]);`}, func(ctx context.Context, _ string, args map[string]any) (any, error) {
		started <- struct{}{}
		select {
		case <-release:
			return args["x"], nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if err != nil || string(out.Result) != `[1,2]` {
		t.Fatalf("parallel script: %s, %v", out.Result, err)
	}
}

func TestDispatchRefusesNestedRunCode(t *testing.T) {
	reply := dispatch(context.Background(), toolCall{ID: 1, Name: ToolName, Args: json.RawMessage(`{}`)}, nil)
	if !strings.Contains(reply.Error, "cannot call itself") {
		t.Fatalf("nested call was not rejected: %+v", reply)
	}
}
