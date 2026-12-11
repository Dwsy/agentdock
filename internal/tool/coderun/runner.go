package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/uvwt/agentdock/internal/process"
)

// CallTool dispatches a tool using the parent request's context.
type CallTool func(context.Context, string, map[string]any) (any, error)

// ResolveScriptPath maps a caller-supplied script path to an absolute file
// path. Specs layer passes workspace resolution here so coderun itself stays
// free of workspace knowledge and remains testable with plain temp dirs.
type ResolveScriptPath func(raw string) (string, error)

// PersistScript stores inline code at a fresh server-chosen path under dir
// and returns the absolute path. Specs layer passes a trace-root-scoped
// implementation; coderun owns only the naming scheme.
type PersistScript func(dir string, code []byte) (string, error)

// Run starts a copy of the Core to execute JavaScript and brokers its tool calls.
//
// Exactly one of request.Code / request.Path must be set. Path is resolved
// through resolvePath (relative paths follow the caller's working-directory
// rules) and read under the same byte budget as inline code. When
// request.Persist is set the inline code is written first (through persist)
// and the returned Output.SavedPath — or PersistError.SavedPath on failure —
// names the file, so the model can edit and re-run via Path. Nil resolve /
// persist callbacks fail fast instead of guessing a location.
func Run(ctx context.Context, request Request, call CallTool, resolvePath ResolveScriptPath, persist PersistScript, persistDir string) (Output, error) {
	hasCode := strings.TrimSpace(request.Code) != ""
	hasPath := strings.TrimSpace(request.Path) != ""
	if hasCode == hasPath {
		return Output{}, fmt.Errorf("exactly one of code or path is required")
	}
	if request.Persist && hasPath {
		return Output{}, fmt.Errorf("persist applies only to inline code; path-based scripts are already persisted")
	}
	code := request.Code
	if hasPath {
		if resolvePath == nil {
			return Output{}, fmt.Errorf("path-based run_code is not available in this context")
		}
		abs, err := resolvePath(request.Path)
		if err != nil {
			return Output{}, fmt.Errorf("resolve script path %q: %w", request.Path, err)
		}
		loaded, err := readScriptFile(abs)
		if err != nil {
			return Output{}, err
		}
		code = loaded
	}
	if strings.TrimSpace(code) == "" || len(code) > maxCodeBytes {
		return Output{}, fmt.Errorf("code must contain 1 to %d bytes of JavaScript", maxCodeBytes)
	}
	savedPath := ""
	if request.Persist {
		if persist == nil || strings.TrimSpace(persistDir) == "" {
			return Output{}, fmt.Errorf("persist is not available in this context")
		}
		persisted, err := persist(persistDir, []byte(code))
		if err != nil {
			return Output{}, fmt.Errorf("persist script: %w", err)
		}
		savedPath = persisted
	}
	out, err := runScript(ctx, code, request, call)
	if savedPath != "" {
		if err != nil {
			return Output{}, &PersistError{SavedPath: savedPath, Err: err}
		}
		out.SavedPath = savedPath
	}
	return out, err
}

// readScriptFile reads a script file under the same budget as inline code.
// Opening (not Stat-then-read) keeps the size check honest for special files.
func readScriptFile(abs string) (string, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", fmt.Errorf("open script file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCodeBytes+1))
	if err != nil {
		return "", fmt.Errorf("read script file: %w", err)
	}
	if len(data) > maxCodeBytes {
		return "", fmt.Errorf("script file exceeds %d bytes", maxCodeBytes)
	}
	return string(data), nil
}

func runScript(ctx context.Context, code string, request Request, call CallTool) (Output, error) {
	if request.Args == nil {
		request.Args = map[string]any{}
	}
	args, err := json.Marshal(request.Args)
	if err != nil {
		return Output{}, fmt.Errorf("encode script args: %w", err)
	}
	if len(args) > maxArgsBytes {
		return Output{}, fmt.Errorf("script args exceed %d bytes", maxArgsBytes)
	}
	exe, err := os.Executable()
	if err != nil {
		return Output{}, fmt.Errorf("locate code helper: %w", err)
	}
	input := scriptInput{Code: code, Args: args}
	ctx, cancel := context.WithTimeout(ctx, maxRunTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, HelperCommand)
	process.ConfigureBackground(cmd)
	// The interpreter needs no service configuration or credentials.
	cmd.Env = []string{}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Output{}, fmt.Errorf("open code helper input: %w", err)
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Output{}, fmt.Errorf("open code helper output: %w", err)
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return Output{}, fmt.Errorf("start code helper: %w", err)
	}

	callCtx, stopCalls := context.WithCancel(ctx)
	defer stopCalls()
	msg, relayErr := relay(callCtx, stdin, stdout, input, call)
	stopCalls()
	_ = stdin.Close()
	if relayErr != nil && !errors.Is(relayErr, io.EOF) {
		_ = cmd.Process.Kill()
	}
	// CommandContext kills the helper at the deadline, even inside a JS builtin.
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return Output{}, fmt.Errorf("code execution stopped: %w", err)
	}
	if relayErr != nil {
		return Output{}, relayErr
	}
	if waitErr != nil {
		return Output{}, fmt.Errorf("code helper exited: %w", waitErr)
	}
	if msg.Error != "" {
		return Output{}, errors.New(clipText(msg.Error, maxErrorBytes+maxLogBytes+64))
	}
	return *msg.Output, nil
}

func relay(ctx context.Context, stdin io.Writer, stdout io.Reader, input scriptInput, call CallTool) (helperMessage, error) {
	enc := json.NewEncoder(stdin)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(input); err != nil {
		return helperMessage{}, fmt.Errorf("send code helper input: %w", err)
	}
	dec := frames(stdout)
	var send sync.Mutex
	slots := make(chan struct{}, maxConcurrent)
	for nextID := 1; ; nextID++ {
		var msg helperMessage
		if err := readFrame(dec, &msg); err != nil {
			return helperMessage{}, fmt.Errorf("code helper exited without a result: %w", err)
		}
		switch {
		case msg.Error != "":
			return msg, nil
		case msg.Output != nil:
			if len(msg.Output.Result) == 0 || len(msg.Output.Result) > maxResultBytes || len(msg.Output.Logs) > maxLogBytes {
				return helperMessage{}, errors.New("invalid code helper output")
			}
			return msg, nil
		case msg.Call != nil:
			if err := checkCall(msg.Call, nextID); err != nil {
				return helperMessage{}, err
			}
			select {
			case slots <- struct{}{}:
			default:
				return helperMessage{}, errors.New("code helper exceeded concurrent tool call limit")
			}
			go func(c toolCall) {
				reply := dispatch(ctx, c, call)
				<-slots
				send.Lock()
				defer send.Unlock()
				if ctx.Err() == nil {
					_ = enc.Encode(reply)
				}
			}(*msg.Call)
		default:
			return helperMessage{}, errors.New("invalid code helper message")
		}
	}
}

func dispatch(ctx context.Context, c toolCall, call CallTool) (reply toolReply) {
	reply.ID = c.ID
	defer func() {
		if recover() != nil {
			// This worker is outside the transport's handler goroutine.
			reply = toolReply{ID: c.ID, Error: "tool call failed unexpectedly"}
		}
	}()
	// The helper also checks this, but only the parent can enforce dispatch.
	if c.Name == ToolName {
		reply.Error = "run_code cannot call itself"
		return reply
	}
	var args map[string]any
	if err := json.Unmarshal(c.Args, &args); err != nil || args == nil {
		reply.Error = "tool arguments must be a JSON object"
		return reply
	}
	if err := ctx.Err(); err != nil {
		reply.Error = err.Error()
		return reply
	}
	result, err := call(ctx, c.Name, args)
	if err == nil {
		reply.Result, err = json.Marshal(result)
		if len(reply.Result) > maxToolBytes {
			err = fmt.Errorf("tool result exceeds %d bytes", maxToolBytes)
		}
	}
	if err != nil {
		reply.Result = nil
		reply.Error = clipText(fmt.Sprintf("%s: %v", c.Name, err), maxErrorBytes)
	}
	return reply
}
