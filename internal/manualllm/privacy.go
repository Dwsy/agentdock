package manualllm

import (
	"context"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/fs/processlock"
)

const (
	privacyLifetime  = 30 * 24 * time.Hour
	privacyPrefix    = "{{AD_PRIVATE_"
	privacySuffix    = "}}"
	privacyTokenBody = 6
	// 6 位 base62：数字 + 小写 + 大写，大小写敏感。占位符短到能直接读，
	// 恢复只靠本机加密映射，token 本身不带 key id。
	privacyBase62   = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	privacyTokenLen = len(privacyPrefix) + privacyTokenBody + len(privacySuffix)
)

var (
	errPrivacy   = errors.New("manual LLM privacy could not protect this request")
	errDisabled  = errors.New("privacy masking is disabled")
	privacyToken = regexp.MustCompile(`\{\{AD_PRIVATE_[0-9a-zA-Z]{6}\}\}`)
)

// PrivacyOptions enables local reversible masking for the manual responder
// bridge and outbound MCP tool calls.
type PrivacyOptions struct {
	StateDir string

	// ModelDir is the initial model directory; the console setting overrides it.
	ModelDir string

	// Enabled is the initial switch state used until the console writes
	// settings.json. It mirrors AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED.
	Enabled bool
}

type privacyService struct {
	dir      string
	detector privacyDetector
	now      func() time.Time
	ctx      context.Context
	cancel   context.CancelFunc

	// defaultEnabled seeds settings before the console writes them.
	defaultEnabled bool
	defaultModel   string

	settingsMu sync.Mutex

	// download 是控制台「下载模型」的进度与取消句柄。一个服务只有一次下载。
	download privacyDownload
}

type privacySession struct {
	// Key and CreatedAt are legacy per-session HMAC fields. They are kept so a
	// store written by an earlier build still decodes; the key is no longer
	// used, the global key ring is.
	Key       []byte            `json:"key,omitempty"`
	CreatedAt time.Time         `json:"created_at,omitempty"`
	Originals map[string]string `json:"originals"`
}

type privacyTurn struct {
	id        string
	originals map[string]string
}

func newPrivacyService(options PrivacyOptions) *privacyService {
	ctx, cancel := context.WithCancel(context.Background())
	p := &privacyService{
		dir:            options.StateDir,
		detector:       newPrivacyModel(options.ModelDir),
		now:            time.Now,
		ctx:            ctx,
		cancel:         cancel,
		defaultEnabled: options.Enabled,
		defaultModel:   options.ModelDir,
	}
	return p
}

func (p *privacyService) close() {
	p.cancel()
}

// maskingEnabled 报告控制台开关当前是否打开。它每次都读文件，所以控制台的
// 切换在下一次请求上立刻生效，不必重启。
func (p *privacyService) maskingEnabled() bool {
	return p.currentSettings().Enabled
}

func privacyDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// currentSettings returns the live settings. It reads the file on every call
// so the console, the manual LLM bridge and outbound MCP calls never disagree:
// masking is dominated by model inference, a small file read is free beside it.
func (p *privacyService) currentSettings() PrivacySettings {
	return p.loadSettings()
}

// updateSettings validates and persists a settings mutation.
func (p *privacyService) updateSettings(mutate func(*PrivacySettings) error) (PrivacySettings, error) {
	p.settingsMu.Lock()
	defer p.settingsMu.Unlock()
	next := p.currentSettings()
	if err := mutate(&next); err != nil {
		return next, err
	}
	next.normalize()
	if err := p.storeSettings(next); err != nil {
		return next, err
	}
	return next, nil
}

func (s PrivacySettings) clone() PrivacySettings {
	out := s
	out.Kinds = make(map[string]bool, len(s.Kinds))
	for key, value := range s.Kinds {
		out.Kinds[key] = value
	}
	out.ServerOptOut = make(map[string]bool, len(s.ServerOptOut))
	for key, value := range s.ServerOptOut {
		out.ServerOptOut[key] = value
	}
	out.IgnoreTerms = append([]string(nil), s.IgnoreTerms...)
	return out
}

func (p *privacyService) modelDir(settings PrivacySettings) string {
	if settings.ModelDir != "" {
		return settings.ModelDir
	}
	return p.defaultModel
}

func (p *privacyService) responsePath(response string) string {
	return filepath.Join(p.dir, "responses", privacyDigest(response))
}

func (p *privacyService) bindResponse(response, id string) error {
	return atomicfile.Write(p.responsePath(response), []byte(id), 0o600)
}

func readPrivacyIdentity(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if decoded, err := hex.DecodeString(string(data)); err != nil || len(decoded) != sha256.Size {
		return "", errPrivacy
	}
	return string(data), nil
}

func (p *privacyService) identity(ctx context.Context, in ResponsesInput) (string, error) {
	var id string
	if in.PreviousResponseID != "" {
		var err error
		id, err = readPrivacyIdentity(p.responsePath(in.PreviousResponseID))
		if err != nil && (!errors.Is(err, os.ErrNotExist) || in.ConversationKey == "") {
			return "", errPrivacy
		}
	}
	if in.ConversationKey == "" && id != "" {
		return id, nil
	}
	if in.ConversationKey != "" {
		path := filepath.Join(p.dir, "conversations", privacyDigest(in.ConversationKey))
		lock, err := processlock.Acquire(ctx, path+".lock")
		if err != nil {
			return "", err
		}
		defer lock.Release()
		linked, err := readPrivacyIdentity(path)
		if err == nil {
			if id != "" && linked != id {
				return "", errPrivacy
			}
			return linked, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if id == "" {
			id = newPrivacyIdentity()
		}
		return id, atomicfile.Write(path, []byte(id), 0o600)
	}
	return newPrivacyIdentity(), nil
}

func newPrivacyIdentity() string {
	var seed [32]byte
	_, _ = rand.Read(seed[:])
	return hex.EncodeToString(seed[:])
}

// mask pseudonymizes an inbound /v1/responses request. When the switch is off
// it returns no turn and leaves the input untouched.
func (p *privacyService) mask(ctx context.Context, in *ResponsesInput) (*privacyTurn, error) {
	settings := p.currentSettings()
	if !settings.Enabled {
		return nil, nil
	}
	if !filepath.IsAbs(p.dir) || p.ctx.Err() != nil {
		return nil, errPrivacy
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()

	id, err := p.identity(ctx, *in)
	if err != nil {
		return nil, err
	}
	fields := []*string{&in.Instructions}
	var finish []func() error
	for i := range in.Messages {
		msg := &in.Messages[i]
		if len(msg.Images) != 0 {
			return nil, fmt.Errorf("%w: image input is unsupported", errPrivacy)
		}
		if msg.Kind == "tool_call" && json.Valid([]byte(msg.Text)) {
			var value any
			if err := decodePrivacyJSON([]byte(msg.Text), &value); err != nil {
				return nil, err
			}
			fields = collectPrivacyJSON(fields, &value)
			finish = append(finish, func() error {
				encoded, err := json.Marshal(value)
				msg.Text = string(encoded)
				return err
			})
		} else {
			fields = append(fields, &msg.Text)
		}
	}
	for i := range in.Tools {
		tool := &in.Tools[i]
		fields = append(fields, &tool.Description)
		for _, raw := range []*json.RawMessage{&tool.Parameters, &tool.Format} {
			if len(*raw) == 0 {
				continue
			}
			var value any
			if err := decodePrivacyJSON(*raw, &value); err != nil {
				return nil, err
			}
			fields = collectPrivacyJSON(fields, &value)
			finish = append(finish, func() error {
				encoded, err := json.Marshal(value)
				*raw = encoded
				return err
			})
		}
	}
	fields = collectPrivacyJSON(fields, &in.TextFormat)
	finish = append(finish, func() error {
		data, err := json.Marshal(in.TextFormat)
		if err != nil {
			return err
		}
		return decodePrivacyJSON(data, &in.TextFormat)
	})
	originals, err := p.maskFields(ctx, settings, id, privacyRecordMeta{
		Agent: "manual-llm", Session: id,
	}, fields)
	if err != nil {
		return nil, err
	}
	for _, encode := range finish {
		if err := encode(); err != nil {
			return nil, err
		}
	}
	return &privacyTurn{id: id, originals: originals}, nil
}

// maskFields masks every string in fields in place, returning the session's
// complete placeholder→original mapping.
func (p *privacyService) maskFields(ctx context.Context, settings PrivacySettings, id string, meta privacyRecordMeta, fields []*string) (map[string]string, error) {
	originals, _, err := p.maskFieldsWithSpans(ctx, settings, id, meta, fields)
	return originals, err
}

// maskFieldsWithSpans is maskFields plus, for the first field, where each
// placeholder landed and what kind it stands for — what the console's manual
// encrypt shows. Other callers ignore the spans.
func (p *privacyService) maskFieldsWithSpans(ctx context.Context, settings PrivacySettings, id string, meta privacyRecordMeta, fields []*string) (map[string]string, []privacyPreviewSpan, error) {
	key, wrapping, err := p.activeKey(ctx)
	if err != nil {
		return nil, nil, err
	}
	detector := p.detectorFor(settings)
	texts := make([]string, len(fields))
	for i, field := range fields {
		// Existing markers are carried in replayed history. Blank them with
		// same-length spaces so recognition ignores them but offsets hold.
		texts[i] = privacyToken.ReplaceAllStringFunc(*field, func(token string) string {
			return strings.Repeat(" ", len(token))
		})
	}
	spans, err := detector.find(ctx, texts)
	if err != nil || len(spans) != len(fields) {
		return nil, nil, errPrivacy
	}
	statePath := filepath.Join(p.dir, "sessions", id+".json")
	lock, err := processlock.Acquire(ctx, statePath+".lock")
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()
	session, dirty, err := p.loadSession(statePath, wrapping)
	if err != nil {
		return nil, nil, err
	}
	known := make(map[string]string, len(session.Originals))
	for token, original := range session.Originals {
		known[original] = token
	}
	counts := map[string]int{}
	var heads []string
	var found []privacyPreviewSpan
	for i, field := range fields {
		var masked strings.Builder
		last := 0
		for _, span := range mergePrivacySpans(spans[i]) {
			if span.start < last || span.end <= span.start || span.end > len(*field) {
				return nil, nil, errPrivacy
			}
			original := (*field)[span.start:span.end]
			if privacyToken.MatchString(original) || original != texts[i][span.start:span.end] {
				return nil, nil, errPrivacy
			}
			if !settings.coversLabel(span.label) || settings.ignored(original) {
				continue
			}
			token, exists := known[original]
			if !exists {
				token = privacyTokenFor(key, original)
				if prior, exists := session.Originals[token]; exists && prior != original {
					return nil, nil, errPrivacy
				}
				session.Originals[token], known[original], dirty = original, token, true
				counts[privacyKindForLabel(span.label)]++
				if len(heads) < 8 {
					heads = append(heads, privacyPlaceholderHead(token))
				}
			}
			if i == 0 {
				found = append(found, privacyPreviewSpan{Kind: privacyKindForLabel(span.label), Placeholder: token, Original: original})
			}
			masked.WriteString((*field)[last:span.start])
			masked.WriteString(token)
			last = span.end
		}
		if last != 0 {
			masked.WriteString((*field)[last:])
			*field = masked.String()
		}
	}
	if dirty {
		data, err := json.Marshal(session)
		if err != nil {
			return nil, nil, err
		}
		if err := atomicfile.Write(statePath, wrapping.Seal(nil, nil, data, privacySessionAAD(statePath)), 0o600); err != nil {
			return nil, nil, err
		}
	}
	originals := make(map[string]string, len(session.Originals))
	for token, original := range session.Originals {
		originals[token] = original
	}
	if err := p.appendRecord(privacyRecord{
		At: p.now().UTC(), Agent: meta.Agent, Session: meta.Session,
		Server: meta.Server, Tool: meta.Tool, Kinds: counts, Placeholders: heads,
	}); err != nil {
		return nil, nil, err
	}
	return originals, found, nil
}

// detectorFor returns the detector for the settings: the local model, configured
// with the model directory and confidence threshold, layered over Magpie's rules.
// A changed directory reuses the same privacyModel so its loaded model can be
// dropped and reloaded lazily.
//
// The rules come first because they cannot fail: with the model missing or still
// loading, a phone number or an email is still masked, and the model's finds are
// added on top. Tests that inject a fixture detector bypass the rules on purpose
// (they assert exact spans), so the layering is skipped there.
func (p *privacyService) detectorFor(settings PrivacySettings) privacyDetector {
	model, ok := p.detector.(*privacyModel)
	if !ok {
		return p.detector
	}
	dir := p.modelDir(settings)
	model.configure(dir, settings.Threshold)
	return layeredDetector{model: model}
}

// privacyTokenFor mints a short placeholder bound to one key of the global ring.
// Six base62 characters come from the HMAC digest, so the same original under
// the same key always produces the same token. Restoration uses the encrypted
// session mapping, not the token itself, so no key id is embedded here.
func privacyTokenFor(key privacyKey, original string) string {
	mac := hmac.New(sha256.New, key.Key)
	_, _ = mac.Write([]byte(original))
	sum := mac.Sum(nil)
	var body [privacyTokenBody]byte
	for i := range body {
		body[i] = privacyBase62[int(sum[i])%len(privacyBase62)]
	}
	return privacyPrefix + string(body[:]) + privacySuffix
}

func (p *privacyService) loadSession(path string, wrapping cipher.AEAD) (privacySession, bool, error) {
	var session privacySession
	data, err := os.ReadFile(path)
	if err == nil {
		plaintext, err := wrapping.Open(nil, nil, data, privacySessionAAD(path))
		if err != nil || json.Unmarshal(plaintext, &session) != nil || session.Originals == nil {
			return privacySession{}, false, errPrivacy
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return privacySession{}, false, err
	} else {
		session.Originals = make(map[string]string)
	}
	// The per-session HMAC key of an older store is retired: mappings stay,
	// the key does not.
	if len(session.Key) > 0 || !session.CreatedAt.IsZero() {
		session.Key, session.CreatedAt = nil, time.Time{}
		return session, true, nil
	}
	return session, false, nil
}

// rotateKey forces a rotation of the one global key, keeping the old one so
// placeholders it minted still restore.
func (p *privacyService) rotateKey(ctx context.Context) (privacyKey, error) {
	wrapping, err := p.masterCipher(ctx)
	if err != nil {
		return privacyKey{}, err
	}
	lock, err := processlock.Acquire(ctx, p.keyringPath()+".lock")
	if err != nil {
		return privacyKey{}, err
	}
	defer lock.Release()
	ring, err := p.readKeyring(ctx, wrapping)
	if err != nil {
		return privacyKey{}, err
	}
	now := p.now().UTC()
	current, ok := ring.find(ring.CurrentID)
	if !ok {
		return privacyKey{}, errPrivacy
	}
	for i := range ring.Keys {
		if ring.Keys[i].ID == current.ID && ring.Keys[i].RetiredAt.IsZero() {
			ring.Keys[i].RetiredAt = now
		}
	}
	replacement, err := newPrivacyKey(now)
	if err != nil {
		return privacyKey{}, err
	}
	ring.Keys = append(ring.Keys, replacement)
	ring.CurrentID = replacement.ID
	ring.trim()
	if err := p.saveKeyring(wrapping, ring); err != nil {
		return privacyKey{}, err
	}
	return replacement, nil
}

// keyringStatus describes the global key for the console, without key bytes.
func (p *privacyService) keyringStatus(ctx context.Context) (privacyKeyStatus, error) {
	ring, _, err := p.loadPrivacyKeyring(ctx)
	if err != nil {
		return privacyKeyStatus{}, err
	}
	now := p.now().UTC()
	current, ok := ring.find(ring.CurrentID)
	if !ok {
		return privacyKeyStatus{}, errPrivacy
	}
	status := privacyKeyStatus{
		CurrentID: current.ID,
		CreatedAt: current.CreatedAt,
		ExpiresAt: current.CreatedAt.Add(privacyLifetime),
		Retained:  len(ring.Keys),
		MaxKeys:   privacyMaxKeys,
		Lifetime:  privacyLifetime.String(),
	}
	for _, key := range ring.Keys {
		item := privacyKeyView{ID: key.ID, CreatedAt: key.CreatedAt, Current: key.ID == current.ID}
		if !key.RetiredAt.IsZero() {
			item.RetiredAt = key.RetiredAt
		} else {
			item.ExpiresAt = key.CreatedAt.Add(privacyLifetime)
		}
		status.Keys = append(status.Keys, item)
	}
	if !now.Before(status.ExpiresAt) {
		status.Expired = true
	}
	return status, nil
}

// restoreTokens replaces known placeholders in text with their originals.
func (p *privacyService) restoreTokens(originals map[string]string, text string, escapeJSON bool) string {
	return privacyToken.ReplaceAllStringFunc(text, func(token string) string {
		original, ok := originals[token]
		if !ok {
			return token
		}
		if escapeJSON {
			encoded, _ := json.Marshal(original)
			return string(encoded[1 : len(encoded)-1])
		}
		return original
	})
}

// maskPreview masks an ad-hoc text without storing a mapping, for the console
// "try it" tool. It reports spans so the UI can show what changed.
func (p *privacyService) maskPreview(ctx context.Context, text string) (string, []privacyPreviewSpan, error) {
	settings := p.currentSettings()
	if !settings.Enabled {
		return text, nil, nil
	}
	detector := p.detectorFor(settings)
	spans, err := detector.find(ctx, []string{text})
	if err != nil || len(spans) != 1 {
		return "", nil, errPrivacy
	}
	// 试算用一次性密钥：占位符看起来一样，但不落任何映射，事后也解不回来。
	// 只有控制台勾选「保存映射」（maskConsole）才会写进本机加密存储。
	seed := make([]byte, 16)
	if _, err := rand.Read(seed); err != nil {
		return "", nil, err
	}
	key := privacyKey{ID: hex.EncodeToString(seed[:4]), Key: seed}
	var out strings.Builder
	var preview []privacyPreviewSpan
	last := 0
	for _, span := range mergePrivacySpans(spans[0]) {
		if span.start < last || span.end <= span.start || span.end > len(text) {
			return "", nil, errPrivacy
		}
		original := text[span.start:span.end]
		if !settings.coversLabel(span.label) || settings.ignored(original) {
			continue
		}
		token := privacyTokenFor(key, original)
		out.WriteString(text[last:span.start])
		out.WriteString(token)
		preview = append(preview, privacyPreviewSpan{
			Kind: privacyKindForLabel(span.label), Placeholder: token, Original: original,
			Start: span.start, End: span.end,
		})
		last = span.end
	}
	out.WriteString(text[last:])
	return out.String(), preview, nil
}

// maskConsole is the console's manual encrypt: it masks text through the same
// session store the bridge and outbound calls use, so the placeholders it
// returns can be restored later — after a restart too, and from another
// browser tab. It reports the spans so the UI can show what changed.
func (p *privacyService) maskConsole(ctx context.Context, text string) (string, []privacyPreviewSpan, error) {
	settings := p.currentSettings()
	if !settings.Enabled {
		return text, nil, nil
	}
	field := text
	_, spans, err := p.maskFieldsWithSpans(ctx, settings, privacyConsoleSession, privacyRecordMeta{
		Agent: "console", Session: privacyConsoleSession,
	}, []*string{&field})
	if err != nil {
		return "", nil, err
	}
	return field, spans, nil
}

// privacyConsoleSession names the local manual-encrypt session: one shared
// store so a text encrypted in one tab can be decrypted in another.
const privacyConsoleSession = "console-manual"

// unmaskPreview restores placeholders in text using the given mapping (from a
// mask preview) and reports how many were restored. When the caller supplies
// no mapping it is rebuilt from stored sessions, which is the only way an
// earlier preview can be undone after a restart.
func (p *privacyService) unmaskPreview(ctx context.Context, text string, mapping map[string]string) (string, int) {
	originals := mapping
	if len(originals) == 0 {
		originals = p.lookupOriginals(ctx)
	}
	restored := 0
	out := privacyToken.ReplaceAllStringFunc(text, func(token string) string {
		original, ok := originals[token]
		if !ok {
			return token
		}
		restored++
		return original
	})
	return out, restored
}

func mergePrivacySpans(spans []privacySpan) []privacySpan {
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	out := spans[:0]
	for _, span := range spans {
		if len(out) > 0 && span.start < out[len(out)-1].end {
			out[len(out)-1].end = max(out[len(out)-1].end, span.end)
		} else {
			out = append(out, span)
		}
	}
	return out
}

func decodePrivacyJSON(data []byte, target *any) error {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	return dec.Decode(target)
}

func collectPrivacyJSON(fields []*string, value *any) []*string {
	switch v := (*value).(type) {
	case string:
		*value = &v
		return append(fields, &v)
	case []any:
		for i := range v {
			fields = collectPrivacyJSON(fields, &v[i])
		}
	case map[string]any:
		for k, item := range v {
			fields = collectPrivacyJSON(fields, &item)
			v[k] = item
		}
	}
	return fields
}

func privacyKindForLabel(label string) string {
	if label == "" {
		return "OTHER"
	}
	return normalizePrivacyLabel(label)
}

func privacyPlaceholderHead(token string) string {
	return strings.TrimSuffix(strings.TrimPrefix(token, privacyPrefix), privacySuffix)
}
