//go:build darwin || linux

package command

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostBashProfileLoadsOnlyForUnboundBash(t *testing.T) {
	svc, cfg := newCommandTestService(t)
	path := filepath.Join(t.TempDir(), "profile with 'quotes'.sh")
	if err := os.WriteFile(path, []byte("export AD_PROFILE_TEST=loaded\nset -o pipefail\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.BashProfile = path
	svc.resolveSkill = func(context.Context, string) (SkillLease, error) {
		return SkillLease{Name: "test", Root: cfg.AgentDockDefaultDir}, nil
	}
	for _, tt := range []struct {
		name, shell, skill, want string
	}{
		{"default Bash", "", "", "loaded:1"},
		{"explicit Bash", "/bin/bash", "", "loaded:1"},
		{"skill Bash", "/bin/bash", "test", "unset:0"},
		{"other shell", "/bin/sh", "", "unset:0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg.CommandShell = tt.shell
			got, err := svc.Exec(context.Background(), ExecRequest{
				Cmd: `false | true; printf '%s:%s' "${AD_PROFILE_TEST:-unset}" "$?"`, SkillRef: tt.skill, ExecutionMode: "sync",
			})
			if err != nil || got["stdout"] != tt.want {
				t.Fatalf("result = %#v; error = %v; want stdout %q", got, err, tt.want)
			}
		})
	}
	cfg.CommandShell = "/bin/bash"
	cfg.BashProfile = filepath.Join(t.TempDir(), "missing.sh")
	got, err := svc.Exec(context.Background(), ExecRequest{Cmd: "echo unexpected", ExecutionMode: "sync"})
	if err != nil || got["stdout"] != "" || !strings.Contains(got["stderr"].(string), "not a readable file") {
		t.Fatalf("missing profile must fail before user command: %#v, %v", got, err)
	}
}

func TestHostBashProfileFindsADBWithoutReplacingExplicitPATH(t *testing.T) {
	svc, _ := newCommandTestService(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	// 宿主 PATH 里可能已含真实的 Android SDK platform-tools（本机装了 adb），它会抢在
	// AgentDock 按 $HOME 追加的目录之前命中。剔除后测试只验证追加逻辑本身。
	kept := make([]string, 0, 8)
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if strings.HasSuffix(entry, filepath.Join("Android", "sdk", "platform-tools")) {
			continue
		}
		kept = append(kept, entry)
	}
	if len(kept) == 0 {
		kept = []string{"/usr/bin", "/bin"}
	}
	t.Setenv("PATH", strings.Join(kept, ":"))
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("exit 91\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Library", "Android", "sdk", "platform-tools")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte("#!/bin/sh\nprintf 'sdk-adb'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Exec(context.Background(), ExecRequest{Cmd: `adb`, ExecutionMode: "sync"})
	if err != nil || got["stdout"] != "sdk-adb" {
		t.Fatalf("default PATH should find SDK adb: %#v, %v", got, err)
	}
	got, err = svc.Exec(context.Background(), ExecRequest{Cmd: `printf '%s' "$PATH"`, ExecutionMode: "sync", Env: map[string]string{"PATH": "/usr/bin:/bin"}})
	if err != nil || got["stdout"] != "/usr/bin:/bin" {
		t.Fatalf("explicit PATH should be unchanged: %#v, %v", got, err)
	}
}
