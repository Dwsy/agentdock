//go:build !darwin && !linux

package command

import (
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/tool/command/session"
)

func applyHostBashProfile(_ config.Config, shell session.ShellSpec, env []string, _ map[string]string) (session.ShellSpec, []string) {
	return shell, env
}
