package rtk

import (
	"path/filepath"
	"testing"
)

func TestNormalizeReadLevel(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "none", want: ReadLevelNone},
		{input: "MINIMAL", want: ReadLevelMinimal},
		{input: "  aggressive  ", want: ReadLevelAggressive},
		{input: "", want: DefaultReadLevel},
		{input: "unknown", want: DefaultReadLevel},
	}
	for _, test := range tests {
		if got := NormalizeReadLevel(test.input); got != test.want {
			t.Fatalf("NormalizeReadLevel(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestDBPath(t *testing.T) {
	if got := DBPath(""); got != "" {
		t.Fatalf("DBPath(\"\") = %q, want empty", got)
	}
	got := DBPath("/tmp/agentdock")
	want := filepath.Join("/tmp/agentdock", "rtk-tracking.db")
	if got != want {
		t.Fatalf("DBPath = %q, want %q", got, want)
	}
}

func TestPrefixFollowsBinaryAvailability(t *testing.T) {
	prefix := Prefix()
	binary := Binary()
	if binary == "" {
		if prefix != "" {
			t.Fatalf("Prefix = %q while rtk binary is unavailable", prefix)
		}
		return
	}
	if prefix != binary+" " {
		t.Fatalf("Prefix = %q, want %q", prefix, binary+" ")
	}
}
