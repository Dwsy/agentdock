package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/uvwt/agentdock/internal/desktopruntime"
	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/nexusstate"
)

// 远程访问管理（token 轮换、Nexus 配对、Cloudflare Tunnel）走专用端点，
// 不进 editableConfigKeys 白名单：白名单面向常规运行参数，且 init 断言禁止
// 敏感 key 混入；凭据类写入必须是显式的独立契约，各自带自己的校验。
// 信任边界不变：/dashboard/api/* 代理只接受本机直连，隧道流量被 403，
// 因此这里的写入能力与桌面 App 同级，公网访客仍无法触达。

const remoteTokenMinLength = 16
const remoteTokenMaxLength = 512

// NexusStatusOutput 是单条 nexus 的状态条目，对应 `agentdock nexus status --json`
// 的 nexus 数组元素。字段名与 CLI 输出保持一致，三端界面按 snake_case 读取。
type NexusStatusOutput struct {
	ID                string `json:"id"`
	Alias             string `json:"alias"`
	Endpoint          string `json:"endpoint"`
	NodeID            string `json:"node_id"`
	DeviceID          string `json:"device_id"`
	DeviceTokenStored bool   `json:"device_token_stored"`
	ServerEdition     string `json:"server_edition"`
	ServerVersion     string `json:"server_version"`
	ProtocolVersion   string `json:"protocol_version"`
	ContractVersion   string `json:"contract_version"`
	IsWorkers         bool   `json:"is_workers"`
	Active            bool   `json:"active"`
	Connected         bool   `json:"connected"`
}

// nexusStatusOutput 是 `agentdock nexus status --json` 的输出契约镜像
// （nexusbridge.Status）。app 不能直接导入 nexusbridge（它会反向导入 app），
// 与桌面端一样经由 CLI 进程取得；同一可执行文件，无版本漂移风险。
// 顶层单值字段一律取默认 nexus，nexus 数组给出全部已配对的 nexus。
type nexusStatusOutput struct {
	Version           int                 `json:"version"`
	Active            string              `json:"active"`
	Count             int                 `json:"count"`
	Paired            bool                `json:"paired"`
	Nexus             []NexusStatusOutput `json:"nexus"`
	Endpoint          string              `json:"endpoint"`
	NodeID            string              `json:"node_id"`
	DeviceID          string              `json:"device_id"`
	DeviceTokenStored bool                `json:"device_token_stored"`
	ServerEdition     string              `json:"server_edition"`
	ServerVersion     string              `json:"server_version"`
	ProtocolVersion   string              `json:"protocol_version"`
	ContractVersion   string              `json:"contract_version"`
	IsWorkers         bool                `json:"is_workers"`
}

// nexusPairOutput 是 `agentdock nexus pair --json` 的输出契约镜像。
type nexusPairOutput struct {
	Paired   bool   `json:"paired"`
	ID       string `json:"id"`
	Alias    string `json:"alias"`
	Endpoint string `json:"endpoint"`
	NodeID   string `json:"node_id"`
	DeviceID string `json:"device_id"`
}

// RuntimeRemoteAccess 汇总三块远程访问状态。密钥值一律不回显：
// token 只报 configured，Nexus 只报配对元数据，Tunnel 只报模式与地址。
// nexus 是默认那条 nexus 的单对象（向后兼容），nexus_list 给出全部已配对的 nexus。
func (r *Runtime) RuntimeRemoteAccess(ctx context.Context) Result {
	root, rootErr := configRuntimeRoot()
	nexus, nexusErr := r.remoteNexusStatus(ctx)
	connected := nexusConnectedIndex()
	result := Result{
		"ok":                    true,
		"source":                runtimeAPISource,
		"auth_token_configured": strings.TrimSpace(r.cfg.AuthToken) != "",
		"configurable":          rootErr == nil,
		"nexus":                 nexusMap(nexus, nexusErr, connected),
		"nexus_list":            nexusListMap(nexus, nexusErr, connected),
		"nexus_endpoint_env":    strings.TrimSpace(r.cfg.NexusEndpoint),
		"nexus_device_identity": nexusDeviceIdentityPath(r.cfg.AgentDockHome),
		"agentdock_home":        r.cfg.AgentDockHome,
	}
	tunnel, tunnelErr := desktopruntime.TunnelStatusForRuntime(ctx, root)
	if tunnelErr != nil {
		// 隧道状态失败不应拖垮整个状态页：降级为错误说明，其余照常返回。
		result["tunnel"] = nil
		result["tunnel_error"] = tunnelErr.Error()
	} else {
		result["tunnel"] = Result(tunnelMap(tunnel))
	}
	return result
}

// nexusMap 映射默认那条 nexus 的单对象视图。旧的单条消费者继续读这个字段。
func nexusMap(status nexusStatusOutput, err error, connected map[string]bool) map[string]any {
	if err != nil {
		return map[string]any{"paired": false, "error": err.Error()}
	}
	result := map[string]any{
		"paired":              status.Paired,
		"endpoint":            status.Endpoint,
		"node_id":             status.NodeID,
		"device_id":           status.DeviceID,
		"device_token_stored": status.DeviceTokenStored,
		"server_edition":      status.ServerEdition,
		"server_version":      status.ServerVersion,
		"protocol_version":    status.ProtocolVersion,
		"contract_version":    status.ContractVersion,
		"is_workers":          status.IsWorkers,
	}
	if entry, ok := activeNexusEntry(status); ok {
		result["id"] = entry.ID
		result["alias"] = entry.Alias
		result["connected"] = nexusEntryConnected(entry, connected)
	}
	return result
}

// nexusListMap 把 CLI 状态里的 nexus 数组映射成 runtime API 的列表。
// 连接状态来自进程级注册表：CLI 子进程看不到 Core 进程里的连接，必须在这里覆盖。
func nexusListMap(status nexusStatusOutput, statusErr error, connected map[string]bool) []map[string]any {
	list := make([]map[string]any, 0, len(status.Nexus))
	if statusErr != nil {
		return list
	}
	for _, entry := range status.Nexus {
		list = append(list, nexusEntryMap(entry, connected))
	}
	return list
}

// nexusEntryMap 映射单条 nexus 条目。
func nexusEntryMap(entry NexusStatusOutput, connected map[string]bool) map[string]any {
	return map[string]any{
		"id":                  entry.ID,
		"alias":               entry.Alias,
		"endpoint":            entry.Endpoint,
		"node_id":             entry.NodeID,
		"device_id":           entry.DeviceID,
		"device_token_stored": entry.DeviceTokenStored,
		"server_edition":      entry.ServerEdition,
		"server_version":      entry.ServerVersion,
		"protocol_version":    entry.ProtocolVersion,
		"contract_version":    entry.ContractVersion,
		"is_workers":          entry.IsWorkers,
		"active":              entry.Active,
		"connected":           nexusEntryConnected(entry, connected),
	}
}

// nexusConnectedIndex 建立「已连接」索引：身份 ID 优先，endpoint 兜底。
// bridge 侧写入注册表时用身份 ID 作键；缺少 ID 的条目退回 endpoint。
func nexusConnectedIndex() map[string]bool {
	index := map[string]bool{}
	for _, entry := range nexusstate.DefaultRegistry().Snapshot() {
		if !entry.Connected {
			continue
		}
		if id := strings.TrimSpace(entry.ID); id != "" {
			index[id] = true
		}
		if endpoint := strings.TrimSpace(entry.Endpoint); endpoint != "" {
			index[endpoint] = true
		}
	}
	return index
}

// nexusEntryConnected 判断某条 nexus 当前是否已连接。
func nexusEntryConnected(entry NexusStatusOutput, connected map[string]bool) bool {
	if id := strings.TrimSpace(entry.ID); id != "" && connected[id] {
		return true
	}
	return connected[strings.TrimSpace(entry.Endpoint)]
}

// activeNexusEntry 返回默认那条 nexus 条目：优先 active 标记，
// 其次 status.Active 指向的 id，都没有时取第一条。
func activeNexusEntry(status nexusStatusOutput) (NexusStatusOutput, bool) {
	for _, entry := range status.Nexus {
		if entry.Active {
			return entry, true
		}
	}
	if id := strings.TrimSpace(status.Active); id != "" {
		for _, entry := range status.Nexus {
			if entry.ID == id {
				return entry, true
			}
		}
	}
	if len(status.Nexus) > 0 {
		return status.Nexus[0], true
	}
	return NexusStatusOutput{}, false
}

// execNexusStatusCommand 是可替换的执行缝：单测不真的派生子进程
// （os.Executable 在测试里是 test binary，会被当成测试参数重新拉起整个套件）。
var execNexusStatusCommand = func(ctx context.Context, self, home string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, self, "nexus", "status", "--json", "--agentdock-home", home)
	output, err := cmd.Output()
	if err != nil {
		// Output() 只回 stdout；失败原因优先取 ExitError.Stderr。
		detail := err.Error()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
				detail = stderr
			}
		}
		return nil, errors.New("读取 Nexus 状态失败: " + detail)
	}
	return output, nil
}

// execNexusCommand 是 nexus 写操作（配对、解绑、切换默认）的执行缝。
// stdout 单独收集以便解析 --json 输出，stderr 只用于失败原因。
var execNexusCommand = func(ctx context.Context, self string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, self, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return stdout.Bytes(), errors.New(detail)
	}
	return stdout.Bytes(), nil
}

// remoteNexusStatus 经由 CLI 进程读取 Nexus 配对状态，避免 app 与
// nexusbridge 的循环导入；失败时返回错误，由调用方降级展示。
func (r *Runtime) remoteNexusStatus(ctx context.Context) (nexusStatusOutput, error) {
	self, err := os.Executable()
	if err != nil {
		return nexusStatusOutput{}, fmt.Errorf("定位可执行文件失败: %w", err)
	}
	output, err := execNexusStatusCommand(ctx, self, r.cfg.AgentDockHome)
	if err != nil {
		return nexusStatusOutput{}, err
	}
	var status nexusStatusOutput
	if err := json.Unmarshal(output, &status); err != nil {
		return nexusStatusOutput{}, fmt.Errorf("解析 Nexus 状态失败: %w", err)
	}
	return status, nil
}

func tunnelMap(status desktopruntime.TunnelStatus) map[string]any {
	return map[string]any{
		"mode":              status.Mode,
		"running":           status.Running,
		"ready":             status.Ready,
		"startup_enabled":   status.StartupEnabled,
		"public_url":        status.PublicURL,
		"dependency_state":  status.DependencyState,
		"component_version": status.ComponentVersion,
		"connection_state":  status.ConnectionState,
		"recovery_count":    status.RecoveryCount,
	}
}

func nexusDeviceIdentityPath(home string) string {
	return filepath.Join(home, "nexus", "device.json")
}

// validateRemoteAuthToken 只接受无空白、无控制字符的紧凑凭据；
// 拒绝弱值是防止把空串或一两个字符写进 env 后把鉴权悄悄关掉。
func validateRemoteAuthToken(token string) error {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) < remoteTokenMinLength {
		return fmt.Errorf("访问令牌至少 %d 个字符", remoteTokenMinLength)
	}
	if len(trimmed) > remoteTokenMaxLength {
		return fmt.Errorf("访问令牌不能超过 %d 个字符", remoteTokenMaxLength)
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("访问令牌不能包含空白或控制字符")
		}
	}
	return nil
}

// RuntimeRemoteTokenUpdate 轮换 AGENTDOCK_AUTH_TOKEN：原子写 env、保留其它键。
// 新值重启 Core 后才参与鉴权，因此返回值必须带重启提示。
func (r *Runtime) RuntimeRemoteTokenUpdate(token string) (Result, error) {
	if err := validateRemoteAuthToken(token); err != nil {
		return nil, err
	}
	path, err := configEnvFilePath()
	if err != nil {
		return nil, err
	}
	values, err := envstore.ParseFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if values == nil {
		values = map[string]string{}
	}
	values["AGENTDOCK_AUTH_TOKEN"] = strings.TrimSpace(token)
	if err := atomicfile.Write(path, envstore.Marshal(values), 0o600); err != nil {
		return nil, fmt.Errorf("写入配置失败: %w", err)
	}
	return Result{
		"ok":           true,
		"source":       runtimeAPISource,
		"restart_hint": "访问令牌已保存，重启 Core 后生效。",
	}, nil
}

// RuntimeNexusPair 与桌面端同一条路径：CLI 子进程执行 `agentdock nexus pair`
// （内部即 nexusbridge.Pair），一次性配对码换设备凭据，写入
// AGENTDOCK_HOME/nexus/device.json。与桌面端一致，配对后需重启 Core 建立连接。
// alias 是本地昵称，可为空；新配对的 nexus 同时成为默认那条。
func (r *Runtime) RuntimeNexusPair(ctx context.Context, endpoint, code, name, alias string) (Result, error) {
	if strings.TrimSpace(endpoint) == "" {
		return nil, errors.New("Nexus 地址不能为空")
	}
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("一次性配对码不能为空")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("定位可执行文件失败: %w", err)
	}
	args := []string{
		"nexus", "pair",
		"--endpoint", strings.TrimSpace(endpoint),
		"--code", strings.TrimSpace(code),
		"--agentdock-home", r.cfg.AgentDockHome,
		"--json",
	}
	if deviceName := strings.TrimSpace(name); deviceName != "" {
		args = append(args, "--name", deviceName)
	}
	if nickname := strings.TrimSpace(alias); nickname != "" {
		args = append(args, "--alias", nickname)
	}
	output, err := execNexusCommand(ctx, self, args...)
	if err != nil {
		return nil, fmt.Errorf("Nexus 配对失败: %w", err)
	}
	var paired nexusPairOutput
	// 解析失败不致命：下面的状态重读能补齐 id/alias/列表。
	_ = json.Unmarshal(output, &paired)
	// 配对成功后重读状态，把完整列表与默认项带回给前端。
	status, _ := r.remoteNexusStatus(ctx)
	connected := nexusConnectedIndex()
	identityID := strings.TrimSpace(paired.ID)
	identityAlias := strings.TrimSpace(paired.Alias)
	if entry, ok := activeNexusEntry(status); ok {
		if identityID == "" {
			identityID = entry.ID
		}
		if identityAlias == "" {
			identityAlias = entry.Alias
		}
	}
	return Result{
		"ok":           true,
		"source":       runtimeAPISource,
		"paired":       true,
		"id":           identityID,
		"alias":        identityAlias,
		"endpoint":     status.Endpoint,
		"node_id":      status.NodeID,
		"active":       status.Active,
		"nexus_list":   nexusListMap(status, nil, connected),
		"restart_hint": "配对凭据已保存，重启 Core 后建立连接。",
	}, nil
}

// RuntimeNexusUnpair 解除一条 nexus 绑定：CLI 子进程执行 `agentdock nexus unpair --id ...`。
// 解掉默认那条时，剩下的第一条自动成为默认。
func (r *Runtime) RuntimeNexusUnpair(ctx context.Context, id string) (Result, error) {
	return r.runNexusIdentityCommand(ctx, "unpair", id, "Nexus 解绑失败")
}

// RuntimeNexusSetActive 把某条 nexus 设为默认：CLI 子进程执行 `agentdock nexus use --id ...`。
// 默认那条承担 recall 记忆、evolution、task 与资源库等后端型功能。
func (r *Runtime) RuntimeNexusSetActive(ctx context.Context, id string) (Result, error) {
	return r.runNexusIdentityCommand(ctx, "use", id, "Nexus 切换默认失败")
}

// runNexusIdentityCommand 执行 nexus 身份写操作并回传最新的列表与默认项。
func (r *Runtime) runNexusIdentityCommand(ctx context.Context, subcommand, id, failureLabel string) (Result, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, errors.New("Nexus 身份 ID 不能为空")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("定位可执行文件失败: %w", err)
	}
	output, err := execNexusCommand(ctx, self,
		"nexus", subcommand,
		"--id", target,
		"--agentdock-home", r.cfg.AgentDockHome,
		"--json",
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", failureLabel, err)
	}
	var status nexusStatusOutput
	if err := json.Unmarshal(output, &status); err != nil {
		return nil, fmt.Errorf("解析 Nexus 状态失败: %w", err)
	}
	connected := nexusConnectedIndex()
	return Result{
		"ok":         true,
		"source":     runtimeAPISource,
		"active":     status.Active,
		"nexus_list": nexusListMap(status, nil, connected),
	}, nil
}

// RuntimeTunnelConfigure 通过独立 CLI 进程执行 `agentdock tunnel configure`。
// 不在进程内直接调用平台适配器：configure 可能重启 Tunnel 服务（隧道写操作
// 必须由独立控制进程执行），且 quick/named 首次配置可能需要下载 cloudflared 组件。
// token 经临时文件传递，避免出现在进程参数列表中。
func (r *Runtime) RuntimeTunnelConfigure(ctx context.Context, mode, serverURL, tunnelToken string) (Result, error) {
	root, err := configRuntimeRoot()
	if err != nil {
		return nil, err
	}
	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	switch normalizedMode {
	case "none", "quick", "named":
	default:
		return nil, errors.New("tunnel 模式必须是 none、quick 或 named")
	}
	if normalizedMode == "named" && strings.TrimSpace(tunnelToken) == "" {
		return nil, errors.New("named 模式必须提供 Cloudflare Tunnel Token")
	}

	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("定位可执行文件失败: %w", err)
	}
	args := []string{"tunnel", "configure", "--runtime-root", root, "--mode", normalizedMode}
	if server := strings.TrimSpace(serverURL); server != "" {
		args = append(args, "--server-url", server)
	}
	if token := strings.TrimSpace(tunnelToken); token != "" {
		tmp, err := os.CreateTemp(root, ".tunnel-token-*.tmp")
		if err != nil {
			return nil, fmt.Errorf("创建临时 token 文件失败: %w", err)
		}
		tokenPath := tmp.Name()
		if _, err := tmp.WriteString(token + "\n"); err != nil {
			tmp.Close()
			os.Remove(tokenPath)
			return nil, fmt.Errorf("写入临时 token 文件失败: %w", err)
		}
		tmp.Close()
		defer os.Remove(tokenPath)
		args = append(args, "--token-file", tokenPath)
	}

	cmd := exec.CommandContext(ctx, self, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("tunnel configure 失败: %w：%s", err, strings.TrimSpace(string(output)))
	}
	hint := "Tunnel 配置已应用。"
	if normalizedMode == "named" {
		hint += "Named Tunnel 已写入 SERVER_URL 与 OAuth 开关，重启 Core 后生效。"
	}
	return Result{
		"ok":           true,
		"source":       runtimeAPISource,
		"mode":         normalizedMode,
		"restart_hint": hint,
	}, nil
}
