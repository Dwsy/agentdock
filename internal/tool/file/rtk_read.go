package file

import (
	"context"
	"strings"

	"github.com/uvwt/agentdock/internal/rtk"
)

// rtkReadFilter 是 rtk read 过滤的调用点，测试可以整体替换。
var rtkReadFilter = rtk.ReadFilter

// rtkReadEnabled 判断 read_file 是否启用 rtk 过滤。该开关默认关闭。
func (svc *Service) rtkReadEnabled() bool {
	return svc.currentConfig().RTKReadEnabled
}

// rtkReadLevel 返回 read_file 使用的过滤档位，未知配置值退回默认档位。
func (svc *Service) rtkReadLevel() string {
	return rtk.NormalizeReadLevel(svc.currentConfig().RTKReadLevel)
}

// applyRTKReadFilter 对已切片的内容做 rtk 智能过滤。
//
// 过滤只发生在切片之后，因此字节/行数预算与续读位置仍按原文计算。
// rtk 未安装、超时或报错时保留原文——read_file 必须给出内容，不能因压缩失败而失败。
// 过滤后的内容不是逐字节原文，所以结果里带上 rtk_filtered/rtk_level 标记，
// 提醒调用方不要把压缩后的内容当作精确补丁源。
func (svc *Service) applyRTKReadFilter(ctx context.Context, result Result) {
	if !svc.rtkReadEnabled() {
		return
	}
	level := svc.rtkReadLevel()
	if level == rtk.ReadLevelNone {
		return
	}
	content, ok := result["content"].(string)
	if !ok || strings.TrimSpace(content) == "" {
		return
	}
	var env []string
	if db := rtk.DBPath(svc.currentConfig().AgentDockHome); db != "" {
		// 与 exec_command 的 rtk 路径共用同一个跟踪库，节省量能一起统计。
		env = append(env, "RTK_DB_PATH="+db)
	}
	filtered, err := rtkReadFilter(ctx, level, content, env)
	if err != nil || strings.TrimSpace(filtered) == "" {
		return
	}
	result["content"] = filtered
	result["rtk_filtered"] = true
	result["rtk_level"] = level
	if saved := len(content) - len(filtered); saved > 0 {
		result["rtk_saved_bytes"] = saved
	}
}
