//go:build linux

package file

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWSLSearchHelperOmitsEmptyContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("needle\n\nlast"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		query   string
		context int
		want    []map[string]any
	}{
		{"needle", 0, []map[string]any{{}}},
		{"needle", 1, []map[string]any{{"after": []any{""}}}},
		{"last", 1, []map[string]any{{"before": []any{""}}}},
		{"absent", 1, []map[string]any{}},
	} {
		res := runWSLFileHelperForTest(t, map[string]any{
			"action": "search_text", "path": path, "query": tt.query, "context_lines": tt.context,
		})
		requireWSLHelperOK(t, res)
		matches, ok := res["matches"].([]any)
		if !ok || len(matches) != len(tt.want) {
			t.Fatalf("query %q matches=%#v, want %d", tt.query, res["matches"], len(tt.want))
		}
		for i, raw := range matches {
			match := raw.(map[string]any)
			got := map[string]any{}
			for _, key := range []string{"before", "after"} {
				if value, found := match[key]; found {
					got[key] = value
				}
			}
			if !reflect.DeepEqual(got, tt.want[i]) {
				t.Fatalf("query %q match %d context = %#v, want %#v", tt.query, i, got, tt.want[i])
			}
		}
	}
}
