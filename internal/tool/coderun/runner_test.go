package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
		}, nil, nil, "")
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
	_, err := Run(ctx, Request{Code: `for (;;) {}`}, nil, nil, nil, "")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("busy helper returned after %s with %v", time.Since(start), err)
	}
}

func TestRunCodeHelperMemoryLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Grow retained JS heap until the engine memory limit stops it. A
	// one-shot Uint8Array is charged to Go backing store, not the JS
	// allocation budget, so the limit only fires on sustained growth.
	_, err := Run(ctx, Request{Code: `const a = []; for (;;) { a.push(new Array(1024).fill(0)); }`}, nil, nil, nil, "")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("expected memory limit exit, got %v", err)
	}
}

func TestRunCodeBudgets(t *testing.T) {
	call := func(_ context.Context, _ string, _ map[string]any) (any, error) { return 1, nil }
	for _, tc := range []struct{ name, code, result, err string }{
		{"total", `let ok = 0; for (let i=0; i<132; i++) { try { ok += await tools.count(); } catch {} } return ok;`, `128`, ""},
		{"concurrent", `return (await Promise.allSettled(Array.from({length: 12}, () => tools.count()))).filter(p => p.status === 'fulfilled').length;`, `8`, ""},
		{"serialization reentry", `return await tools.count({toJSON() { tools.count(); return {}; }});`, `1`, ""},
		{"large result", `return 'x'.repeat(70000);`, "", "return only the fields you need"},
		{"large formatted result", `let v = 0; for (let i=0; i<250; i++) v = [v]; return v;`, "", "return only the fields you need"},
		{"large logs", `console.log('🚀'.repeat(10000)); return 1;`, `1`, ""},
		{"syntax", `return (`, "", "parse code"},
		{"unsettled promise", `return new Promise(() => {});`, "", "never settled"},
		{"no return", ``, "", "exactly one of code or path"},
		{"implicit undefined", `console.log('hi');`, `null`, ""},
		{"result toJSON", `return {toJSON() { tools.count(); return 1; }};`, "", "serializing the script result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Run(context.Background(), Request{Code: tc.code}, call, nil, nil, "")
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
	}, nil, nil, "")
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

func TestRunCodePathExecutesFile(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "s.mjs")
	if err := os.WriteFile(script, []byte("return args.x + 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolve := func(raw string) (string, error) {
		if raw != "s.mjs" {
			return "", fmt.Errorf("unexpected path %q", raw)
		}
		return script, nil
	}
	out, err := Run(context.Background(), Request{Path: "s.mjs", Args: map[string]any{"x": 41}}, nil, resolve, nil, "")
	if err != nil || string(out.Result) != "42" {
		t.Fatalf("path run = %s, %v", out.Result, err)
	}
	if out.SavedPath != "" {
		t.Fatalf("path run must not report saved_path, got %q", out.SavedPath)
	}
}

func TestRunCodeRejectsBadSourceCombinations(t *testing.T) {
	resolve := func(string) (string, error) { return "", errors.New("unused") }
	for _, tc := range []struct {
		name string
		req  Request
		want string
	}{
		{"neither", Request{}, "exactly one of code or path"},
		{"both", Request{Code: "return 1;", Path: "s.mjs"}, "exactly one of code or path"},
		{"persist with path", Request{Path: "s.mjs", Persist: true}, "persist applies only to inline code"},
		{"persist without callback", Request{Code: "return 1;", Persist: true}, "persist is not available"},
		{"path without resolver", Request{Path: "s.mjs"}, "path-based run_code is not available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Run(context.Background(), tc.req, nil, resolve, nil, "")
			// The path-without-resolver case passes a resolver that errors;
			// use a nil resolver there instead.
			if tc.name == "path without resolver" {
				_, err = Run(context.Background(), tc.req, nil, nil, nil, "")
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestRunCodePersistReturnsSavedPath(t *testing.T) {
	dir := t.TempDir()
	persist := func(d string, code []byte) (string, error) {
		if d != dir {
			return "", fmt.Errorf("unexpected persist dir %q", d)
		}
		path := filepath.Join(dir, "saved.mjs")
		if err := os.WriteFile(path, code, 0o600); err != nil {
			return "", err
		}
		return path, nil
	}
	out, err := Run(context.Background(), Request{Code: "return 7;", Persist: true}, nil, nil, persist, dir)
	if err != nil || string(out.Result) != "7" {
		t.Fatalf("persist run = %s, %v", out.Result, err)
	}
	if out.SavedPath != filepath.Join(dir, "saved.mjs") {
		t.Fatalf("saved_path = %q", out.SavedPath)
	}
	data, err := os.ReadFile(out.SavedPath)
	if err != nil || string(data) != "return 7;" {
		t.Fatalf("persisted content = %q, %v", data, err)
	}
}

func TestRunCodePersistErrorCarriesSavedPath(t *testing.T) {
	dir := t.TempDir()
	persist := func(_ string, code []byte) (string, error) {
		path := filepath.Join(dir, "saved.mjs")
		if err := os.WriteFile(path, code, 0o600); err != nil {
			return "", err
		}
		return path, nil
	}
	_, err := Run(context.Background(), Request{Code: "return (", Persist: true}, nil, nil, persist, dir)
	var persistErr *PersistError
	if !errors.As(err, &persistErr) {
		t.Fatalf("expected *PersistError, got %T: %v", err, err)
	}
	if persistErr.SavedPath != filepath.Join(dir, "saved.mjs") || persistErr.Err == nil {
		t.Fatalf("persist error = %+v", persistErr)
	}
	if _, statErr := os.Stat(persistErr.SavedPath); statErr != nil {
		t.Fatalf("persisted file missing: %v", statErr)
	}
}

func TestRunCodePathTooLargeRejected(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "big.mjs")
	big := strings.Repeat("x", maxCodeBytes+1)
	if err := os.WriteFile(script, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	resolve := func(string) (string, error) { return script, nil }
	_, err := Run(context.Background(), Request{Path: "big.mjs"}, nil, resolve, nil, "")
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected size rejection, got %v", err)
	}
}
