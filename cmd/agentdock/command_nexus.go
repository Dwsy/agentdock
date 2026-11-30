package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/desktopruntime"
	"github.com/uvwt/agentdock/internal/nexusbridge"
	"github.com/uvwt/agentdock/internal/nexusidentity"
)

type nexusPairJSONOutput struct {
	Paired            bool   `json:"paired"`
	ID                string `json:"id"`
	Alias             string `json:"alias"`
	Endpoint          string `json:"endpoint"`
	NodeID            string `json:"node_id"`
	DeviceID          string `json:"device_id"`
	AgentDockHome     string `json:"agentdock_home"`
	IdentityPath      string `json:"identity_path"`
	ServiceRestarted  bool   `json:"service_restarted"`
	RestartSkipped    bool   `json:"restart_skipped,omitempty"`
	ManualRestartHint string `json:"manual_restart_hint,omitempty"`
}

func runNexusCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return nexusCommandUsageError()
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, nexusCommandUsageError().Error())
		return nil
	case "pair":
		return runNexusPairCommand(ctx, args[1:], stdout, stderr)
	case "status":
		return runNexusStatusCommand(args[1:], stdout, stderr)
	case "list":
		// list 是 status 的别名：两者输出同一份状态视图。
		return runNexusStatusCommand(args[1:], stdout, stderr)
	case "unpair":
		return runNexusUnpairCommand(args[1:], stdout, stderr)
	case "use":
		return runNexusUseCommand(args[1:], stdout, stderr)
	default:
		return nexusCommandUsageError()
	}
}

func runNexusPairCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("agentdock nexus pair", flag.ContinueOnError)
	flags.SetOutput(stderr)
	endpoint := flags.String("endpoint", "", "NexusDock public base URL")
	code := flags.String("code", "", "one-time pairing code")
	name := flags.String("name", "", "device display name (defaults to hostname)")
	alias := flags.String("alias", "", "local nickname for this NexusDock (defaults to the endpoint)")
	home := flags.String("agentdock-home", "", "AgentDock state directory (must match Core AGENTDOCK_HOME)")
	runtimeRoot := flags.String("runtime-root", desktopruntime.DefaultRuntimeRoot(), "AgentDock service runtime configuration directory")
	noRestart := flags.Bool("no-restart", false, "skip automatic service restart after pairing")
	jsonOutput := flags.Bool("json", false, "print machine-readable pairing result")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return nexusCommandUsageError()
	}

	explicitHome := flagWasProvided(flags, "agentdock-home")
	explicitRuntimeRoot := flagWasProvided(flags, "runtime-root")
	agentDockHome, binding, fromServiceRuntime, err := resolveNexusAgentDockHome(*home, explicitHome, *runtimeRoot, explicitRuntimeRoot)
	if err != nil {
		return err
	}

	// Linux systemd/OpenRC 的 Core 常以独立服务账号运行；仅当未能从服务配置解析出
	// AGENTDOCK_HOME 且调用方也未显式指定目录时才给出回退警告，避免误消费一次性配对码。
	if runtime.GOOS == "linux" && !explicitHome && strings.TrimSpace(os.Getenv("AGENTDOCK_HOME")) == "" && !fromServiceRuntime {
		fmt.Fprintf(stderr, "注意：未能读取系统服务配置且未指定 AgentDock 数据目录，配对将写入 %s；若使用 systemd/OpenRC 托管服务，请使用 sudo 执行或显式传入 --agentdock-home。\n", agentDockHome)
	}

	identity, err := nexusbridge.Pair(ctx, agentDockHome, nexusbridge.PairOptions{
		Endpoint: *endpoint,
		Code:     *code,
		Name:     *name,
		Alias:    *alias,
	})
	if err != nil {
		return err
	}

	identityFile := filepath.Join(agentDockHome, "nexus", "device.json")
	if binding.MatchesAgentDockHome(agentDockHome) {
		if err := binding.SyncAgentDockHomeOwnership(
			agentDockHome,
			filepath.Dir(identityFile),
			identityFile,
		); err != nil {
			return fmt.Errorf("同步 NexusDock 设备身份属主: %w", err)
		}
	}

	// 配对码是一次性消费资源；凭据落盘成功后，即使自动重启因权限不足失败，
	// 也必须保留成功退出码并输出明确的手动重启指引，避免误导用户重跑已失效的配对码。
	restarted, restartMessage, manualHint := maybeRestartLinuxServiceAfterPair(ctx, agentDockHome, binding, *noRestart)

	if *jsonOutput {
		return json.NewEncoder(stdout).Encode(nexusPairJSONOutput{
			Paired:            true,
			ID:                identity.ID,
			Alias:             identity.Alias,
			Endpoint:          identity.Endpoint,
			NodeID:            identity.NodeID,
			DeviceID:          identity.DeviceID,
			AgentDockHome:     agentDockHome,
			IdentityPath:      identityFile,
			ServiceRestarted:  restarted,
			RestartSkipped:    *noRestart,
			ManualRestartHint: manualHint,
		})
	}

	summary := formatNexusServerSummary(identity.ServerEdition, identity.ProtocolVersion, identity.ContractVersion, identity.ServerVersion)
	if restarted {
		fmt.Fprintf(stdout, "NexusDock 配对凭据已保存，id=%s node_id=%s%s，%s。\n", identity.ID, identity.NodeID, summary, restartMessage)
	} else {
		fmt.Fprintf(stdout, "NexusDock 配对凭据已保存，id=%s node_id=%s%s（后台服务连接状态需另行验证）。\n", identity.ID, identity.NodeID, summary)
	}
	fmt.Fprintf(stdout, "设备凭据位置：%s；Core 必须使用相同的 AGENTDOCK_HOME。\n", identityFile)
	if !restarted && restartMessage != "" {
		fmt.Fprintln(stdout, restartMessage)
	}
	return nil
}

func runNexusStatusCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("agentdock nexus status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	jsonOutput := flags.Bool("json", false, "print machine-readable status")
	home := flags.String("agentdock-home", "", "AgentDock state directory (must match Core AGENTDOCK_HOME)")
	runtimeRoot := flags.String("runtime-root", desktopruntime.DefaultRuntimeRoot(), "AgentDock service runtime configuration directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return nexusCommandUsageError()
	}

	agentDockHome, err := resolveNexusHome(flags, *home, *runtimeRoot)
	if err != nil {
		return err
	}

	status, err := nexusbridge.ReadStatus(agentDockHome)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(stdout).Encode(status)
	}
	if !status.Paired {
		_, err = fmt.Fprintf(stdout, "AgentDock 尚未与 NexusDock 配对（当前数据目录：%s）。\n", agentDockHome)
		return err
	}
	fmt.Fprint(stdout, formatNexusStatusList(status, agentDockHome))
	return nil
}

func runNexusUnpairCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("agentdock nexus unpair", flag.ContinueOnError)
	flags.SetOutput(stderr)
	id := flags.String("id", "", "NexusDock identity id to unpair")
	endpoint := flags.String("endpoint", "", "NexusDock endpoint to unpair (alternative to --id)")
	jsonOutput := flags.Bool("json", false, "print machine-readable result")
	home := flags.String("agentdock-home", "", "AgentDock state directory (must match Core AGENTDOCK_HOME)")
	runtimeRoot := flags.String("runtime-root", desktopruntime.DefaultRuntimeRoot(), "AgentDock service runtime configuration directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return nexusCommandUsageError()
	}

	agentDockHome, err := resolveNexusHome(flags, *home, *runtimeRoot)
	if err != nil {
		return err
	}
	targetID, err := resolveNexusTargetID(agentDockHome, *id, *endpoint)
	if err != nil {
		return err
	}
	if _, err := nexusbridge.Unpair(agentDockHome, targetID); err != nil {
		return err
	}
	status, err := nexusbridge.ReadStatus(agentDockHome)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(stdout).Encode(status)
	}
	fmt.Fprintf(stdout, "已解绑 NexusDock 身份 %s。\n", targetID)
	fmt.Fprint(stdout, formatNexusStatusList(status, agentDockHome))
	return nil
}

func runNexusUseCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("agentdock nexus use", flag.ContinueOnError)
	flags.SetOutput(stderr)
	id := flags.String("id", "", "NexusDock identity id to use as default")
	jsonOutput := flags.Bool("json", false, "print machine-readable result")
	home := flags.String("agentdock-home", "", "AgentDock state directory (must match Core AGENTDOCK_HOME)")
	runtimeRoot := flags.String("runtime-root", desktopruntime.DefaultRuntimeRoot(), "AgentDock service runtime configuration directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return nexusCommandUsageError()
	}

	agentDockHome, err := resolveNexusHome(flags, *home, *runtimeRoot)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return errors.New("请提供 --id 指定要设为默认的 NexusDock 身份")
	}
	if _, err := nexusbridge.SetActive(agentDockHome, *id); err != nil {
		return err
	}
	status, err := nexusbridge.ReadStatus(agentDockHome)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(stdout).Encode(status)
	}
	fmt.Fprintf(stdout, "已把 NexusDock 身份 %s 设为默认。\n", *id)
	fmt.Fprint(stdout, formatNexusStatusList(status, agentDockHome))
	return nil
}

// resolveNexusTargetID 按 --id 或 --endpoint 解析要操作的 nexus 身份 ID。
func resolveNexusTargetID(agentDockHome, id, endpoint string) (string, error) {
	if trimmed := strings.TrimSpace(id); trimmed != "" {
		return trimmed, nil
	}
	trimmedEndpoint := strings.TrimSpace(endpoint)
	if trimmedEndpoint == "" {
		return "", errors.New("请提供 --id 或 --endpoint 指定要操作的 NexusDock 身份")
	}
	store, err := nexusidentity.Load(nexusidentity.Path(agentDockHome))
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("AgentDock 尚未与 NexusDock 配对")
	}
	if err != nil {
		return "", err
	}
	identity, ok := store.FindByEndpoint(trimmedEndpoint)
	if !ok {
		return "", fmt.Errorf("未找到 endpoint 为 %s 的 NexusDock 身份", trimmedEndpoint)
	}
	return identity.ID, nil
}

// resolveNexusHome 解析子命令使用的数据目录。
func resolveNexusHome(flags *flag.FlagSet, home, runtimeRoot string) (string, error) {
	explicitHome := flagWasProvided(flags, "agentdock-home")
	explicitRuntimeRoot := flagWasProvided(flags, "runtime-root")
	agentDockHome, _, _, err := resolveNexusAgentDockHome(home, explicitHome, runtimeRoot, explicitRuntimeRoot)
	if err != nil {
		return "", err
	}
	return agentDockHome, nil
}

func resolveNexusAgentDockHome(
	flagHome string,
	explicitHome bool,
	runtimeRoot string,
	explicitRuntimeRoot bool,
) (string, desktopruntime.LinuxServiceBinding, bool, error) {
	binding, err := desktopruntime.DetectLinuxServiceBinding(runtimeRoot)
	if err != nil && (explicitRuntimeRoot || !errors.Is(err, os.ErrPermission)) {
		return "", desktopruntime.LinuxServiceBinding{}, false, err
	}

	cfg, err := config.FromEnv()
	if err != nil {
		return "", desktopruntime.LinuxServiceBinding{}, false, err
	}

	fromServiceRuntime := false
	switch {
	case explicitHome:
		if strings.TrimSpace(flagHome) == "" {
			return "", desktopruntime.LinuxServiceBinding{}, false, errors.New("--agentdock-home 不能为空")
		}
		cfg.AgentDockHome = strings.TrimSpace(flagHome)
	case strings.TrimSpace(os.Getenv("AGENTDOCK_HOME")) != "":
		cfg.AgentDockHome = strings.TrimSpace(os.Getenv("AGENTDOCK_HOME"))
	case binding.Configured && strings.TrimSpace(binding.AgentDockHome) != "":
		cfg.AgentDockHome = strings.TrimSpace(binding.AgentDockHome)
		fromServiceRuntime = true
	}

	if err := cfg.Normalize(); err != nil {
		return "", desktopruntime.LinuxServiceBinding{}, false, err
	}
	return cfg.AgentDockHome, binding, fromServiceRuntime, nil
}

func maybeRestartLinuxServiceAfterPair(
	ctx context.Context,
	agentDockHome string,
	binding desktopruntime.LinuxServiceBinding,
	noRestart bool,
) (restarted bool, message string, manualHint string) {
	if !binding.ManagedService() || !binding.MatchesAgentDockHome(agentDockHome) {
		return false, "", ""
	}
	if noRestart {
		return false, "", ""
	}
	manualCmd := manualLinuxServiceRestartCommand(binding)
	restartCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := desktopruntime.RestartService(restartCtx, binding.RuntimeRoot); err != nil {
		return false,
			fmt.Sprintf("未能自动重启服务 %s（%v）；请手动执行：%s", binding.ServiceName, err, manualCmd),
			manualCmd
	}
	return true, fmt.Sprintf("已自动重启服务 %s", binding.ServiceName), ""
}

func manualLinuxServiceRestartCommand(binding desktopruntime.LinuxServiceBinding) string {
	switch binding.ServiceManager {
	case "openrc":
		return fmt.Sprintf("sudo rc-service %s restart", binding.ServiceName)
	default:
		return fmt.Sprintf("sudo systemctl restart %s", binding.ServiceName)
	}
}

func flagWasProvided(fs *flag.FlagSet, name string) bool {
	provided := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			provided = true
		}
	})
	return provided
}

// formatNexusStatusList 列出全部已配对的 nexus：别名、endpoint、节点身份、
// 默认标记与连接状态。连接状态来自进程级注册表，CLI 进程看不到 Core 的连接。
func formatNexusStatusList(status nexusbridge.Status, agentDockHome string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "AgentDock 已配对 %d 个 NexusDock（数据目录：%s）。\n", status.Count, agentDockHome)
	for _, nexus := range status.Nexus {
		name := nexus.Alias
		if strings.TrimSpace(name) == "" {
			name = nexus.Endpoint
		}
		defaultMark := "否"
		if nexus.Active {
			defaultMark = "是"
		}
		connectedMark := "未连接"
		if nexus.Connected {
			connectedMark = "已连接"
		}
		summary := formatNexusServerSummary(nexus.ServerEdition, nexus.ProtocolVersion, nexus.ContractVersion, nexus.ServerVersion)
		fmt.Fprintf(&builder, "\n- %s %s\n", nexus.ID, name)
		fmt.Fprintf(&builder, "    endpoint=%s node_id=%s 默认=%s 连接=%s%s\n", nexus.Endpoint, nexus.NodeID, defaultMark, connectedMark, summary)
	}
	return builder.String()
}

func formatNexusServerSummary(edition, protocolVersion, contractVersion, serverVersion string) string {
	parts := make([]string, 0, 3)
	if edition = strings.TrimSpace(edition); edition != "" {
		parts = append(parts, "edition="+edition)
	}
	proto := strings.TrimSpace(protocolVersion)
	contract := strings.TrimSpace(contractVersion)
	switch {
	case proto != "" && contract != "":
		parts = append(parts, "protocol=v"+proto+"/"+contract)
	case proto != "":
		parts = append(parts, "protocol=v"+proto)
	case contract != "":
		parts = append(parts, "contract="+contract)
	}
	if ver := strings.TrimSpace(serverVersion); ver != "" {
		parts = append(parts, "version="+ver)
	}
	if len(parts) == 0 {
		return ""
	}
	return "（" + strings.Join(parts, ", ") + "）"
}

func nexusCommandUsageError() error {
	return errors.New("用法：agentdock nexus <pair --endpoint <URL> --code <配对码> [--name <名称>] [--alias <昵称>] [--agentdock-home <目录>] [--runtime-root <目录>] [--no-restart] [--json] | status|list [--json] [--agentdock-home <目录>] [--runtime-root <目录>] | unpair --id <ID> [--endpoint <URL>] [--json] [...] | use --id <ID> [--json] [...]>")
}
