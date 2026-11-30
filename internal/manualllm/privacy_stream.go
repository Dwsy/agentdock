package manualllm

import (
	"encoding/json"
	"strings"
)

// privacyStream holds only a possible partial marker. All other text can be
// sent immediately, including when a marker is split across llm_submit calls.
type privacyStream struct {
	turn       *privacyTurn
	kind       string
	pending    string
	jsonOutput bool
}

func (p *privacyTurn) restore(text string) string {
	return p.replaceTokens(text, false)
}

func (p *privacyTurn) replaceTokens(text string, escapeJSON bool) string {
	return privacyToken.ReplaceAllStringFunc(text, func(token string) string {
		original, ok := p.originals[token]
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

// restoreText restores placeholders in a plain string, no JSON escaping.
func restorePrivacyText(originals map[string]string, text string) string {
	return privacyToken.ReplaceAllStringFunc(text, func(token string) string {
		if original, ok := originals[token]; ok {
			return original
		}
		return token
	})
}

func (p *privacyTurn) restoreJSON(value any) any {
	switch v := value.(type) {
	case string:
		return p.restore(v)
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = p.restoreJSON(item)
		}
		return items
	case map[string]any:
		items := make(map[string]any, len(v))
		for key, item := range v {
			items[key] = p.restoreJSON(item)
		}
		return items
	default:
		return value
	}
}

// partialPrivacyToken reports whether text is the start of a marker that could
// still complete into one: either the legacy {{AD_PRIVATE_<32 hex>}} shape or
// the keyed {{AD_PRIVATE_<8 hex key id>_<32 hex>}} shape.
func partialPrivacyToken(text string) bool {
	if len(text) <= len(privacyPrefix) {
		return strings.HasPrefix(privacyPrefix, text)
	}
	if !strings.HasPrefix(text, privacyPrefix) {
		return false
	}
	// A complete marker is not partial.
	if privacyToken.MatchString(text) {
		return false
	}
	if len(text) > privacyTokenLen {
		return false
	}
	rest := text[len(privacyPrefix):]
	hexLen := func(b byte) bool { return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') }
	// Try the keyed shape first if the first block is 8 hex + '_'.
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == '_' && i == privacyKeyIDBytes*2 {
			tail := rest[i+1:]
			for j := 0; j < len(tail); j++ {
				if j < 32 {
					if !hexLen(tail[j]) {
						return false
					}
				} else if tail[j] != '}' {
					return false
				}
			}
			return true
		}
		if !hexLen(c) {
			return false
		}
	}
	return true
}

func (s *privacyStream) flush(w *LiveSSEWriter) {
	if s.pending != "" {
		w.Apply(Event{Type: s.kind, Text: s.pending})
		s.pending = ""
	}
}

func (s *privacyStream) apply(w *LiveSSEWriter, ev Event, tools map[string]ToolDef) (string, string) {
	if s.turn != nil {
		if ev.Type != s.kind {
			s.flush(w)
		}
		switch ev.Type {
		case "text", "thinking":
			s.kind = ev.Type
			text := ev.Text
			if text == "" {
				text = ev.Delta
			}
			text = s.pending + text
			s.pending = ""
			for i := max(0, len(text)-privacyTokenLen+1); i < len(text); i++ {
				if text[i] == '{' && partialPrivacyToken(text[i:]) {
					s.pending = text[i:]
					text = text[:i]
					break
				}
			}
			ev.Text, ev.Delta = s.turn.replaceTokens(text, s.jsonOutput && ev.Type == "text"), ""
		case "tool_call":
			ev.Input = s.turn.restore(ev.Input)
			if tools[ev.Name].Type == "function" {
				if args, ok := ev.Arguments.(string); ok {
					ev.Arguments = s.turn.replaceTokens(args, true)
				} else {
					ev.Arguments = s.turn.restoreJSON(ev.Arguments)
				}
			} else {
				ev.Arguments = s.turn.restoreJSON(ev.Arguments)
			}
		case "error":
			ev.Text = s.turn.restore(ev.Text)
			ev.Delta = s.turn.restore(ev.Delta)
			ev.Reason = s.turn.restore(ev.Reason)
			ev.Error = s.turn.restore(ev.Error)
		}
	}
	_, reason, errMsg := w.Apply(ev)
	return reason, errMsg
}
