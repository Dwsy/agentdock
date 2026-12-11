package coderun

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
)

// execute runs the script body inside a moejs runtime on an event loop.
// The loop owns the runtime while it runs: host tool calls return promises
// settled from bridge goroutines, and loop.Run returns when nothing keeps
// the loop alive (no unsettled tool promise, no timer). A script that waits
// forever on a promise nobody settles would hang the loop, so the parent's
// deadline (enforced by killing this helper) remains the hard bound; the
// watchdog in helper.go is the second bound. Memory is bounded by moejs's
// own limit instead of a heap watchdog: exceeding it stops the script with
// ErrMemoryLimit, which cannot be caught from JavaScript.
func execute(input scriptInput, send func(toolCall) error, replies <-chan toolReply) (out Output, err error) {
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: helperHeapLimit})
	// OnError swallows callback errors: a tool promise that rejects and is
	// not caught by the script (e.g. the over-limit calls in a
	// Promise.allSettled) must not stop the loop. The script promise's own
	// state decides the verdict below.
	loop, err := eventloop.New(rt, eventloop.Options{OnError: func(error) {}})
	if err != nil {
		return out, fmt.Errorf("create event loop: %w", err)
	}

	var logs strings.Builder
	defer func() { out.Logs = logs.String() }()

	var mu sync.Mutex
	pending := make(map[int]func(func(*moejs.Runtime) (moejs.Value, error)))
	calls := 0
	serializingResult := false

	// rejectPromise builds a promise already rejected with a Go error, so
	// the script's catch / Promise.allSettled sees the same shape as a tool
	// failure instead of a synchronous throw out of the map callback.
	rejectPromise := func(err error) (moejs.Value, error) {
		p, settle := loop.NewPromise()
		settle(func(rt *moejs.Runtime) (moejs.Value, error) {
			return moejs.Undefined(), err
		})
		return p, nil
	}

	callTool := func(name string, argsValue moejs.Value) (moejs.Value, error) {
		mu.Lock()
		done := serializingResult
		mu.Unlock()
		if done {
			// Synchronous throw, not a rejected promise: this runs inside
			// the host's AppendJSON of the final result, where nobody is
			// awaiting and a rejection would be silently dropped.
			return moejs.Undefined(), errors.New("tools cannot be called while serializing the script result")
		}
		// Serialize outside the lock: AppendJSON can run user-defined
		// toJSON methods that call back into callTool, and the engine
		// goroutine must not be blocked behind mu while that happens.
		call, err := makeCall(name, argsValue, rt)
		if err != nil {
			return rejectPromise(err)
		}
		mu.Lock()
		// Assign the ID and check the budgets after serialization, so a
		// re-entrant call from toJSON is counted before this one.
		if calls >= maxCalls || len(pending) >= maxConcurrent {
			mu.Unlock()
			return rejectPromise(fmt.Errorf("tool call limit exceeded (%d total, %d concurrent)", maxCalls, maxConcurrent))
		}
		call.ID = calls + 1
		if err := send(call); err != nil {
			mu.Unlock()
			return rejectPromise(err)
		}
		calls = call.ID
		p, settle := loop.NewPromise()
		pending[call.ID] = settle
		mu.Unlock()
		return p, nil
	}

	// Bridge: tool replies arrive from the parent process on their own
	// goroutine; settle them on the loop. A reply whose promise already
	// settled (script rejected first) is dropped.
	go func() {
		for reply := range replies {
			job := reply
			loop.RunOnLoop(func(rt *moejs.Runtime) {
				mu.Lock()
				settle, ok := pending[job.ID]
				if ok {
					delete(pending, job.ID)
				}
				mu.Unlock()
				if !ok {
					return
				}
				settle(func(rt *moejs.Runtime) (moejs.Value, error) {
					if job.Error != "" {
						return moejs.Undefined(), errors.New(job.Error)
					}
					v, err := rt.ParseJSON(job.Result)
					if err != nil {
						return moejs.Undefined(), fmt.Errorf("decode tool result: %w", err)
					}
					return v, nil
				})
			})
		}
	}()

	// The tracker only reports rejections at the moment they happen, before
	// the script decides whether to catch them (Promise.allSettled does).
	// Recording the first one unconditionally would fail runs the script
	// recovered from, so the tracker is not used for the verdict: the
	// script promise's own state below decides. It stays as a diagnostic
	// sink only.
	_ = loop

	toolsValue, err := buildTools(rt, callTool)
	if err != nil {
		return out, err
	}
	consoleValue, err := buildConsole(rt, &logs)
	if err != nil {
		return out, err
	}

	fnSrc, err := moejs.CompileFunction("run_code", "tools,args,console", input.Code, moejs.FunctionOptions{Async: true})
	if err != nil {
		return out, fmt.Errorf("parse code: %w", err)
	}

	var scriptPromise moejs.Value
	var havePromise bool
	loopErr := loop.Run(func(rt *moejs.Runtime) error {
		fn, err := rt.RunScript(fnSrc)
		if err != nil {
			return fmt.Errorf("parse code: %w", err)
		}
		args, err := rt.ParseJSON(input.Args)
		if err != nil {
			return fmt.Errorf("decode script args: %w", err)
		}
		res, err := rt.CallFunction(fn, moejs.Undefined(), toolsValue, args, consoleValue)
		if err != nil {
			return err
		}
		scriptPromise = res
		havePromise = true
		return nil
	})
	if loopErr != nil {
		if errors.Is(loopErr, moejs.ErrMemoryLimit) {
			return out, errors.New("code helper exceeded its memory limit")
		}
		var interrupted *moejs.InterruptedError
		if errors.As(loopErr, &interrupted) {
			if cause, ok := interrupted.Value.(error); ok && cause != nil {
				return out, fmt.Errorf("code execution interrupted: %w", cause)
			}
			return out, errors.New("code execution interrupted")
		}
		if !havePromise {
			return out, loopErr
		}
	}

	if !havePromise {
		return out, errors.New("script promise never settled")
	}
	state, result, _ := moejs.PromiseResult(scriptPromise)
	if state == moejs.PromiseRejected {
		return out, fmt.Errorf("script rejected: %s", clipText(valueString(result), maxErrorBytes))
	}
	if state != moejs.PromiseFulfilled {
		return out, errors.New("script promise never settled")
	}

	mu.Lock()
	serializingResult = true
	mu.Unlock()
	encoded, err := rt.AppendJSON(nil, result)
	if err != nil {
		return out, fmt.Errorf("serialize script result: %w", err)
	}
	if len(encoded) == 0 {
		encoded = []byte("null")
	}
	if len(encoded) > maxResultBytes {
		return out, fmt.Errorf("script result exceeds %d bytes; return only the fields you need", maxResultBytes)
	}
	out.Result = json.RawMessage(encoded)
	return out, nil
}

// buildTools creates the Proxy the script sees as `tools`. The captured host
// function is the `call` the factory closes over: it returns the promise
// callTool created for this invocation.
func buildTools(rt *moejs.Runtime, callTool func(name string, args moejs.Value) (moejs.Value, error)) (moejs.Value, error) {
	factorySrc, err := moejs.CompileFunction("tools-factory", "call", `
		return new Proxy(Object.create(null), {
			get(_, name) {
				if (typeof name === "string" && name !== "then" && name !== "toJSON") {
					return (args) => call(name, args);
				}
			}
		});
	`, moejs.FunctionOptions{})
	if err != nil {
		return moejs.Undefined(), err
	}
	factory, err := rt.RunScript(factorySrc)
	if err != nil {
		return moejs.Undefined(), err
	}
	callFn := moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		name := moejs.Arg(args, 0).String()
		return callTool(name, moejs.Arg(args, 1))
	})
	return rt.CallFunction(factory, moejs.Undefined(), rt.Function("call", 2, callFn))
}

// buildConsole creates the console object the script sees. Each method
// appends to the shared logs buffer; values are stringified the same way
// the previous implementation did (strings verbatim, other values via
// their String() form), capped at maxLogBytes with a truncation marker.
func buildConsole(rt *moejs.Runtime, logs *strings.Builder) (moejs.Value, error) {
	logFn := moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		for i, v := range args {
			if logs.Len() >= maxLogBytes {
				break
			}
			if i > 0 {
				appendLog(logs, " ")
			}
			appendLog(logs, valueString(v))
		}
		appendLog(logs, "\n")
		return moejs.Undefined(), nil
	})
	src, err := moejs.CompileFunction("console-factory", "log", `
		return { log, info: log, warn: log, error: log, debug: log };
	`, moejs.FunctionOptions{})
	if err != nil {
		return moejs.Undefined(), err
	}
	fn, err := rt.RunScript(src)
	if err != nil {
		return moejs.Undefined(), err
	}
	return rt.CallFunction(fn, moejs.Undefined(), rt.Function("log", 1, logFn))
}

func makeCall(name string, args moejs.Value, rt *moejs.Runtime) (toolCall, error) {
	if name == ToolName {
		return toolCall{}, errors.New("run_code cannot call itself")
	}
	if len(name) == 0 || len(name) > maxToolName {
		return toolCall{}, errors.New("invalid tool name")
	}
	data := "{}"
	if !args.IsUndefined() {
		encoded, err := rt.AppendJSON(nil, args)
		if err != nil {
			return toolCall{}, fmt.Errorf("serialize tool arguments: %w", err)
		}
		if len(encoded) > maxArgsBytes {
			return toolCall{}, fmt.Errorf("tool arguments exceed %d bytes", maxArgsBytes)
		}
		data = string(encoded)
	}
	if !strings.HasPrefix(data, "{") {
		return toolCall{}, errors.New("tool arguments must be a JSON object")
	}
	return toolCall{Name: name, Args: json.RawMessage(data)}, nil
}

func valueString(v moejs.Value) string {
	if v.IsUndefined() {
		return "undefined"
	}
	// A rejected Error's String() is "[object Error]"; Message() reads the
	// message property without running JS, which is what the model needs
	// to see (e.g. a disabled child tool's TOOL_DISABLED).
	if obj := v.AsObject(); obj != nil {
		if exc := (&moejs.Exception{Value: v}); exc.Message() != "" {
			return exc.Message()
		}
	}
	return v.String()
}

func appendLog(logs *strings.Builder, s string) {
	const marker = "… [truncated]"
	remaining := maxLogBytes - len(marker) - logs.Len()
	if remaining < 0 {
		return
	}
	if len(s) > remaining {
		logs.WriteString(strings.ToValidUTF8(s[:remaining], ""))
		logs.WriteString(marker)
		return
	}
	logs.WriteString(s)
}
