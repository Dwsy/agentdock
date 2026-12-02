package coderun

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

type pendingCall struct {
	resolve func(any) error
	reject  func(any) error
}

// All promise settlement happens on the goroutine that owns the VM.
func execute(input scriptInput, send func(toolCall) error, replies <-chan toolReply) (out Output, err error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(1024)
	jsonObject := vm.Get("JSON").ToObject(vm)
	parse, _ := goja.AssertFunction(jsonObject.Get("parse"))
	stringify, _ := goja.AssertFunction(jsonObject.Get("stringify"))
	decode := func(raw json.RawMessage) (goja.Value, error) {
		return parse(goja.Undefined(), vm.ToValue(string(raw)))
	}
	encode := func(v goja.Value) (string, error) {
		text, err := stringify(goja.Undefined(), v)
		if err != nil {
			return "", err
		}
		if goja.IsUndefined(text) {
			return "null", nil
		}
		return text.String(), nil
	}
	args, err := decode(input.Args)
	if err != nil {
		return out, fmt.Errorf("decode script args: %w", err)
	}
	var logs strings.Builder
	defer func() { out.Logs = logs.String() }()
	log := func(c goja.FunctionCall) goja.Value {
		for i, v := range c.Arguments {
			if logs.Len() >= maxLogBytes {
				break
			}
			if i > 0 {
				appendLog(&logs, " ")
			}
			if s, ok := v.(goja.String); ok {
				appendLog(&logs, s.String())
			} else if goja.IsUndefined(v) {
				appendLog(&logs, "undefined")
			} else if text, err := encode(v); err == nil {
				appendLog(&logs, text)
			} else {
				appendLog(&logs, "[unserializable]")
			}
		}
		appendLog(&logs, "\n")
		return goja.Undefined()
	}
	console := vm.NewObject()
	for _, method := range []string{"log", "info", "warn", "error", "debug"} {
		_ = console.Set(method, log)
	}
	pending := make(map[int]pendingCall)
	calls := 0
	serializingResult := false
	errorConstructor, _ := goja.AssertConstructor(vm.Get("Error"))
	jsError := func(message string) goja.Value {
		obj, err := errorConstructor(nil, vm.ToValue(message))
		if err != nil {
			return vm.ToValue(message)
		}
		return obj
	}
	callTool := func(c goja.FunctionCall) goja.Value {
		if serializingResult {
			panic(jsError("tools cannot be called while serializing the script result"))
		}
		name := c.Argument(0).String()
		p, resolve, reject := vm.NewPromise()
		call, err := makeCall(name, c.Argument(1), encode)
		// Serializing arguments can run user-defined toJSON methods that call tools.
		// Assign the ID and check the budgets after those calls have been registered.
		if err == nil {
			if calls >= maxCalls || len(pending) >= maxConcurrent {
				err = fmt.Errorf("tool call limit exceeded (%d total, %d concurrent)", maxCalls, maxConcurrent)
			} else {
				call.ID = calls + 1
				err = send(call)
			}
		}
		if err != nil {
			_ = reject(jsError(clipText(err.Error(), maxErrorBytes)))
		} else {
			calls = call.ID
			pending[call.ID] = pendingCall{resolve: resolve, reject: reject}
		}
		return vm.ToValue(p)
	}
	factoryValue, err := vm.RunString(`(call => new Proxy(Object.create(null), {
		get(_, name) {
			if (typeof name === "string" && name !== "then" && name !== "toJSON") {
				return args => call(name, args);
			}
		}
	}))`)
	if err != nil {
		return out, err
	}
	factory, _ := goja.AssertFunction(factoryValue)
	tools, err := factory(goja.Undefined(), vm.ToValue(callTool))
	if err != nil {
		return out, err
	}
	constructor, err := vm.RunString(`(async function () {}).constructor`)
	if err != nil {
		return out, err
	}
	// Pass the source as a constructor argument so it must parse as a function body.
	fn, err := vm.New(constructor, vm.ToValue("tools"), vm.ToValue("args"), vm.ToValue("console"), vm.ToValue(input.Code))
	if err != nil {
		return out, fmt.Errorf("parse code: %w", err)
	}
	unhandled := make(map[*goja.Promise]struct{})
	vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			unhandled[p] = struct{}{}
		} else {
			delete(unhandled, p)
		}
	})
	run, _ := goja.AssertFunction(fn)
	v, err := run(goja.Undefined(), tools, args, console)
	if err != nil {
		return out, fmt.Errorf("execute code: %w", err)
	}
	p := v.Export().(*goja.Promise)
	for len(pending) != 0 && p.State() != goja.PromiseStateRejected {
		reply, ok := <-replies
		if !ok {
			return out, errors.New("tool reply channel closed")
		}
		call, ok := pending[reply.ID]
		if !ok {
			return out, errors.New("unexpected tool reply")
		}
		delete(pending, reply.ID)
		if reply.Error != "" {
			err = call.reject(jsError(reply.Error))
		} else {
			var result goja.Value
			result, err = decode(reply.Result)
			if err == nil {
				err = call.resolve(result)
			}
		}
		if err != nil {
			return out, fmt.Errorf("settle tool call: %w", err)
		}
	}
	serializingResult = true
	if p.State() == goja.PromiseStateRejected {
		return out, rejection(vm, p)
	}
	for failed := range unhandled {
		return out, rejection(vm, failed)
	}
	if p.State() != goja.PromiseStateFulfilled {
		return out, errors.New("script promise never settled")
	}
	result, err := encode(p.Result())
	if err != nil {
		return out, fmt.Errorf("serialize script result: %w", err)
	}
	if len(result) > maxResultBytes {
		return out, fmt.Errorf("script result exceeds %d bytes; return only the fields you need", maxResultBytes)
	}
	out.Result = json.RawMessage(result)
	return out, nil
}

func makeCall(name string, args goja.Value, encode func(goja.Value) (string, error)) (toolCall, error) {
	if name == ToolName {
		return toolCall{}, errors.New("run_code cannot call itself")
	}
	if len(name) == 0 || len(name) > maxToolName {
		return toolCall{}, errors.New("invalid tool name")
	}
	data := "{}"
	if !goja.IsUndefined(args) {
		var err error
		data, err = encode(args)
		if err != nil {
			return toolCall{}, fmt.Errorf("serialize tool arguments: %w", err)
		}
		if !strings.HasPrefix(data, "{") {
			return toolCall{}, errors.New("tool arguments must be a JSON object")
		}
	}
	if len(data) > maxArgsBytes {
		return toolCall{}, fmt.Errorf("tool arguments exceed %d bytes", maxArgsBytes)
	}
	return toolCall{Name: name, Args: json.RawMessage(data)}, nil
}

func rejection(vm *goja.Runtime, p *goja.Promise) error {
	message := "script rejected"
	if vm.Try(func() { message = p.Result().String() }) != nil {
		return errors.New(message)
	}
	return fmt.Errorf("script rejected: %s", clipText(message, maxErrorBytes))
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
