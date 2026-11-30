package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/uvwt/agentdock/internal/manualllm"
)

// privacyConsole 返回控制台门面，隐私未配置时返回 nil。
func (r *Runtime) privacyConsole() *manualllm.PrivacyConsole {
	broker := r.ManualLLM()
	if broker == nil {
		return nil
	}
	return broker.PrivacyConsole()
}

// RuntimePrivacy 返回隐私总览：开关、密钥环、设置、模型与记录数。
// 未配置隐私时返回 available=false，让控制台显示「未启用」而不是报错。
func (r *Runtime) RuntimePrivacy(ctx context.Context) Result {
	if r == nil {
		return Result{"ok": true, "source": runtimeAPISource, "available": false}
	}
	console := r.privacyConsole()
	if console == nil {
		return Result{
			"ok":        true,
			"source":    runtimeAPISource,
			"available": false,
			"hint":      "手动推理通道未启用，隐私脱敏随之不可用。",
		}
	}
	state := console.Status(ctx)
	result := Result{
		"ok":        true,
		"source":    runtimeAPISource,
		"available": true,
		"enabled":   state.Enabled,
		"settings":  state.Settings,
		"model":     state.Model,
		"records":   state.Records,
		"download":  state.Download,
	}
	if state.Keyring != nil {
		result["keyring"] = state.Keyring
	}
	if state.KeyringError != "" {
		result["keyring_error"] = state.KeyringError
	}
	return result
}

// PrivacyUpdateRequest 是 POST /internal/runtime/privacy 的正文。指针字段区分
// 「没提这个字段」与「显式设成零值」，让更新保持局部语义。
type PrivacyUpdateRequest struct {
	Enabled      *bool            `json:"enabled"`
	Kinds        map[string]bool  `json:"kinds"`
	IgnoreTerms  *[]string        `json:"ignoreTerms"`
	Threshold    *float64         `json:"threshold"`
	ServerOptOut *map[string]bool `json:"serverOptOut"`
	ModelDir     *string          `json:"modelDir"`
}

// RuntimePrivacyUpdate 局部更新隐私设置并持久化到 settings.json。
func (r *Runtime) RuntimePrivacyUpdate(ctx context.Context, request PrivacyUpdateRequest) (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	state, err := console.UpdateSettings(func(settings *manualllm.PrivacySettings) error {
		if request.Enabled != nil {
			settings.Enabled = *request.Enabled
		}
		if request.Kinds != nil {
			// 只改提到的种类，其余沿用当前值。
			if settings.Kinds == nil {
				settings.Kinds = map[string]bool{}
			}
			for name, on := range request.Kinds {
				settings.Kinds[name] = on
			}
		}
		if request.IgnoreTerms != nil {
			settings.IgnoreTerms = *request.IgnoreTerms
		}
		if request.Threshold != nil {
			settings.Threshold = *request.Threshold
		}
		if request.ServerOptOut != nil {
			settings.ServerOptOut = *request.ServerOptOut
		}
		if request.ModelDir != nil {
			settings.ModelDir = strings.TrimSpace(*request.ModelDir)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return Result{
		"ok":       true,
		"source":   runtimeAPISource,
		"action":   "update",
		"enabled":  state.Enabled,
		"settings": state.Settings,
		"model":    state.Model,
	}, nil
}

// RuntimePrivacyPreview 处理控制台的「试一试」。persist 为真时是手动加密：
// 映射写进本机加密存储，之后能还原；为假时只试算，不落任何映射。
func (r *Runtime) RuntimePrivacyPreview(ctx context.Context, action, text string, persist bool) (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "mask":
		masked, spans, err := console.PreviewMask(ctx, text, persist)
		if err != nil {
			return nil, err
		}
		return Result{
			"ok":      true,
			"source":  runtimeAPISource,
			"action":  "mask",
			"persist": persist,
			"text":    masked,
			"spans":   spans,
		}, nil
	case "unmask":
		restored, count := console.PreviewUnmask(ctx, text)
		return Result{
			"ok":       true,
			"source":   runtimeAPISource,
			"action":   "unmask",
			"text":     restored,
			"restored": count,
		}, nil
	default:
		return nil, fmt.Errorf("preview action must be mask or unmask")
	}
}

// RuntimePrivacyRotate 立即轮换全局密钥，旧密钥保留以便旧占位符继续还原。
func (r *Runtime) RuntimePrivacyRotate(ctx context.Context) (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	state, err := console.RotateKey(ctx)
	if err != nil {
		return nil, err
	}
	result := Result{
		"ok":      true,
		"source":  runtimeAPISource,
		"action":  "rotate",
		"enabled": state.Enabled,
	}
	if state.Keyring != nil {
		result["keyring"] = state.Keyring
	}
	return result, nil
}

// RuntimePrivacyRecords 返回最近的脱敏记录，新记录在前。记录里永远没有原文。
func (r *Runtime) RuntimePrivacyRecords(limit int) (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	if limit <= 0 || limit > manualllm.PrivacyRecordsMaxLimit {
		limit = manualllm.PrivacyRecordsMaxLimit
	}
	records, err := console.Records(limit)
	if err != nil {
		return nil, err
	}
	return Result{
		"ok":      true,
		"source":  runtimeAPISource,
		"records": records,
		"count":   len(records),
	}, nil
}

// RuntimePrivacyClearRecords 清空脱敏记录台账。映射与会话状态不受影响。
func (r *Runtime) RuntimePrivacyClearRecords() (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	if err := console.ClearRecords(); err != nil {
		return nil, err
	}
	return Result{
		"ok":      true,
		"source":  runtimeAPISource,
		"action":  "clear",
		"cleared": true,
	}, nil
}

// RuntimePrivacyDownload 处理模型下载：start 开始、cancel 取消、status 看进度。
// 下载本身在后台跑，控制台每次轮询总览就能看到 done/total 与错误。
func (r *Runtime) RuntimePrivacyDownload(ctx context.Context, action string) (Result, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	console := r.privacyConsole()
	if console == nil {
		return nil, errors.New("privacy masking is unavailable because the manual LLM bridge is disabled")
	}
	var state manualllm.PrivacyDownloadState
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "start":
		state = console.StartDownload(ctx)
	case "cancel":
		state = console.CancelDownload()
	case "status", "":
		state = console.DownloadState()
	default:
		return nil, fmt.Errorf("download action must be start, cancel or status")
	}
	result := Result{
		"ok":       true,
		"source":   runtimeAPISource,
		"action":   strings.ToLower(strings.TrimSpace(action)),
		"download": state,
	}
	// 下载完成或取消后，模型状态可能刚变化，顺手回一份最新的，控制台少一次请求。
	if status := r.RuntimePrivacy(ctx); status != nil {
		result["model"] = status["model"]
	}
	return result, nil
}
