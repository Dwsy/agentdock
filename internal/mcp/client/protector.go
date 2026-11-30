package client

import "context"

// ArgumentProtector masks outbound MCP tool arguments and restores the result.
// It is the single seam that keeps privacy wiring out of this package: the app
// injects an implementation over manualllm, tests use a fake.
//
// Call flow for an outbound call:
//
//	masked, restore, err := protector.MaskArgs(ctx, server, tool, args)
//	// err != nil ⇒ the call must fail closed: do not reach the remote server.
//	result, err := remote.CallTool(ctx, tool, masked)
//	out := restore(result)
//
// MaskArgs must never mask the server name, tool name or JSON keys. restore
// must always be safe to call, even when there is nothing to restore.
type ArgumentProtector interface {
	MaskArgs(ctx context.Context, server, tool string, args map[string]any) (map[string]any, func(result map[string]any) map[string]any, error)
}

// SetArgumentProtector installs (or with nil, removes) the outbound protector.
func (m *Manager) SetArgumentProtector(protector ArgumentProtector) {
	m.protectorMu.Lock()
	m.protector = protector
	m.protectorMu.Unlock()
}
