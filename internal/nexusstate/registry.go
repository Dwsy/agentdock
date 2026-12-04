// Package nexusstate 维护进程级的 NexusDock 连接状态注册表。
//
// 每条已配对的 nexus 在 bridge 里各连各的，连接状态按身份 ID 记录；
// Runtime API 与桌面控制端从这里读聚合视图：任意一条已连接即视为已连接。
package nexusstate

import (
	"sort"
	"strings"
	"sync"

	"github.com/uvwt/agentdock/internal/nexusidentity"
)

// ServerInfo 与身份包同源：对端服务端的发行形态与协议版本。
type ServerInfo = nexusidentity.ServerInfo

// Entry 是一条 nexus 的连接状态快照。
type Entry struct {
	ID              string
	Endpoint        string
	DeviceID        string
	Connected       bool
	ServerEdition   string
	ServerVersion   string
	ProtocolVersion string
	ContractVersion string
}

// Registry 保存全部 nexus 的连接状态。
type Registry struct {
	mu      sync.RWMutex
	entries map[string]Entry
}

// NewRegistry 创建一个独立注册表。测试与多实例场景用它隔离状态。
func NewRegistry() *Registry {
	return &Registry{entries: make(map[string]Entry)}
}

// defaultRegistry 是进程级单例：bridge 写入，Runtime API 读取。
var defaultRegistry = NewRegistry()

// DefaultRegistry 返回进程级单例注册表。
func DefaultRegistry() *Registry {
	return defaultRegistry
}

// SetConnected 记录一条 nexus 的连接状态。断开时清空对端版本标识。
func (r *Registry) SetConnected(id, endpoint string, connected bool) {
	if r == nil {
		return
	}
	key := registryKey(id, endpoint)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.entryLocked(key)
	entry.ID = strings.TrimSpace(id)
	entry.Endpoint = endpoint
	entry.Connected = connected
	if !connected {
		entry.DeviceID = ""
		entry.ServerEdition = ""
		entry.ServerVersion = ""
		entry.ProtocolVersion = ""
		entry.ContractVersion = ""
	}
	r.entries[key] = entry
}

// SetConnectedServer 记录已完成握手的设备与服务端版本。
func (r *Registry) SetConnectedServer(id, endpoint, deviceID string, info ServerInfo) {
	if r == nil {
		return
	}
	key := registryKey(id, endpoint)
	if key == "" {
		return
	}
	normalized := info.Normalize()
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.entryLocked(key)
	entry.ID = strings.TrimSpace(id)
	entry.Endpoint = endpoint
	entry.DeviceID = deviceID
	entry.Connected = true
	entry.ServerEdition = normalized.Edition
	entry.ServerVersion = normalized.Version
	entry.ProtocolVersion = normalized.ProtocolVersion
	entry.ContractVersion = normalized.ContractVersion
	r.entries[key] = entry
}

// Remove 移除已经停止的客户端对应的状态条目。
func (r *Registry) Remove(id, endpoint string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, registryKey(id, endpoint))
}

// Snapshot 返回全部 nexus 的连接状态，按身份 ID 排序保证输出稳定。
func (r *Registry) Snapshot() []Entry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries
}

// Connected 报告是否有任意一条 nexus 已连接。
func (r *Registry) Connected() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, entry := range r.entries {
		if entry.Connected {
			return true
		}
	}
	return false
}

// entryLocked 返回指定键的状态条目，调用方必须持有写锁。
func (r *Registry) entryLocked(key string) Entry {
	if r.entries == nil {
		r.entries = make(map[string]Entry)
	}
	return r.entries[key]
}

// registryKey 优先用身份 ID 作为键；没有 ID 时退回 endpoint，
// 保证缺少身份 ID 的连接状态仍能被追踪。
func registryKey(id, endpoint string) string {
	if trimmed := strings.TrimSpace(id); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(endpoint)
}
