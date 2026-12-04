package manualllm

import (
	"context"
	"time"
)

// PrivacyConsole 是控制台操作隐私配置的门面。Broker 未配置隐私时为 nil，
// 调用方据此返回「不支持」而不是假装读到了默认值。
type PrivacyConsole struct {
	service *privacyService
}

// PrivacyConsole 返回 broker 的控制台门面；隐私未配置时返回 nil。
func (b *Broker) PrivacyConsole() *PrivacyConsole {
	if b == nil || b.privacy == nil {
		return nil
	}
	return &PrivacyConsole{service: b.privacy}
}

// PrivacyRecordsMaxLimit 是控制台一次最多取回的记录条数。
const PrivacyRecordsMaxLimit = 500

// PrivacyKeyView 是密钥环里一个密钥的对外描述，不含密钥字节。
type PrivacyKeyView struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	RetiredAt *time.Time `json:"retired_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Current   bool       `json:"current"`
}

// PrivacyKeyringStatus 描述当前生效的全局密钥与保留的旧密钥。
type PrivacyKeyringStatus struct {
	CurrentID string           `json:"current_id"`
	CreatedAt time.Time        `json:"created_at"`
	ExpiresAt time.Time        `json:"expires_at"`
	DaysLeft  int              `json:"days_left"`
	Expired   bool             `json:"expired"`
	Retained  int              `json:"retained"`
	MaxKeys   int              `json:"max_keys"`
	Lifetime  string           `json:"lifetime"`
	Keys      []PrivacyKeyView `json:"keys"`
}

// PrivacyModelStatus 报告本地模型是否就位，避免控制台把「开关打开但模型缺失」
// 显示成可用。
type PrivacyModelStatus struct {
	Dir       string   `json:"dir"`
	Installed bool     `json:"installed"`
	Threshold float64  `json:"threshold"`
	Revision  string   `json:"revision"`
	Missing   []string `json:"missing,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// PrivacySettingsView 是控制台要渲染的完整设置视图。
type PrivacySettingsView struct {
	Enabled      bool               `json:"enabled"`
	Kinds        []PrivacyKindsView `json:"kinds"`
	KindMap      map[string]bool    `json:"kind_map"`
	IgnoreTerms  []string           `json:"ignore_terms"`
	Threshold    float64            `json:"threshold"`
	ServerOptOut map[string]bool    `json:"server_opt_out"`
	ModelDir     string             `json:"model_dir"`
}

// PrivacyState 是 GET /internal/runtime/privacy 的完整状态。
type PrivacyState struct {
	Available    bool                  `json:"available"`
	Enabled      bool                  `json:"enabled"`
	Keyring      *PrivacyKeyringStatus `json:"keyring,omitempty"`
	KeyringError string                `json:"keyring_error,omitempty"`
	Settings     PrivacySettingsView   `json:"settings"`
	Model        PrivacyModelStatus    `json:"model"`
	Records      int                   `json:"records"`
	// Download 是模型下载的进度；没有下载时只是一份空闲状态。
	Download PrivacyDownloadState `json:"download"`
}

// PrivacyPreviewSpan 是预览里一段被遮掉的范围。Original 只在用户主动预览
// 时返回，用于展示原文和「加入白名单」，不写进明文台账。
type PrivacyPreviewSpan struct {
	Kind        string `json:"kind"`
	Placeholder string `json:"placeholder"`
	Original    string `json:"original,omitempty"`
	Head        string `json:"head"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
}

// PrivacyRecord 是一条脱敏记录：台账只存种类计数和占位符前缀，不含原文。
// Originals 在读取时从本机加密会话映射按占位符查得，查不到的不填。
type PrivacyRecord struct {
	At           time.Time         `json:"at"`
	Agent        string            `json:"agent"`
	Session      string            `json:"session,omitempty"`
	Server       string            `json:"server,omitempty"`
	Tool         string            `json:"tool,omitempty"`
	Kinds        map[string]int    `json:"kinds"`
	Placeholders []string          `json:"placeholders,omitempty"`
	Originals    map[string]string `json:"originals,omitempty"`
	Total        int               `json:"total"`
}

// Status 汇总开关、密钥环、设置、模型与记录数。密钥环读取失败（例如主密钥
// 被删或被换掉）不掩盖其余状态：控制台需要看到「设置正常但密钥不可用」。
func (c *PrivacyConsole) Status(ctx context.Context) PrivacyState {
	p := c.service
	settings := p.currentSettings()
	state := PrivacyState{
		Available: true,
		Enabled:   settings.Enabled,
		Settings:  p.settingsView(settings),
		Model:     p.modelStatus(settings),
		Download:  c.DownloadState(),
	}
	if ring, err := p.keyringStatus(ctx); err != nil {
		state.KeyringError = errPrivacy.Error()
	} else {
		view := ring.view(p.now().UTC())
		state.Keyring = &view
	}
	if lines, err := p.readRecordLines(); err == nil {
		state.Records = len(lines)
	}
	return state
}

// UpdateSettings 在持锁状态下读当前设置、应用变更、校验并落盘。
func (c *PrivacyConsole) UpdateSettings(mutate func(*PrivacySettings) error) (PrivacyState, error) {
	if _, err := c.service.updateSettings(mutate); err != nil {
		return PrivacyState{}, err
	}
	return c.Status(context.Background()), nil
}

// PreviewMask 返回遮罩后的文本与命中的范围。persist 为 true 时走手动加密：
// 映射写进本机加密存储，重启后、换一个标签页也能还原；false 时只试算，
// 不写映射也不写记录（试算出来的占位符解不回来）。
func (c *PrivacyConsole) PreviewMask(ctx context.Context, text string, persist bool) (string, []PrivacyPreviewSpan, error) {
	if persist {
		masked, spans, err := c.service.maskConsole(ctx, text)
		if err != nil {
			return "", nil, err
		}
		out := make([]PrivacyPreviewSpan, 0, len(spans))
		for _, span := range spans {
			out = append(out, PrivacyPreviewSpan{
				Kind: span.Kind, Placeholder: span.Placeholder, Original: span.Original,
				Head: privacyPlaceholderHead(span.Placeholder), Start: span.Start, End: span.End,
			})
		}
		return masked, out, nil
	}
	masked, spans, err := c.service.maskPreview(ctx, text)
	if err != nil {
		return "", nil, err
	}
	out := make([]PrivacyPreviewSpan, 0, len(spans))
	for _, span := range spans {
		out = append(out, PrivacyPreviewSpan{
			Kind: span.Kind, Placeholder: span.Placeholder, Original: span.Original,
			Head: privacyPlaceholderHead(span.Placeholder), Start: span.Start, End: span.End,
		})
	}
	return masked, out, nil
}

// PreviewUnmask 还原文本里的占位符并报告还原条数。
func (c *PrivacyConsole) PreviewUnmask(ctx context.Context, text string) (string, int) {
	return c.service.unmaskPreview(ctx, text, nil)
}

// RotateKey 立即轮换全局密钥；旧密钥保留，旧占位符仍可还原。
func (c *PrivacyConsole) RotateKey(ctx context.Context) (PrivacyState, error) {
	if _, err := c.service.rotateKey(ctx); err != nil {
		return PrivacyState{}, err
	}
	return c.Status(ctx), nil
}

// Records 返回最近的记录，新记录在前。
func (c *PrivacyConsole) Records(limit int) ([]PrivacyRecord, error) {
	records, err := c.service.records(limit)
	if err != nil {
		return nil, err
	}
	// 台账里没有原文；原文从本机加密会话映射按占位符查得。密钥环读不到时
	// lookupOriginals 返回 nil，此时只展示占位符，原文降级为「—」。
	originals := c.service.lookupOriginals(context.Background())
	out := make([]PrivacyRecord, 0, len(records))
	for _, record := range records {
		found := make(map[string]string, len(record.Placeholders))
		for _, head := range record.Placeholders {
			// 台账存的是占位符 body（6 位 base62），映射的 key 是完整 token。
			token := head
			if !privacyToken.MatchString(token) {
				token = privacyPrefix + head + privacySuffix
			}
			if original, ok := originals[token]; ok {
				found[head] = original
			}
		}
		out = append(out, PrivacyRecord{
			At: record.At, Agent: record.Agent, Session: record.Session,
			Server: record.Server, Tool: record.Tool, Kinds: record.Kinds,
			Placeholders: record.Placeholders, Originals: found, Total: record.Total,
		})
	}
	return out, nil
}

// ClearRecords 清空记录台账。
func (c *PrivacyConsole) ClearRecords() error {
	return c.service.clearRecords()
}

func (p *privacyService) settingsView(settings PrivacySettings) PrivacySettingsView {
	kinds := make(map[string]bool, len(settings.Kinds))
	for name, on := range settings.Kinds {
		kinds[name] = on
	}
	return PrivacySettingsView{
		Enabled:      settings.Enabled,
		Kinds:        settings.KindViews(),
		KindMap:      kinds,
		IgnoreTerms:  append([]string(nil), settings.IgnoreTerms...),
		Threshold:    settings.Threshold,
		ServerOptOut: cloneBoolMap(settings.ServerOptOut),
		ModelDir:     p.modelDir(settings),
	}
}

func (r privacyKeyStatus) view(now time.Time) PrivacyKeyringStatus {
	out := PrivacyKeyringStatus{
		CurrentID: r.CurrentID,
		CreatedAt: r.CreatedAt,
		ExpiresAt: r.ExpiresAt,
		DaysLeft:  int(r.ExpiresAt.Sub(now).Hours() / 24),
		Expired:   r.Expired,
		Retained:  r.Retained,
		MaxKeys:   r.MaxKeys,
		Lifetime:  r.Lifetime,
	}
	if out.DaysLeft < 0 {
		out.DaysLeft = 0
	}
	for _, key := range r.Keys {
		item := PrivacyKeyView{ID: key.ID, CreatedAt: key.CreatedAt, Current: key.Current}
		if !key.RetiredAt.IsZero() {
			retired := key.RetiredAt
			item.RetiredAt = &retired
		}
		if !key.ExpiresAt.IsZero() {
			expires := key.ExpiresAt
			item.ExpiresAt = &expires
		}
		out.Keys = append(out.Keys, item)
	}
	return out
}

func cloneBoolMap(input map[string]bool) map[string]bool {
	if len(input) == 0 {
		return map[string]bool{}
	}
	out := make(map[string]bool, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}
