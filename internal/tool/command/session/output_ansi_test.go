package session

import (
	"io"
	"testing"
)

func TestSessionOutputWriterStripsANSIAcrossSnapshots(t *testing.T) {
	s := &Session{}
	stdout := &sessionOutputWriter{session: s}
	stderr := &sessionOutputWriter{session: s, stderr: true}
	write := func(w io.Writer, text string) {
		t.Helper()
		if n, err := io.WriteString(w, text); n != len(text) || err != nil {
			t.Fatalf("write %q = %d, %v", text, n, err)
		}
	}

	const first = "plain\n\x1b[38;2;"
	const second = "255;0;0m中文🙂\x1b[0m\t\x1b[2K\r\x1b]0;title\a\x1b]8;;https://example.test\x1b\\link\x1b]8;;\x1b\\\x1bPignore\x1b\\\x1b(B!\x1b["
	const errText = "\x1b[31mwarning\x1b[0m\n"
	write(stdout, first)
	write(stderr, errText)
	initial := s.Snapshot("running", 1024)
	if initial.Stdout != "plain\n" || initial.Stderr != "warning\n" {
		t.Fatalf("initial output = %q, %q", initial.Stdout, initial.Stderr)
	}

	for i := 0; i < len(second); i++ {
		write(stdout, second[i:i+1])
	}
	result := s.Snapshot("exited", 1024)
	const want = "中文🙂\t\rlink!"
	if result.Stdout != want || result.StdoutFull != want || result.Stderr != "" {
		t.Fatalf("final output = %q, full %q, stderr %q", result.Stdout, result.StdoutFull, result.Stderr)
	}
	if result.StdoutOutputBytes != len(want) || result.StdoutTotalBytes != len(first)+len(second) || result.StderrTotalBytes != len(errText) {
		t.Fatalf("output bytes = %d, total stdout = %d, total stderr = %d", result.StdoutOutputBytes, result.StdoutTotalBytes, result.StderrTotalBytes)
	}
}
