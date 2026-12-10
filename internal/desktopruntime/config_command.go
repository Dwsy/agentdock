package desktopruntime

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	agentconfig "github.com/uvwt/agentdock/internal/config"
)

// ConfigUpdateRequest 是桌面端保存日常运行设置时使用的结构化请求。
type ConfigUpdateRequest struct {
	RuntimeRoot         string
	Port                int
	LogLevel            string
	OAuthAccessTokenTTL string
	MCPAppsMode         agentconfig.MCPAppsMode
}

func RunConfigCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return configCommandUsageError()
	}
	switch args[0] {
	case "update":
		flags := flag.NewFlagSet("agentdock config update", flag.ContinueOnError)
		flags.SetOutput(stderr)
		runtimeRoot := flags.String("runtime-root", "", "桌面运行目录")
		port := flags.Int("port", 0, "本地监听端口")
		logLevel := flags.String("log-level", "info", "日志级别")
		oauthAccessTokenTTL := flags.String("oauth-access-token-ttl", "", "OAuth Access Token 有效期；留空表示继承环境变量或使用默认值")
		mcpAppsMode := flags.String("mcp-apps-mode", "full", "聊天卡片模式：full、compact、off")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return configCommandUsageError()
		}
		parsedMCPAppsMode, err := agentconfig.ParseMCPAppsMode(*mcpAppsMode)
		if err != nil {
			return err
		}
		request := ConfigUpdateRequest{
			RuntimeRoot:         strings.TrimSpace(*runtimeRoot),
			Port:                *port,
			LogLevel:            strings.ToLower(strings.TrimSpace(*logLevel)),
			OAuthAccessTokenTTL: strings.TrimSpace(*oauthAccessTokenTTL),
			MCPAppsMode:         parsedMCPAppsMode,
		}
		if err := validateConfigUpdate(request); err != nil {
			return err
		}
		if err := platformUpdateConfig(ctx, request); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, `{"updated":true}`)
		return err
	default:
		return configCommandUsageError()
	}
}

func validateConfigUpdate(request ConfigUpdateRequest) error {
	if request.RuntimeRoot == "" {
		return errors.New("runtime-root 不能为空")
	}
	if request.Port < 1 || request.Port > 65535 {
		return errors.New("端口必须是 1 到 65535 之间的整数")
	}
	switch request.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("不支持的日志级别: %s", request.LogLevel)
	}
	if _, err := agentconfig.ParseMCPAppsMode(string(request.MCPAppsMode)); err != nil {
		return err
	}
	if request.OAuthAccessTokenTTL != "" {
		if err := agentconfig.ValidateOAuthAccessTokenTTL(request.OAuthAccessTokenTTL); err != nil {
			return fmt.Errorf("OAuth Access Token 有效期无效: %w", err)
		}
	}
	return nil
}

func configCommandUsageError() error {
	return errors.New("用法：agentdock config update --runtime-root <目录> --port <端口> --log-level <级别> [高级设置]")
}
