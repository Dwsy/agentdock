package nexusbridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	protocol "github.com/uvwt/agentdock-protocol"
	"github.com/uvwt/agentdock/internal/nexusidentity"
	"github.com/uvwt/agentdock/internal/nexusstate"
)

const (
	HeaderNexusEdition         = "X-Nexus-Edition"
	HeaderNexusVersion         = "X-Nexus-Version"
	HeaderNexusProtocolVersion = "X-Nexus-Protocol-Version"
	HeaderNexusContractVersion = "X-Nexus-Contract-Version"
	// EditionWorkers 标识 Cloudflare Workers 版 NexusDock。
	EditionWorkers = nexusidentity.EditionWorkers
	// nexusIDHexLength 是身份 ID 里十六进制字符的位数。
	nexusIDHexLength = 12
)

// ServerInfo 与身份包同源，保持既有引用不破。
type ServerInfo = nexusidentity.ServerInfo

// Identity 是单条 NexusDock 配对身份。
type Identity = nexusidentity.Identity

// NexusStatus 是控制面板可安全展示的单条配对状态，不暴露 Device Token 本身。
type NexusStatus struct {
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

// Status 是全部已配对 nexus 的状态视图。
// 顶层单值字段一律取默认 nexus，旧消费者只读顶层字段即可继续工作。
type Status struct {
	Version           int           `json:"version"`
	Active            string        `json:"active"`
	Count             int           `json:"count"`
	Paired            bool          `json:"paired"`
	Nexus             []NexusStatus `json:"nexus"`
	Endpoint          string        `json:"endpoint"`
	NodeID            string        `json:"node_id"`
	DeviceID          string        `json:"device_id"`
	DeviceTokenStored bool          `json:"device_token_stored"`
	ServerEdition     string        `json:"server_edition"`
	ServerVersion     string        `json:"server_version"`
	ProtocolVersion   string        `json:"protocol_version"`
	ContractVersion   string        `json:"contract_version"`
	IsWorkers         bool          `json:"is_workers"`
}

type PairOptions struct {
	Endpoint string
	Code     string
	Name     string
	// Alias 是本地昵称，可为空；为空时界面显示 endpoint。
	Alias string
}

// Pair 调用 NexusDock 配对接口换设备凭据，落盘到凭据文件并设为默认 nexus。
// 同一 endpoint 再次配对会覆盖原条目：保留身份 ID 与别名，刷新凭据。
func Pair(ctx context.Context, agentDockHome string, options PairOptions) (Identity, error) {
	endpoint, err := normalizeEndpoint(options.Endpoint)
	if err != nil {
		return Identity{}, err
	}
	code := strings.TrimSpace(options.Code)
	if code == "" {
		return Identity{}, errors.New("NexusDock 配对码不能为空")
	}
	name := strings.TrimSpace(options.Name)
	if name == "" {
		name, err = os.Hostname()
		if err != nil || strings.TrimSpace(name) == "" {
			name = "AgentDock"
		}
	}
	deviceID, err := newDeviceID()
	if err != nil {
		return Identity{}, err
	}
	body, err := json.Marshal(protocol.PairRequest{Code: code, DeviceID: deviceID, Name: name})
	if err != nil {
		return Identity{}, fmt.Errorf("编码 NexusDock 配对请求: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+protocol.PairPath, bytes.NewReader(body))
	if err != nil {
		return Identity{}, fmt.Errorf("创建 NexusDock 配对请求: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return Identity{}, fmt.Errorf("连接 NexusDock 配对接口: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return Identity{}, fmt.Errorf("读取 NexusDock 配对响应: %w", err)
	}
	if response.StatusCode != http.StatusCreated {
		return Identity{}, fmt.Errorf("NexusDock 配对失败（HTTP %d）: %s", response.StatusCode, strings.TrimSpace(string(data)))
	}
	var paired struct {
		protocol.PairResponse
		ServerEdition   string `json:"server_edition"`
		ServerVersion   string `json:"server_version"`
		ProtocolVersion string `json:"protocol_version"`
		ContractVersion string `json:"contract_version"`
	}
	if err := json.Unmarshal(data, &paired); err != nil {
		return Identity{}, fmt.Errorf("解析 NexusDock 配对响应: %w", err)
	}
	if paired.Node.ID == "" || paired.DeviceToken == "" {
		return Identity{}, errors.New("NexusDock 配对响应缺少节点身份")
	}
	webSocketEndpoint := ""
	if strings.TrimSpace(paired.WebSocketEndpoint) != "" {
		webSocketEndpoint, err = normalizeEndpoint(paired.WebSocketEndpoint)
		if err != nil {
			return Identity{}, fmt.Errorf("NexusDock 返回的 WebSocket endpoint 无效: %w", err)
		}
	}
	serverInfo := mergeServerInfo(
		ServerInfo{
			Edition:         paired.ServerEdition,
			Version:         paired.ServerVersion,
			ProtocolVersion: paired.ProtocolVersion,
			ContractVersion: paired.ContractVersion,
		},
		serverInfoFromHeaders(response.Header),
	)
	identityID, err := nexusidentity.NewID()
	if err != nil {
		return Identity{}, err
	}
	identity := Identity{
		ID: identityID, Alias: strings.TrimSpace(options.Alias),
		Endpoint: endpoint, WebSocketEndpoint: webSocketEndpoint,
		NodeID: paired.Node.ID, DeviceID: deviceID, DeviceToken: paired.DeviceToken,
		ServerEdition:   serverInfo.Edition,
		ServerVersion:   serverInfo.Version,
		ProtocolVersion: serverInfo.ProtocolVersion,
		ContractVersion: serverInfo.ContractVersion,
	}
	store, err := loadStore(agentDockHome)
	if err != nil {
		return Identity{}, err
	}
	store, _ = nexusidentity.Upsert(store, identity)
	// 同一 endpoint 再次配对会沿用原身份 ID，条目以 endpoint 为准取回。
	stored, ok := store.FindByEndpoint(identity.Endpoint)
	if !ok {
		stored, ok = store.Find(identity.ID)
	}
	if !ok {
		return Identity{}, errors.New("保存 NexusDock 配对身份失败")
	}
	store, err = nexusidentity.SetActive(store, stored.ID)
	if err != nil {
		return Identity{}, err
	}
	if err := nexusidentity.Save(nexusidentity.Path(agentDockHome), store); err != nil {
		return Identity{}, err
	}
	return stored, nil
}

// LoadAll 返回全部已配对的 nexus 身份。文件不存在时返回 os.ErrNotExist。
func LoadAll(agentDockHome string) ([]Identity, error) {
	store, err := nexusidentity.Load(nexusidentity.Path(agentDockHome))
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return store.Identities, nil
}

// LoadActive 返回默认 nexus 身份。没有默认身份时返回 os.ErrNotExist。
func LoadActive(agentDockHome string) (Identity, error) {
	store, err := nexusidentity.Load(nexusidentity.Path(agentDockHome))
	if errors.Is(err, os.ErrNotExist) {
		return Identity{}, os.ErrNotExist
	}
	if err != nil {
		return Identity{}, err
	}
	identity, ok := store.ActiveIdentity()
	if !ok {
		return Identity{}, os.ErrNotExist
	}
	return identity, nil
}

// ReadStatus 返回全部 nexus 的状态列表，含默认标记与连接状态。
// 连接状态取自进程级注册表：注册表里没有该身份时视为未连接。
func ReadStatus(agentDockHome string) (Status, error) {
	store, err := nexusidentity.Load(nexusidentity.Path(agentDockHome))
	if errors.Is(err, os.ErrNotExist) {
		return Status{Version: nexusidentity.StoreVersion, Nexus: []NexusStatus{}}, nil
	}
	if err != nil {
		return Status{}, err
	}
	connected := connectedIdentities()
	status := Status{
		Version: nexusidentity.StoreVersion,
		Active:  store.Active,
		Count:   len(store.Identities),
		Paired:  len(store.Identities) > 0,
		Nexus:   []NexusStatus{},
	}
	for _, identity := range store.Identities {
		info := identity.ServerInfo()
		status.Nexus = append(status.Nexus, NexusStatus{
			ID:                identity.ID,
			Alias:             identity.Alias,
			Endpoint:          identity.Endpoint,
			NodeID:            identity.NodeID,
			DeviceID:          identity.DeviceID,
			DeviceTokenStored: strings.TrimSpace(identity.DeviceToken) != "",
			ServerEdition:     info.Edition,
			ServerVersion:     info.Version,
			ProtocolVersion:   info.ProtocolVersion,
			ContractVersion:   info.ContractVersion,
			IsWorkers:         info.IsWorkers(),
			Active:            identity.ID == store.Active,
			Connected:         connected[identity.ID],
		})
	}
	if active, ok := store.ActiveIdentity(); ok {
		info := active.ServerInfo()
		status.Endpoint = active.Endpoint
		status.NodeID = active.NodeID
		status.DeviceID = active.DeviceID
		status.DeviceTokenStored = strings.TrimSpace(active.DeviceToken) != ""
		status.ServerEdition = info.Edition
		status.ServerVersion = info.Version
		status.ProtocolVersion = info.ProtocolVersion
		status.ContractVersion = info.ContractVersion
		status.IsWorkers = info.IsWorkers()
	}
	return status, nil
}

// Unpair 解除一条 nexus 绑定。解掉默认 nexus 时，剩下的第一条自动成为默认。
func Unpair(agentDockHome, id string) (nexusidentity.Store, error) {
	store, err := loadStore(agentDockHome)
	if err != nil {
		return nexusidentity.Store{}, err
	}
	target, ok := resolveIdentityID(store, id)
	if !ok {
		return nexusidentity.Store{}, fmt.Errorf("未找到要解绑的 NexusDock 身份 %s", id)
	}
	updated, ok := nexusidentity.Remove(store, target)
	if !ok {
		return nexusidentity.Store{}, fmt.Errorf("未找到要解绑的 NexusDock 身份 %s", id)
	}
	if err := nexusidentity.Save(nexusidentity.Path(agentDockHome), updated); err != nil {
		return nexusidentity.Store{}, err
	}
	return updated, nil
}

// SetActive 把指定身份设为默认 nexus。
func SetActive(agentDockHome, id string) (nexusidentity.Store, error) {
	store, err := loadStore(agentDockHome)
	if err != nil {
		return nexusidentity.Store{}, err
	}
	target, ok := resolveIdentityID(store, id)
	if !ok {
		return nexusidentity.Store{}, fmt.Errorf("未找到 NexusDock 身份 %s", id)
	}
	updated, err := nexusidentity.SetActive(store, target)
	if err != nil {
		return nexusidentity.Store{}, err
	}
	if err := nexusidentity.Save(nexusidentity.Path(agentDockHome), updated); err != nil {
		return nexusidentity.Store{}, err
	}
	return updated, nil
}

// resolveIdentityID 在凭据文件里按 id 解析身份，返回存储用的身份 ID。
// 凭据文件尚未升级到 v2 时，条目没有自带 id：本包用 endpoint 的 sha256 派生，
// 桌面端用 endpoint+node_id 的 FNV-1a 派生同一个用途的 id。两端算法不同，
// 同一条记录会出现两个 id；这里额外接受界面侧的派生值，避免解绑与切默认
// 因为 id 不同而失败。
func resolveIdentityID(store nexusidentity.Store, id string) (string, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false
	}
	if _, ok := store.Find(id); ok {
		return id, true
	}
	for _, identity := range store.Identities {
		if frontendDerivedID(identity.Endpoint, identity.NodeID) == id {
			return identity.ID, true
		}
	}
	return "", false
}

// frontendDerivedID 复刻桌面端从 endpoint+node_id 派生展示 id 的算法，
// 只用于识别界面侧给出的 id，不作为存储用的身份 ID。
func frontendDerivedID(endpoint, nodeID string) string {
	hash := uint64(14695981039346656037)
	for _, b := range []byte(strings.TrimSpace(endpoint) + "|" + strings.TrimSpace(nodeID)) {
		hash ^= uint64(b)
		hash *= 1099511628211
	}
	hex := strconv.FormatUint(hash, 16)
	padded := strings.Repeat("0", max(0, nexusIDHexLength-len(hex))) + hex
	return "nx_" + padded[len(padded)-nexusIDHexLength:]
}

// loadStore 读取凭据文件；没有配对记录时返回空 Store 而不是错误。
func loadStore(agentDockHome string) (nexusidentity.Store, error) {
	store, err := nexusidentity.Load(nexusidentity.Path(agentDockHome))
	if errors.Is(err, os.ErrNotExist) {
		return nexusidentity.Store{Version: nexusidentity.StoreVersion, Identities: []nexusidentity.Identity{}}, nil
	}
	if err != nil {
		return nexusidentity.Store{}, err
	}
	return store, nil
}

// connectedIdentities 返回进程级注册表里已连接的身份集合。
func connectedIdentities() map[string]bool {
	connected := map[string]bool{}
	for _, entry := range nexusstate.DefaultRegistry().Snapshot() {
		if entry.Connected {
			connected[entry.ID] = true
		}
	}
	return connected
}

func normalizeEndpoint(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("NexusDock endpoint 必须是绝对 HTTP(S) 地址")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	switch strings.ToLower(parsed.Scheme) {
	case "https":
	case "http":
		host := parsed.Hostname()
		if host != "localhost" && net.ParseIP(host) == nil {
			return "", errors.New("公网 NexusDock endpoint 必须使用 HTTPS")
		}
		if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
			return "", errors.New("公网 NexusDock endpoint 必须使用 HTTPS")
		}
	default:
		return "", errors.New("NexusDock endpoint 必须使用 HTTPS；本机开发可使用 HTTP")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func newDeviceID() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("生成 AgentDock 设备 ID: %w", err)
	}
	return "device_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

func serverInfoFromHeaders(h http.Header) ServerInfo {
	if h == nil {
		return ServerInfo{}
	}
	return ServerInfo{
		Edition:         h.Get(HeaderNexusEdition),
		Version:         h.Get(HeaderNexusVersion),
		ProtocolVersion: h.Get(HeaderNexusProtocolVersion),
		ContractVersion: h.Get(HeaderNexusContractVersion),
	}.Normalize()
}

func mergeServerInfo(sources ...ServerInfo) ServerInfo {
	var merged ServerInfo
	for _, raw := range sources {
		s := raw.Normalize()
		if merged.Edition == "" {
			merged.Edition = s.Edition
		}
		if merged.Version == "" {
			merged.Version = s.Version
		}
		if merged.ProtocolVersion == "" {
			merged.ProtocolVersion = s.ProtocolVersion
		}
		if merged.ContractVersion == "" {
			merged.ContractVersion = s.ContractVersion
		}
	}
	return merged
}
