package coderun

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// HelperCommand selects the private IPC entry point of the Core executable.
	HelperCommand   = "run-code-helper"
	maxRunTime      = 15 * time.Second
	maxCodeBytes    = 64 << 10
	maxArgsBytes    = 128 << 10
	maxToolBytes    = 4 << 20
	maxFrameBytes   = maxToolBytes + 64<<10
	maxResultBytes  = 64 << 10
	maxLogBytes     = 8 << 10
	maxErrorBytes   = 4 << 10
	maxToolName     = 256
	maxCalls        = 128
	maxConcurrent   = 8
	helperHeapLimit = 128 << 20
)

// Output is the script's JSON return value and its captured console logs.
// SavedPath is set when the caller persisted the inline code before running;
// it travels on the success value and on *PersistError so a failed run still
// tells the model where to edit next. The helper process never sets it.
type Output struct {
	Result    json.RawMessage `json:"result"`
	Logs      string          `json:"logs"`
	SavedPath string          `json:"saved_path,omitempty"`
}

// PersistError wraps an execution failure that happened after the inline code
// was persisted, carrying the saved path alongside the underlying error.
type PersistError struct {
	SavedPath string
	Err       error
}

func (e *PersistError) Error() string { return e.Err.Error() }
func (e *PersistError) Unwrap() error { return e.Err }

type scriptInput struct {
	Code string          `json:"code"`
	Args json.RawMessage `json:"args"`
}

type toolCall struct {
	ID   int             `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type toolReply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type helperMessage struct {
	Call   *toolCall `json:"call,omitempty"`
	Output *Output   `json:"output,omitempty"`
	Error  string    `json:"error,omitempty"`
}

func frames(r io.Reader) *bufio.Scanner {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), maxFrameBytes)
	return s
}

func readFrame(s *bufio.Scanner, v any) error {
	if !s.Scan() {
		if err := s.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	return json.Unmarshal(s.Bytes(), v)
}

func clipText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	const suffix = "… [truncated]"
	return strings.ToValidUTF8(s[:limit-len(suffix)], "") + suffix
}

func checkCall(c *toolCall, nextID int) error {
	if c.ID != nextID || c.ID > maxCalls {
		return errors.New("invalid helper tool call sequence")
	}
	if len(c.Name) == 0 || len(c.Name) > maxToolName || len(c.Args) > maxArgsBytes {
		return fmt.Errorf("invalid helper tool call %d", c.ID)
	}
	return nil
}
