package file

import (
	"context"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/workspace"
)

type SkillResourceResolver func(ctx context.Context, raw string) (absolutePath, displayPath string, release func(), err error)
type CommandEnv func(skillName string, extra map[string]string) ([]string, error)

type Service struct {
	ws                   *workspace.Workspace
	resolveSkillResource SkillResourceResolver
	commandEnv           CommandEnv
	config               func() config.Config
}

// New 组装文件服务。cfg 用于读取运行时配置（如 read_file 的 rtk 过滤开关），
// 允许为空，此时按零值配置处理。
func New(cfg func() config.Config, ws *workspace.Workspace, resolveSkillResource SkillResourceResolver, commandEnv CommandEnv) *Service {
	return &Service{ws: ws, resolveSkillResource: resolveSkillResource, commandEnv: commandEnv, config: cfg}
}

// currentConfig 返回当前生效的运行时配置；未注入时返回零值配置。
func (svc *Service) currentConfig() config.Config {
	if svc.config == nil {
		return config.Config{}
	}
	return svc.config()
}

const (
	maxTextFileReadBytes = 32 << 20
	MaxTextOutputBytes   = 4 << 20
	maxTextOutputBytes   = MaxTextOutputBytes

	// DefaultReadMaxBytes 是 read_file 的默认字节预算，对齐 pi read 工具的 50KB。
	DefaultReadMaxBytes = 50 * 1024
	// DefaultReadMaxLines 是 read_file 的默认行数预算，对齐 pi read 工具的 2000 行。
	DefaultReadMaxLines = 2000
)

// readOutputCaps 返回本次 read_file 的字节与行数预算，两者先到为准。
//
// 默认预算来自运行时配置（AGENTDOCK_READ_MAX_BYTES / AGENTDOCK_READ_MAX_LINES），
// 未配置时回退到内置默认值。
//
// 行数上限只在默认字节预算内生效：调用方显式放大 max_bytes 表示要完整内容，
// 此时不再按行数悄悄削掉，与 exec_command 的裁剪规则保持一致。
func (svc *Service) readOutputCaps(requested *int) (maxBytes, maxLines int) {
	cfg := svc.currentConfig()
	defaultBytes := DefaultReadMaxBytes
	defaultLines := DefaultReadMaxLines
	if cfg.ReadMaxBytes > 0 {
		defaultBytes = cfg.ReadMaxBytes
	}
	if cfg.ReadMaxLines > 0 {
		defaultLines = cfg.ReadMaxLines
	}
	maxBytes = boundedInt(intValue(requested, defaultBytes), defaultBytes, 1, maxTextOutputBytes)
	if maxBytes > defaultBytes {
		return maxBytes, 0
	}
	return maxBytes, defaultLines
}
