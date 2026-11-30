package redact

import (
	"sort"
	"strings"
)

// Find returns what the rules and, when o.Model is set, the local model find in
// s: the spans that would be masked, in the order they would be masked, without
// making or keeping a placeholder.
//
// This is the seam AgentDock's privacy layer uses: it needs the spans to mint
// its own global-key placeholders and to honour its own console settings, but it
// wants Magpie's rule coverage (an email, a phone number, a card number, a key)
// beside the model's — the model alone misses bare numbers, and Magpie itself
// has always masked with both.
//
// A model that panics panics here too: the caller decides whether that holds a
// request back. Options.Words are matched as Magpie's own are, and Actions,
// Warn and Block are not applied: the caller does that on the spans it keeps.
func Find(s string, o Options) []Found {
	if len(s) < 3 {
		return nil
	}
	o.sent = true
	var found []span
	for _, w := range o.Words {
		if w = strings.TrimSpace(w); len(w) < 2 {
			continue
		}
		for i := 0; i <= len(s); {
			j := strings.Index(s[i:], w)
			if j < 0 {
				break
			}
			a, b := i+j, i+j+len(w)
			if o.WordsWhole && !wholeWord(s, a, b) {
				i = a + 1
				continue
			}
			found = append(found, span{a, b, "TERM", ByWord, 0, false})
			i = max(b, a+1)
		}
	}
	found = append(found, ruleSpans(s, o)...)
	found = append(found, modelSpans(s, o)...)
	found = noNumbers(s, noIDs(s, found))
	// The same rule Magpie applies before writing: the first to start wins, and
	// of two at the same start the longer one; equal ones keep the order found,
	// so a rule's kind is preferred over the model's for the same value.
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}
		return found[i].end > found[j].end
	})
	out := make([]Found, 0, len(found))
	next := 0
	for _, f := range found {
		if f.start < next {
			continue
		}
		if f.start < 0 || f.end <= f.start || f.end > len(s) {
			continue
		}
		next = f.end
		out = append(out, Found{Start: f.start, End: f.end, Label: f.kind, Score: f.score})
	}
	return out
}
