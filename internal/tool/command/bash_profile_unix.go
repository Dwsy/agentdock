//go:build darwin || linux

package command

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/tool/command/session"
)

func applyHostBashProfile(cfg config.Config, shell session.ShellSpec, env []string, overrides map[string]string) (session.ShellSpec, []string) {
	if shell.Path != "" && filepath.Base(shell.Path) != "bash" {
		return shell, env
	}
	// Do not change the contract of callers that explicitly chose different shell flags.
	if len(shell.Args) != 0 && (len(shell.Args) != 1 || shell.Args[0] != "-c") {
		return shell, env
	}
	if _, explicit := overrides["PATH"]; !explicit && cfg.CommandEnvFromEnv["PATH"] == "" {
		if home, err := os.UserHomeDir(); err == nil {
			env = appendAndroidPlatformTools(env, home)
		}
	}
	// Never discover or source a shell file from the working directory or request env.
	if cfg.BashProfile != "" {
		path := "'" + strings.ReplaceAll(cfg.BashProfile, "'", "'\\''") + "'"
		shell.Startup = "if [ ! -f " + path + " ] || [ ! -r " + path + " ]; then printf '%s\\n' 'AgentDock: configured Bash profile is not a readable file' >&2; exit 78; fi; . " + path + " || exit $?"
	}
	return shell, env
}

func appendAndroidPlatformTools(env []string, home string) []string {
	if !filepath.IsAbs(home) {
		return env
	}
	for _, root := range []string{filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk")} {
		dir := filepath.Join(root, "platform-tools")
		info, err := os.Stat(filepath.Join(dir, "adb"))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		for i, entry := range env {
			if path, ok := strings.CutPrefix(entry, "PATH="); ok {
				for _, existing := range filepath.SplitList(path) {
					if existing == dir {
						return env
					}
				}
				if path == "" {
					env[i] = "PATH=" + dir
				} else {
					env[i] = entry + string(os.PathListSeparator) + dir
				}
				return env
			}
		}
		return append(env, "PATH="+dir)
	}
	return env
}
