package manualllm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/pii/guard"
)

// Privacy settings mirror Magpie's Settings › Privacy surface as closely as
// AgentDock's own configuration allows: one switch, the kinds of personal data
// to look for, a never-mask allowlist, a confidence threshold, per-MCP-server
// opt-out and the local model directory. AgentDock keeps its own file; nothing
// is imported from Magpie.
const (
	privacySettingsName    = "settings.json"
	privacySettingsVersion = 1
	privacyMaxIgnoreTerms  = 200
	privacyMaxIgnoreLen    = 256
	privacyDefaultScore    = guard.MinScore
)

// PrivacyKind is one switchable kind of value the local model can find.
type PrivacyKind struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Group   string   `json:"group"`
	Labels  []string `json:"-"`
	Default bool     `json:"default"`
}

// privacyKindCatalog is the console's list of kinds, grouped the way Magpie
// groups them: personal data first, secrets last.
var privacyKindCatalog = []PrivacyKind{
	{Name: "EMAIL", Label: "邮箱", Group: "personal", Labels: []string{"EMAIL"}, Default: true},
	{Name: "PHONE", Label: "手机号", Group: "personal", Labels: []string{"PHONE"}, Default: true},
	{Name: "ACCOUNT", Label: "证件与账号编号", Group: "personal", Labels: []string{"ACCOUNT"}, Default: true},
	{Name: "PAYMENT_CARD", Label: "银行卡号", Group: "personal", Labels: []string{"PAYMENT_CARD"}, Default: true},
	{Name: "PERSON", Label: "姓名", Group: "personal", Labels: []string{"PERSON", "NAME"}, Default: true},
	{Name: "ADDRESS", Label: "住址", Group: "personal", Labels: []string{"ADDRESS"}, Default: true},
	// Magpie leaves URLs and dates alone by default: a date is usually a log's
	// or a version's, a URL the agent's own. Same default here.
	{Name: "IP_ADDRESS", Label: "IP 地址", Group: "personal", Labels: []string{"IP_ADDRESS"}, Default: false},
	{Name: "URL", Label: "网址", Group: "personal", Labels: []string{"URL"}, Default: false},
	{Name: "DATE", Label: "日期", Group: "personal", Labels: []string{"DATE"}, Default: false},
	{Name: "SECRET", Label: "密钥与密码", Group: "secret", Labels: []string{"SECRET", "COMMON_SECRET"}, Default: true},
}

// PrivacySettings is the persisted console configuration.
type PrivacySettings struct {
	Version      int             `json:"version"`
	Enabled      bool            `json:"enabled"`
	Kinds        map[string]bool `json:"redactKinds"`
	IgnoreTerms  []string        `json:"redactWords"`
	Threshold    float64         `json:"redactModelScore"`
	ServerOptOut map[string]bool `json:"redactServers"`
	ModelDir     string          `json:"redactModelDir,omitempty"`
}

// PrivacyKindsView is the console-facing catalog entry, one per kind.
type PrivacyKindsView struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Group   string `json:"group"`
	Enabled bool   `json:"enabled"`
}

func defaultPrivacySettings(enabled bool) PrivacySettings {
	kinds := make(map[string]bool, len(privacyKindCatalog))
	for _, kind := range privacyKindCatalog {
		kinds[kind.Name] = kind.Default
	}
	return PrivacySettings{
		Version:      privacySettingsVersion,
		Enabled:      enabled,
		Kinds:        kinds,
		Threshold:    privacyDefaultScore,
		ServerOptOut: map[string]bool{},
	}
}

// KindNames lists the switchable kinds, in catalog order.
func KindNames() []string {
	out := make([]string, 0, len(privacyKindCatalog))
	for _, kind := range privacyKindCatalog {
		out = append(out, kind.Name)
	}
	return out
}

// KindViews reports every kind with its current on/off state.
func (s PrivacySettings) KindViews() []PrivacyKindsView {
	out := make([]PrivacyKindsView, 0, len(privacyKindCatalog))
	for _, kind := range privacyKindCatalog {
		out = append(out, PrivacyKindsView{
			Name: kind.Name, Label: kind.Label, Group: kind.Group,
			Enabled: s.kindEnabled(kind.Name),
		})
	}
	return out
}

// kindEnabled reports whether a kind is on. An unset key falls back to the
// catalog default so a settings file written by an older build keeps working.
func (s PrivacySettings) kindEnabled(name string) bool {
	if value, ok := s.Kinds[name]; ok {
		return value
	}
	for _, kind := range privacyKindCatalog {
		if kind.Name == name {
			return kind.Default
		}
	}
	return false
}

// privacyLabelKinds folds a detector label into the console's category names.
// The two detectors speak different dialects: the model emits AstrLink Guard
// BIO tags (PRIVATE_PERSON, COMMON_SECRET) and the rule layer emits Magpie rule
// kinds (ID_CARD, API_KEY). Neither matches the console's 10 categories, so
// without this map a switch shown as "on" would let the detector find a value
// and then silently not mask it. Both coversLabel and privacyKindForLabel go
// through here so the switch, the record ledger and the preview agree.
var privacyLabelKinds = map[string]string{
	// model layer: AstrLink Guard BIO tags, uppercased by privacyModel.find
	"PRIVATE_PERSON":  "PERSON",
	"PRIVATE_ADDRESS": "ADDRESS",
	"PRIVATE_DATE":    "DATE",
	"COMMON_SECRET":   "SECRET",

	// rule layer: Magpie rule kinds from internal/redact
	"NAME":           "PERSON",
	"ID_CARD":        "ACCOUNT",
	"PASSPORT":       "ACCOUNT",
	"SSN":            "ACCOUNT",
	"IBAN":           "ACCOUNT",
	"SERIAL":         "ACCOUNT",
	"USERNAME":       "ACCOUNT",
	"BANK_CARD":      "PAYMENT_CARD",
	"BIRTHDAY":       "DATE",
	"IP":             "IP_ADDRESS",
	"MAC":            "IP_ADDRESS",
	"HOSTNAME":       "IP_ADDRESS",
	"BUCKET":         "IP_ADDRESS",
	"API_KEY":        "SECRET",
	"PASSWORD":       "SECRET",
	"TOKEN":          "SECRET",
	"PRIVATE_KEY":    "SECRET",
	"SEED_PHRASE":    "SECRET",
	"WIF_KEY":        "SECRET",
	"WALLET_KEY":     "SECRET",
	"AGE_KEY":        "SECRET",
	"APTOS_KEY":      "SECRET",
	"NEAR_KEY":       "SECRET",
	"NOSTR_KEY":      "SECRET",
	"SOLANA_KEY":     "SECRET",
	"SOLANA_KEYPAIR": "SECRET",
	"STELLAR_KEY":    "SECRET",
	"SUI_KEY":        "SECRET",
	"ZCASH_KEY":      "SECRET",
}

// normalizePrivacyLabel returns the console category for a detector label,
// uppercasing it first. A label with no mapping keeps its own name so no
// finding is hidden.
func normalizePrivacyLabel(label string) string {
	upper := strings.ToUpper(label)
	if kind, ok := privacyLabelKinds[upper]; ok {
		return kind
	}
	return upper
}

// coversLabel reports whether the detector label belongs to an enabled kind.
// An empty label is a value the detection fixture or a caller asserted as
// private; those are always masked.
func (s PrivacySettings) coversLabel(label string) bool {
	if label == "" {
		return true
	}
	category := normalizePrivacyLabel(label)
	for _, kind := range privacyKindCatalog {
		if !s.kindEnabled(kind.Name) {
			continue
		}
		if category == kind.Name || slices.Contains(kind.Labels, label) {
			return true
		}
	}
	return false
}

// ignored reports whether a value is on the never-mask allowlist. A value is
// ignored only when the whole found span matches, like Magpie's 从不脱敏.
func (s PrivacySettings) ignored(value string) bool {
	for _, term := range s.IgnoreTerms {
		if strings.EqualFold(term, value) {
			return true
		}
	}
	return false
}

func (p *privacyService) settingsPath() string {
	return filepath.Join(p.dir, privacySettingsName)
}

// loadSettings reads the console configuration. A missing or unreadable file
// falls back to defaults rather than failing the request: the enabled switch
// itself is honest (off by default), and masking never sends raw text when it
// is on.
func (p *privacyService) loadSettings() PrivacySettings {
	settings := defaultPrivacySettings(p.defaultEnabled)
	data, err := os.ReadFile(p.settingsPath())
	if err != nil {
		return settings
	}
	var stored PrivacySettings
	if err := json.Unmarshal(data, &stored); err != nil {
		return settings
	}
	if stored.Version != 0 && stored.Version != privacySettingsVersion {
		return settings
	}
	settings.Enabled = stored.Enabled
	if stored.Kinds != nil {
		for name, on := range stored.Kinds {
			if slices.Contains(KindNames(), name) {
				settings.Kinds[name] = on
			}
		}
	}
	if len(stored.IgnoreTerms) > 0 {
		settings.IgnoreTerms = sanitizeIgnoreTerms(stored.IgnoreTerms)
	}
	if stored.Threshold >= guard.Floor && stored.Threshold <= 1 {
		settings.Threshold = stored.Threshold
	}
	if len(stored.ServerOptOut) > 0 {
		settings.ServerOptOut = make(map[string]bool, len(stored.ServerOptOut))
		for name, off := range stored.ServerOptOut {
			if name = strings.TrimSpace(name); name != "" && off {
				settings.ServerOptOut[name] = true
			}
		}
	}
	settings.ModelDir = strings.TrimSpace(stored.ModelDir)
	return settings
}

// storeSettings validates and persists a settings document atomically.
func (p *privacyService) storeSettings(settings PrivacySettings) error {
	if err := settings.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(p.settingsPath(), append(data, '\n'), 0o600)
}

func (s *PrivacySettings) normalize() {
	s.Version = privacySettingsVersion
	if s.Kinds == nil {
		s.Kinds = map[string]bool{}
	}
	for _, name := range KindNames() {
		if _, ok := s.Kinds[name]; !ok {
			s.Kinds[name] = defaultPrivacySettings(false).Kinds[name]
		}
	}
	s.IgnoreTerms = sanitizeIgnoreTerms(s.IgnoreTerms)
	if s.Threshold == 0 {
		s.Threshold = privacyDefaultScore
	}
	if s.ServerOptOut == nil {
		s.ServerOptOut = map[string]bool{}
	}
	s.ModelDir = strings.TrimSpace(s.ModelDir)
}

func (s PrivacySettings) validate() error {
	for name := range s.Kinds {
		if !slices.Contains(KindNames(), name) {
			return fmt.Errorf("unknown privacy kind %q", name)
		}
	}
	if s.Threshold < guard.Floor || s.Threshold > 1 {
		return fmt.Errorf("threshold must be between %.1f and 1", guard.Floor)
	}
	if len(s.IgnoreTerms) > privacyMaxIgnoreTerms {
		return fmt.Errorf("at most %d never-mask terms are allowed", privacyMaxIgnoreTerms)
	}
	for _, term := range s.IgnoreTerms {
		if term == "" {
			return errors.New("a never-mask term must not be empty")
		}
		if len(term) > privacyMaxIgnoreLen {
			return fmt.Errorf("a never-mask term is at most %d characters", privacyMaxIgnoreLen)
		}
	}
	if s.ModelDir != "" && !filepath.IsAbs(s.ModelDir) {
		return errors.New("the privacy model directory must be absolute")
	}
	for name := range s.ServerOptOut {
		if name == "" || len(name) > 64 {
			return errors.New("an MCP server name must be 1–64 characters")
		}
	}
	return nil
}

// sanitizeIgnoreTerms trims, drops blanks, de-duplicates case-insensitively and
// caps the list, mirroring Magpie's allowlist handling.
func sanitizeIgnoreTerms(terms []string) []string {
	var out []string
	seen := make(map[string]bool, len(terms))
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" || seen[strings.ToLower(term)] {
			continue
		}
		if len(term) > privacyMaxIgnoreLen {
			continue
		}
		seen[strings.ToLower(term)] = true
		out = append(out, term)
		if len(out) == privacyMaxIgnoreTerms {
			break
		}
	}
	return out
}
