// Package rtk 统一封装 rtk 的定位与调用。
//
// rtk 是一个 CLI 代理压缩器：把命令或文件的原始输出压成更省 token 的形式。
// 这里集中管理「找二进制」「拼跟踪库路径」「做 read 过滤」三件事，
// 让 exec_command 的命令重写与 read_file 的内容过滤共用同一套规则。
package rtk

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// read 过滤档位，与 rtk read --level 的取值保持一致。
const (
	// ReadLevelNone 原样透传，不做任何过滤。
	ReadLevelNone = "none"
	// ReadLevelMinimal 去掉注释类噪音，保留代码结构与函数体。
	ReadLevelMinimal = "minimal"
	// ReadLevelAggressive 只保留签名骨架，函数体被折叠成占位注释。
	ReadLevelAggressive = "aggressive"
)

// DefaultReadLevel 是 read 过滤的默认档位：拿到可观的节省，又不丢函数体。
const DefaultReadLevel = ReadLevelMinimal

// readFilterTimeout 限制单次 rtk read 的耗时，避免工具调用被拖死。
const readFilterTimeout = 15 * time.Second

var (
	binaryPath     string
	binaryResolved bool
)

// Binary 返回 rtk 可执行文件的路径；找不到时返回空串。
// 解析结果会缓存，避免每次 read_file 都重扫一遍 PATH。
func Binary() string {
	if binaryResolved {
		return binaryPath
	}
	binaryResolved = true
	if path, err := exec.LookPath("rtk"); err == nil {
		binaryPath = path
		return binaryPath
	}
	home, _ := os.UserHomeDir()
	candidates := []string{}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "rtk"),
			filepath.Join(home, ".cargo", "bin", "rtk"),
		)
	}
	candidates = append(candidates, "/usr/local/bin/rtk", "/opt/homebrew/bin/rtk")
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			binaryPath = p
			return binaryPath
		}
	}
	return ""
}

// Prefix 返回可以直接拼在命令前的 rtk 前缀；未安装时返回空串。
func Prefix() string {
	path := Binary()
	if path == "" {
		return ""
	}
	return path + " "
}

// DBPath 返回 rtk 记录 token 节省的数据库路径。
func DBPath(agentDockHome string) string {
	home := strings.TrimSpace(agentDockHome)
	if home == "" {
		return ""
	}
	return filepath.Join(home, "rtk-tracking.db")
}

// NormalizeReadLevel 把任意输入归一到合法档位，未知值退回默认档位。
func NormalizeReadLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case ReadLevelNone:
		return ReadLevelNone
	case ReadLevelMinimal:
		return ReadLevelMinimal
	case ReadLevelAggressive:
		return ReadLevelAggressive
	default:
		return DefaultReadLevel
	}
}

// ReadFilter 把文本窗口交给 rtk read 做智能过滤。
// 未安装 rtk 或调用失败时返回错误，由调用方决定是否保留原文。
func ReadFilter(ctx context.Context, level, content string, extraEnv []string) (string, error) {
	binary := Binary()
	if binary == "" {
		return "", errors.New("rtk binary not found")
	}
	normalized := NormalizeReadLevel(level)
	if normalized == ReadLevelNone {
		return content, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, readFilterTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, "read", "--level", normalized, "-")
	cmd.Stdin = strings.NewReader(content)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), extraEnv...)
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return "", errors.New(strings.TrimSpace(stderr.String()))
		}
		return "", err
	}
	return stdout.String(), nil
}
