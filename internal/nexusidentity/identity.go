// Package nexusidentity 管理本机与多个 NexusDock 的配对身份。
//
// 凭据文件 <AGENTDOCK_HOME>/nexus/device.json 从 v1 的单条身份升级为 v2：
// identities 数组保存全部链接，active 指针指向默认 nexus。v1 文件按兼容规则
// 读成单元素列表，其身份 ID 由 endpoint 的 sha256 派生，保证多次读取一致；
// 任何写操作（配对、解绑、切换默认）都会把文件升级写成 v2。
//
// 本包不依赖 internal/app：app 需要读取默认身份来调用 Nexus，
// 反向依赖会形成循环依赖。
package nexusidentity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
)

const (
	// StoreVersion 是当前凭据文件的格式版本。
	StoreVersion = 2
	// IDPrefix 是身份 ID 的固定前缀。
	IDPrefix = "nx_"
	// idHexLength 是身份 ID 里随机十六进制字符的位数。
	idHexLength = 12
	// EditionWorkers 是 Cloudflare Workers 版 NexusDock 的标识。
	EditionWorkers = "workers"
	// maxServerTokenBytes 限制对端上报的版本标识长度，避免异常响应撑爆内存。
	maxServerTokenBytes = 64
)

// Identity 是一条 NexusDock 配对身份。
type Identity struct {
	ID                string `json:"id"`
	Alias             string `json:"alias"`
	Endpoint          string `json:"endpoint"`
	WebSocketEndpoint string `json:"websocket_endpoint"`
	NodeID            string `json:"node_id"`
	DeviceID          string `json:"device_id"`
	DeviceToken       string `json:"device_token"`
	ServerEdition     string `json:"server_edition"`
	ServerVersion     string `json:"server_version"`
	ProtocolVersion   string `json:"protocol_version"`
	ContractVersion   string `json:"contract_version"`
}

// Store 是凭据文件的内容：全部身份加上默认身份指针。
type Store struct {
	Version    int        `json:"version"`
	Active     string     `json:"active"`
	Identities []Identity `json:"identities"`
}

// ServerInfo 描述对端 NexusDock 服务端的发行形态与协议版本。
type ServerInfo struct {
	Edition         string `json:"server_edition,omitempty"`
	Version         string `json:"server_version,omitempty"`
	ProtocolVersion string `json:"protocol_version,omitempty"`
	ContractVersion string `json:"contract_version,omitempty"`
}

// IsWorkers 报告对端是否显式标识为 Cloudflare Workers 版 NexusDock。
func (s ServerInfo) IsWorkers() bool {
	return strings.EqualFold(strings.TrimSpace(s.Edition), EditionWorkers)
}

// Normalize 清理对端上报的版本标识：去空白、去控制字符、限长。
func (s ServerInfo) Normalize() ServerInfo {
	return ServerInfo{
		Edition:         normalizeServerToken(s.Edition),
		Version:         normalizeServerToken(s.Version),
		ProtocolVersion: normalizeServerToken(s.ProtocolVersion),
		ContractVersion: normalizeServerToken(s.ContractVersion),
	}
}

// ServerInfo 返回身份中持久化记录的服务端版本元数据。
func (i Identity) ServerInfo() ServerInfo {
	return ServerInfo{
		Edition:         i.ServerEdition,
		Version:         i.ServerVersion,
		ProtocolVersion: i.ProtocolVersion,
		ContractVersion: i.ContractVersion,
	}.Normalize()
}

// Path 返回凭据文件路径。
func Path(agentDockHome string) string {
	return filepath.Join(agentDockHome, "nexus", "device.json")
}

// Load 读取凭据文件。文件不存在时返回空 Store 与 os.ErrNotExist。
// v1 单条身份文件按兼容规则读成单元素列表，返回的 Store 一律是 v2 形态。
func Load(path string) (Store, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Store{}, os.ErrNotExist
	}
	if err != nil {
		return Store{}, fmt.Errorf("读取 NexusDock 设备身份: %w", err)
	}
	var raw rawFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return Store{}, fmt.Errorf("解析 NexusDock 设备身份: %w", err)
	}
	return raw.store()
}

// Save 原子写回凭据文件，权限 0600，始终写成 v2。
func Save(path string, s Store) error {
	store := s
	store.Version = StoreVersion
	if store.Identities == nil {
		store.Identities = []Identity{}
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("编码 NexusDock 设备身份: %w", err)
	}
	data = append(data, '\n')
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return fmt.Errorf("保存 NexusDock 设备身份: %w", err)
	}
	owner, hasOwner := detectInheritedOwner(path)
	if hasOwner {
		if err := applyInheritedOwner(path, owner); err != nil {
			return fmt.Errorf("同步 NexusDock 设备身份目录属主: %w", err)
		}
	}
	return nil
}

// ActiveIdentity 返回当前默认 nexus 身份。
func (s Store) ActiveIdentity() (Identity, bool) {
	if strings.TrimSpace(s.Active) == "" {
		return Identity{}, false
	}
	return s.Find(s.Active)
}

// Credentials 是默认 nexus 的传输凭据。
// 资源库等单地址功能只需要这三项，不必读整条身份。
type Credentials struct {
	Endpoint    string
	NodeID      string
	DeviceToken string
}

// ActiveCredentials 返回默认 nexus 的传输凭据。
func (s Store) ActiveCredentials() (Credentials, bool) {
	identity, ok := s.ActiveIdentity()
	if !ok {
		return Credentials{}, false
	}
	return Credentials{
		Endpoint:    identity.Endpoint,
		NodeID:      identity.NodeID,
		DeviceToken: identity.DeviceToken,
	}, true
}

// Find 按身份 ID 查找一条身份。
func (s Store) Find(id string) (Identity, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Identity{}, false
	}
	for _, identity := range s.Identities {
		if identity.ID == id {
			return identity, true
		}
	}
	return Identity{}, false
}

// FindByEndpoint 按 endpoint 查找一条身份。
func (s Store) FindByEndpoint(endpoint string) (Identity, bool) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return Identity{}, false
	}
	for _, identity := range s.Identities {
		if strings.TrimSpace(identity.Endpoint) == endpoint {
			return identity, true
		}
	}
	return Identity{}, false
}

// Upsert 写入一条身份：同一 endpoint 已存在时覆盖原条目，保留原 ID 与别名，
// 刷新节点身份、设备凭据与服务端版本信息；返回新 Store 与是否发生替换。
func Upsert(s Store, identity Identity) (Store, bool) {
	merged := identity
	merged.ID = strings.TrimSpace(merged.ID)
	merged.Alias = strings.TrimSpace(merged.Alias)
	if merged.ID == "" {
		merged.ID = deriveID(merged.Endpoint)
	}
	updated := s
	updated.Identities = append([]Identity(nil), s.Identities...)
	for index, existing := range updated.Identities {
		if strings.TrimSpace(existing.Endpoint) == strings.TrimSpace(merged.Endpoint) || existing.ID == merged.ID {
			entry := merged
			entry.ID = existing.ID
			entry.Alias = mergeAlias(existing.Alias, merged.Alias)
			updated.Identities[index] = entry
			return updated, true
		}
	}
	updated.Identities = append(updated.Identities, merged)
	return updated, false
}

// Remove 删除一条身份；若删掉的正是默认 nexus，剩下的第一条自动成为默认。
func Remove(s Store, id string) (Store, bool) {
	id = strings.TrimSpace(id)
	updated := s
	updated.Identities = append([]Identity(nil), s.Identities...)
	index := -1
	for position, identity := range updated.Identities {
		if identity.ID == id {
			index = position
			break
		}
	}
	if index < 0 {
		return s, false
	}
	updated.Identities = append(updated.Identities[:index], updated.Identities[index+1:]...)
	if updated.Active == id {
		updated.Active = ""
		if len(updated.Identities) > 0 {
			updated.Active = updated.Identities[0].ID
		}
	}
	return updated, true
}

// SetActive 把指定身份设为默认 nexus；身份不存在时返回错误。
func SetActive(s Store, id string) (Store, error) {
	id = strings.TrimSpace(id)
	if _, ok := s.Find(id); !ok {
		return s, fmt.Errorf("未找到 NexusDock 身份 %s", id)
	}
	updated := s
	updated.Active = id
	return updated, nil
}

// NewID 生成一个新的身份 ID：nx_ 加 12 位小写十六进制。
func NewID() (string, error) {
	raw := make([]byte, idHexLength/2)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("生成 NexusDock 身份 ID: %w", err)
	}
	return IDPrefix + hex.EncodeToString(raw), nil
}

// deriveID 由 endpoint 派生稳定身份 ID。v1 文件没有身份 ID，
// 用 endpoint 的哈希补一个，保证同一个文件多次读到的 ID 始终一致。
func deriveID(endpoint string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(endpoint)))
	return IDPrefix + hex.EncodeToString(sum[:])[:idHexLength]
}

// mergeAlias 保留原有别名；调用方显式给出新别名时以新别名为准。
func mergeAlias(existing, incoming string) string {
	if strings.TrimSpace(incoming) != "" {
		return strings.TrimSpace(incoming)
	}
	return strings.TrimSpace(existing)
}

// rawFile 同时容纳 v1 的单值字段与 v2 的 identities 数组。
type rawFile struct {
	Version    int        `json:"version"`
	Active     string     `json:"active"`
	Identities []Identity `json:"identities"`

	Endpoint          string `json:"endpoint"`
	WebSocketEndpoint string `json:"websocket_endpoint"`
	NodeID            string `json:"node_id"`
	DeviceID          string `json:"device_id"`
	DeviceToken       string `json:"device_token"`
	ServerEdition     string `json:"server_edition"`
	ServerVersion     string `json:"server_version"`
	ProtocolVersion   string `json:"protocol_version"`
	ContractVersion   string `json:"contract_version"`
}

// store 把读到的原始 JSON 归一成 v2 Store。
func (r rawFile) store() (Store, error) {
	if r.Version >= StoreVersion || len(r.Identities) > 0 {
		store := Store{
			Version:    StoreVersion,
			Active:     strings.TrimSpace(r.Active),
			Identities: r.Identities,
		}
		if store.Identities == nil {
			store.Identities = []Identity{}
		}
		for _, identity := range store.Identities {
			if err := identity.validate(); err != nil {
				return Store{}, err
			}
		}
		if store.Active == "" && len(store.Identities) > 0 {
			store.Active = store.Identities[0].ID
		}
		return store, nil
	}
	if strings.TrimSpace(r.Endpoint) == "" && strings.TrimSpace(r.NodeID) == "" &&
		strings.TrimSpace(r.DeviceID) == "" && strings.TrimSpace(r.DeviceToken) == "" {
		return Store{Version: StoreVersion, Identities: []Identity{}}, nil
	}
	identity := Identity{
		ID:                deriveID(r.Endpoint),
		Endpoint:          strings.TrimSpace(r.Endpoint),
		WebSocketEndpoint: strings.TrimSpace(r.WebSocketEndpoint),
		NodeID:            strings.TrimSpace(r.NodeID),
		DeviceID:          strings.TrimSpace(r.DeviceID),
		DeviceToken:       strings.TrimSpace(r.DeviceToken),
		ServerEdition:     r.ServerEdition,
		ServerVersion:     r.ServerVersion,
		ProtocolVersion:   r.ProtocolVersion,
		ContractVersion:   r.ContractVersion,
	}
	if err := identity.validate(); err != nil {
		return Store{}, err
	}
	return Store{
		Version:    StoreVersion,
		Active:     identity.ID,
		Identities: []Identity{identity},
	}, nil
}

// validate 检查一条身份是否具备连接所需的最小字段。
func (i Identity) validate() error {
	if strings.TrimSpace(i.Endpoint) == "" || strings.TrimSpace(i.NodeID) == "" ||
		strings.TrimSpace(i.DeviceID) == "" || strings.TrimSpace(i.DeviceToken) == "" {
		return errors.New("NexusDock 设备身份文件无效")
	}
	return nil
}

// normalizeServerToken 清理对端上报的版本标识。
func normalizeServerToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value)
	cleaned = strings.TrimSpace(cleaned)
	if len(cleaned) <= maxServerTokenBytes {
		return cleaned
	}
	cut := maxServerTokenBytes
	for cut > 0 && !utf8.ValidString(cleaned[:cut]) {
		cut--
	}
	return cleaned[:cut]
}
