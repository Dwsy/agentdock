package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/fs/processlock"
)

const defaultToolProfile = "default"

type toolProfileState struct {
	Active   string              `json:"active_profile"`
	Selected []string            `json:"selected"`
	Profiles map[string][]string `json:"profiles"`
}

func (s toolProfileState) enabled(name string) bool {
	return s.Active == defaultToolProfile || slices.Contains(s.Selected, name)
}

type toolProfileStore struct {
	path string
	mu   sync.Mutex
	last toolProfileState
}

func newToolProfileStore(home string) (*toolProfileStore, error) {
	store := &toolProfileStore{path: filepath.Join(home, "tool-profiles.json")}
	state, migrated, err := store.read()
	if err != nil {
		return nil, err
	}
	// 迁移结果固化回文件：否则每次启动都要依赖迁移表常驻，日后清理迁移表时
	// 老用户会再次起不来。写回失败不阻断启动——内存里的状态已经是对的。
	if migrated {
		if data, err := json.Marshal(state); err == nil {
			_ = atomicfile.Write(store.path, data, 0o600)
		}
	}
	store.last = state
	return store, nil
}

// read 读取工具档案。第二个返回值表示磁盘上的档案含有已改名的旧工具名、
// 已在内存中迁移——调用方可据此把迁移结果固化回文件。
func (s *toolProfileStore) read() (toolProfileState, bool, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return toolProfileState{Active: defaultToolProfile, Selected: []string{}, Profiles: map[string][]string{}}, false, nil
	}
	if err != nil {
		return toolProfileState{}, false, fmt.Errorf("read tool profiles: %w", err)
	}
	state, err := decodeToolProfileState(data)
	if err != nil {
		return toolProfileState{}, false, fmt.Errorf("invalid tool profiles state: %w", err)
	}
	normalized, err := json.Marshal(state)
	if err != nil {
		return state, false, nil
	}
	return state, !bytes.Equal(normalized, data), nil
}

// Reload across Core processes sharing a home. Keep enforcing the last valid
// selection on runtime reads if the file becomes unreadable or corrupt.
func (s *toolProfileStore) snapshot() (toolProfileState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, _, err := s.read()
	if err == nil {
		s.last = state
	}
	return s.last, err
}

func (s *toolProfileStore) update(ctx context.Context, action toolProfileAction) (toolProfileState, error) {
	lock, err := processlock.Acquire(ctx, s.path+".lock")
	if err != nil {
		return toolProfileState{}, fmt.Errorf("lock tool profiles: %w", err)
	}
	defer lock.Release()
	s.mu.Lock()
	defer s.mu.Unlock()
	state, _, err := s.read()
	if err != nil {
		return toolProfileState{}, err
	}
	if err := ctx.Err(); err != nil {
		return toolProfileState{}, err
	}
	changed, err := state.apply(action)
	if err != nil {
		return toolProfileState{}, err
	}
	if changed {
		data, err := json.Marshal(state)
		if err != nil {
			return toolProfileState{}, fmt.Errorf("encode tool profiles: %w", err)
		}
		if err := atomicfile.Write(s.path, data, 0o600); err != nil {
			return toolProfileState{}, fmt.Errorf("write tool profiles: %w", err)
		}
	}
	s.last = state
	return state, nil
}

type toolProfileAction struct {
	kind    string
	name    string
	enabled bool
	replace bool
}

func (s *toolProfileState) apply(action toolProfileAction) (bool, error) {
	switch action.kind {
	case "toggle":
		if s.enabled(action.name) == action.enabled {
			return false, nil
		}
		selected := make([]string, 0, len(toolSpecs))
		for _, spec := range toolSpecs {
			enabled := s.enabled(spec.Name)
			if spec.Name == action.name {
				enabled = action.enabled
			}
			if enabled {
				selected = append(selected, spec.Name)
			}
		}
		s.Selected = selected
		s.Active = ""
	case "save":
		if _, exists := s.Profiles[action.name]; exists && !action.replace {
			return false, toolError("TOOL_PROFILE_EXISTS", "a profile with that name already exists", "conflict")
		}
		if s.Active == defaultToolProfile {
			s.Selected = make([]string, 0, len(toolSpecs))
			for _, spec := range toolSpecs {
				s.Selected = append(s.Selected, spec.Name)
			}
		}
		s.Profiles[action.name] = s.Selected
		s.Active = action.name
	case "activate":
		if action.name == defaultToolProfile {
			s.Selected = []string{}
		} else {
			selected, exists := s.Profiles[action.name]
			if !exists {
				return false, toolError("TOOL_PROFILE_NOT_FOUND", "tool profile does not exist", "not_found")
			}
			s.Selected = selected
		}
		s.Active = action.name
	}
	return true, nil
}

// RuntimeToolProfiles returns the selection or applies one configuration action.
func (r *Runtime) RuntimeToolProfiles(ctx context.Context, body []byte, update bool) (Result, error) {
	var state toolProfileState
	var err error
	if update {
		action, decodeErr := decodeToolProfileAction(body)
		if decodeErr != nil {
			return nil, toolError("TOOL_PROFILE_INVALID", decodeErr.Error(), "validation")
		}
		state, err = r.toolProfiles.update(ctx, action)
	} else {
		state, err = r.toolProfiles.snapshot()
	}
	if err != nil {
		var actionErr *ToolError
		if errors.As(err, &actionErr) {
			return nil, actionErr
		}
		return nil, toolErrorCause("TOOL_PROFILE_STATE_ERROR", err.Error(), "runtime", nil, err)
	}
	profiles := make([]string, 1, len(state.Profiles)+1)
	profiles[0] = defaultToolProfile
	for name := range state.Profiles {
		profiles = append(profiles, name)
	}
	slices.Sort(profiles[1:])
	tools := make([]map[string]any, 0, len(toolSpecs))
	for _, spec := range toolSpecs {
		_, available := r.toolValidators[spec.Name]
		tools = append(tools, map[string]any{
			"name": spec.Name, "title": spec.Title, "available": available, "enabled": state.enabled(spec.Name),
		})
	}
	return Result{"ok": true, "active_profile": state.Active, "profiles": profiles, "tools": tools}, nil
}

func decodeToolProfileAction(data []byte) (toolProfileAction, error) {
	if len(data) > 64*1024 {
		return toolProfileAction{}, errors.New("tool profile request body is too large")
	}
	fields, err := toolProfileObject(data)
	if err != nil {
		return toolProfileAction{}, err
	}
	var kind, name *string
	if json.Unmarshal(fields["action"], &kind) != nil || kind == nil ||
		json.Unmarshal(fields["name"], &name) != nil || name == nil {
		return toolProfileAction{}, errors.New("action and name must be strings")
	}
	action := toolProfileAction{kind: *kind, name: *name}
	switch action.kind {
	case "toggle":
		var enabled *bool
		if len(fields) != 3 || json.Unmarshal(fields["enabled"], &enabled) != nil || enabled == nil {
			return action, errors.New("toggle requires exactly action, name and a boolean enabled")
		}
		if _, exists := toolSpecByName(action.name); !exists {
			return action, errors.New("unknown registered tool name")
		}
		action.enabled = *enabled
	case "save":
		if len(fields) != 2 {
			var replace *bool
			if len(fields) != 3 || json.Unmarshal(fields["replace"], &replace) != nil || replace == nil || !*replace {
				return action, errors.New("save accepts only action, name and optional replace: true")
			}
			action.replace = true
		}
		if action.name == defaultToolProfile {
			return action, errors.New("default is a reserved profile name")
		}
		if !validToolProfileName(action.name) {
			return action, errors.New("profile name must contain 1 to 128 characters without control characters or surrounding whitespace")
		}
	case "activate":
		if len(fields) != 2 || !validToolProfileName(action.name) {
			return action, errors.New("activate requires exactly action and a valid profile name")
		}
	default:
		return action, errors.New("action must be toggle, save or activate")
	}
	return action, nil
}

func validToolProfileName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.RuneCountInString(name) <= 128 &&
		strings.IndexFunc(name, unicode.IsControl) == -1
}

func decodeToolProfileState(data []byte) (toolProfileState, error) {
	var state toolProfileState
	fields, err := toolProfileObject(data)
	if err != nil {
		return state, err
	}
	var active *string
	if len(fields) != 3 || json.Unmarshal(fields["active_profile"], &active) != nil || active == nil {
		return state, errors.New("expected active_profile, selected and profiles")
	}
	state.Active = *active
	state.Selected, err = decodeToolSelection(fields["selected"])
	if err != nil {
		return state, err
	}
	profiles, err := toolProfileObject(fields["profiles"])
	if err != nil {
		return state, fmt.Errorf("decode profiles: %w", err)
	}
	state.Profiles = make(map[string][]string, len(profiles))
	for name, raw := range profiles {
		if name == defaultToolProfile || !validToolProfileName(name) {
			return state, errors.New("invalid saved profile name")
		}
		selected, err := decodeToolSelection(raw)
		if err != nil {
			return state, fmt.Errorf("decode profile %q: %w", name, err)
		}
		state.Profiles[name] = selected
	}
	switch state.Active {
	case defaultToolProfile:
		if len(state.Selected) != 0 {
			return state, errors.New("default must use the registry selection")
		}
	case "":
	default:
		selected, exists := state.Profiles[state.Active]
		if !exists || !slices.Equal(selected, state.Selected) {
			return state, errors.New("active profile is missing or does not match the active selection")
		}
	}
	return state, nil
}

func decodeToolSelection(raw []byte) ([]string, error) {
	var selected []string
	if json.Unmarshal(raw, &selected) != nil || selected == nil {
		return nil, errors.New("tool selection must be an array of registered tool names")
	}
	// 工具改名后，磁盘上保存的旧档案里还留着旧名，而注册表里只有新名。校验失败
	// 会让 Core 启动即退出，用户升级后 AgentDock 直接起不来。所以先按改名表迁移。
	migrated := make([]string, 0, len(selected))
	for _, name := range selected {
		migrated = append(migrated, renamedToolName(name))
	}
	selected = migrated
	slices.Sort(selected)
	for i, name := range selected {
		if _, exists := toolSpecByName(name); !exists {
			return nil, fmt.Errorf("unknown registered tool %q in selection", name)
		}
		if i > 0 && selected[i-1] == name {
			return nil, fmt.Errorf("duplicate tool %q in selection", name)
		}
	}
	return selected, nil
}

// renamedToolNames 映射工具改名前后的名字。
//
// 工具改名会让磁盘上保存的工具档案失效：档案里仍是旧名，而注册表里只有新名，
// 校验失败会让 Core 启动即退出。升级时必须在这里登记旧名 → 新名，否则用户
// 升级后 AgentDock 直接起不来。
//
// 刻意保持「未登记的陌生名字仍然报错」的语义：状态文件损坏时宁可拒绝启动，
// 也不要在不可信的状态下运行。
var renamedToolNames = map[string]string{
	"list_dir": "tree_dir",
}

func renamedToolName(name string) string {
	if renamed, ok := renamedToolNames[name]; ok {
		return renamed
	}
	return name
}

func toolProfileObject(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') || !utf8.Valid(data) {
		return nil, errors.New("expected a JSON object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name := key.(string)
		if _, exists := fields[name]; exists {
			return nil, fmt.Errorf("duplicate field %q", name)
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, err
		}
		fields[name] = raw
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("expected a single JSON object")
	}
	return fields, nil
}
