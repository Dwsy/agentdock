package coderun

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// HelperMain runs before Core starts any listeners or initializes services.
func HelperMain() int {
	// The parent owns the request deadline. The helper also has a watchdog
	// so a stuck builtin cannot keep running if the parent disappears.
	defer time.AfterFunc(maxRunTime+time.Second, func() { os.Exit(2) }).Stop()
	debug.SetMemoryLimit(helperHeapLimit / 2)
	done := make(chan struct{})
	defer close(done)
	go watchHeap(done)

	dec := frames(os.Stdin)
	var input scriptInput
	if err := readFrame(dec, &input); err != nil {
		return 2
	}
	replies := make(chan toolReply)
	go func() {
		defer close(replies)
		for {
			var reply toolReply
			if err := readFrame(dec, &reply); err != nil {
				return
			}
			select {
			case replies <- reply:
			case <-done:
				return
			}
		}
	}()

	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	out, err := execute(input, func(c toolCall) error {
		return enc.Encode(helperMessage{Call: &c})
	}, replies)
	if err == nil {
		// AgentDock also renders structured output as indented MCP text. Bound
		// that representation here, where a deeply nested result cannot exhaust Core's heap.
		text, encodeErr := json.MarshalIndent(out, "", "  ")
		if encodeErr != nil {
			err = fmt.Errorf("encode script output: %w", encodeErr)
		} else if len(text) > maxResultBytes+maxLogBytes {
			err = fmt.Errorf("script output exceeds %d bytes; return only the fields you need", maxResultBytes+maxLogBytes)
		}
	}
	msg := helperMessage{Output: &out}
	if err != nil {
		msg = helperMessage{Error: clipText(err.Error(), maxErrorBytes)}
		if out.Logs != "" {
			msg.Error += fmt.Sprintf("\nConsole output:\n%s", out.Logs)
		}
	}
	if err := enc.Encode(msg); err != nil {
		return 2
	}
	return 0
}

func watchHeap(done <-chan struct{}) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	// Track heap objects including backing storage allocated inside Goja builtins.
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			metrics.Read(samples)
			if samples[0].Value.Uint64() > helperHeapLimit {
				os.Exit(helperMemoryExit)
			}
		}
	}
}
