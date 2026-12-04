package manualllm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// PrivacyBridge protects the tool boundaries where a local tool's result is
// handed to a caller that is not the local model: the NexusBridge WebSocket
// back to the remote console, and the /mcp server endpoint this process
// exposes to any connected MCP client. Unlike PrivacyProtector (which masks
// outbound MCP arguments before they reach a remote server), the sensitive
// direction here is *outbound result*: read_file contents, bash output and
// search_text hits can carry secrets and personal data.
//
// Each boundary shares one encrypted session mapping per tool, with two halves:
//
//   - MaskResult masks every string leaf of a tool result before it leaves the
//     process, recording placeholder→original into the session.
//   - RestoreArgs turns any placeholder the caller sends back in a later tool
//     call into its original, so multi-step tool chains keep working.
//
// A stable session ID derived from the tool name keeps a tool's results and
// arguments on the same mapping without letting different tools share one.
// Boundaries never share a mapping either: a placeholder minted for the remote
// console must not restore in a local MCP call, or two different callers would
// see each other's originals.
type PrivacyBridge struct {
	privacy *privacyService
}

// PrivacyBridge returns the broker's NexusBridge protector, or nil when the
// privacy service is not configured. Callers treat nil as "no protection".
func (b *Broker) PrivacyBridge() *PrivacyBridge {
	if b == nil || b.privacy == nil {
		return nil
	}
	return &PrivacyBridge{privacy: b.privacy}
}

// nexusPrivacySessionID derives a stable session ID from a tool name so a
// tool's masked results and restored arguments share one mapping, across
// process restarts, without crossing into another tool's mapping.
func nexusPrivacySessionID(tool string) string {
	sum := sha256.Sum256([]byte("nexus\x00" + tool))
	return "nexus-" + hex.EncodeToString(sum[:8])
}

// mcpServerSessionPrefix names every session file of the /mcp server boundary.
// It is deliberately distinct from the Nexus one: the two boundaries mask the
// same tool names but must not share a mapping, or a placeholder minted for a
// remote console call would restore in a local MCP call, and vice versa.
const mcpServerSessionPrefix = "mcp-server-"

// mcpServerPrivacySessionID derives a stable per-tool session ID for the /mcp
// server boundary. Masking keys its records by tool, so the console ledger and
// the encrypted mapping stay readable per tool.
func mcpServerPrivacySessionID(tool string) string {
	sum := sha256.Sum256([]byte(mcpServerSessionPrefix + "\x00" + tool))
	return mcpServerSessionPrefix + hex.EncodeToString(sum[:8])
}

// privacyBoundary names one tool boundary that masks results and restores
// arguments: the record's Agent label plus how its per-tool session is keyed.
type privacyBoundary struct {
	agent     string
	sessionID func(tool string) string
}

var (
	// nexusBoundary is the WebSocket bridge back to the remote NexusDock console.
	nexusBoundary = privacyBoundary{agent: "nexus", sessionID: nexusPrivacySessionID}
	// mcpServerBoundary is AgentDock acting as an MCP server (/mcp): a local
	// tool result goes to whatever client is connected, and that client may
	// echo an earlier placeholder back in a later call's arguments.
	mcpServerBoundary = privacyBoundary{agent: "mcp-server", sessionID: mcpServerPrivacySessionID}
)

func (p *PrivacyBridge) ready() bool {
	return p != nil && p.privacy != nil && filepath.IsAbs(p.privacy.dir) && p.privacy.ctx.Err() == nil
}

func (p *PrivacyBridge) enabled() bool {
	return p.ready() && p.privacy.currentSettings().Enabled
}

// MaskResult masks the string leaves of a tool result before it leaves the
// node for the remote console. It writes placeholder→original into the tool's
// encrypted session so a later RestoreArgs can reverse it.
//
// On any detection/storage failure it fails closed: it returns an error and
// the caller must not send the raw result to the console. The tool name and
// every JSON key are left untouched; only string values are masked.
func (p *PrivacyBridge) MaskResult(ctx context.Context, tool string, result map[string]any) (map[string]any, error) {
	return p.maskResult(ctx, nexusBoundary, tool, result)
}

// MaskServerResult is MaskResult for the /mcp server boundary: the caller is
// whatever MCP client is connected to this process, not the remote console.
// It returns the same fail-closed error, and leaves the choice between
// degrading and failing the call to the caller.
func (p *PrivacyBridge) MaskServerResult(ctx context.Context, tool string, result map[string]any) (map[string]any, error) {
	return p.maskResult(ctx, mcpServerBoundary, tool, result)
}

func (p *PrivacyBridge) maskResult(ctx context.Context, boundary privacyBoundary, tool string, result map[string]any) (map[string]any, error) {
	if !p.enabled() || result == nil {
		return result, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.privacy.ctx, cancel)
	defer stop()

	var fields []*string
	staged, err := mcpStageStrings(result, &fields)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return result, nil
	}
	id := boundary.sessionID(tool)
	settings := p.privacy.currentSettings()
	if _, err := p.privacy.maskFields(ctx, settings, id, privacyRecordMeta{
		Agent: boundary.agent, Session: id, Tool: tool,
	}, fields); err != nil {
		return nil, err
	}
	masked, ok := mcpUnstageStrings(staged).(map[string]any)
	if !ok {
		return nil, errPrivacy
	}
	return masked, nil
}

// MaskErrorFields masks a failed tool call's error message and detail values
// before they are sent back to the console. Tool errors commonly embed command
// output or file contents, which can carry the same secrets as a successful
// result. As with MaskResult it fails closed: on any detection/storage error
// it returns an error and the caller must send a sanitised error instead.
// The message and every detail key are handled as values; keys are untouched.
func (p *PrivacyBridge) MaskErrorFields(ctx context.Context, tool string, message string, details map[string]any) (string, map[string]any, error) {
	return p.maskErrorFields(ctx, nexusBoundary, tool, message, details)
}

// MaskServerErrorFields is MaskErrorFields for the /mcp server boundary. A
// failed tool call's error and details carry the same command output and file
// contents as a successful result, so they need the same treatment.
func (p *PrivacyBridge) MaskServerErrorFields(ctx context.Context, tool string, message string, details map[string]any) (string, map[string]any, error) {
	return p.maskErrorFields(ctx, mcpServerBoundary, tool, message, details)
}

func (p *PrivacyBridge) maskErrorFields(ctx context.Context, boundary privacyBoundary, tool string, message string, details map[string]any) (string, map[string]any, error) {
	if !p.enabled() {
		return message, details, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.privacy.ctx, cancel)
	defer stop()

	// Wrap the message and every string leaf of details in one staged tree so
	// a single detection pass covers both and writes one session mapping.
	root := map[string]any{"message": message, "details": details}
	var fields []*string
	staged, err := mcpStageStrings(root, &fields)
	if err != nil {
		return "", nil, err
	}
	if len(fields) == 0 {
		return message, details, nil
	}
	id := boundary.sessionID(tool)
	settings := p.privacy.currentSettings()
	if _, err := p.privacy.maskFields(ctx, settings, id, privacyRecordMeta{
		Agent: boundary.agent, Session: id, Tool: tool,
	}, fields); err != nil {
		return "", nil, err
	}
	masked, ok := mcpUnstageStrings(staged).(map[string]any)
	if !ok {
		return "", nil, errPrivacy
	}
	maskedMessage, _ := masked["message"].(string)
	maskedDetails, _ := masked["details"].(map[string]any)
	return maskedMessage, maskedDetails, nil
}

// RestoreArgs reverses any placeholders in a tool call's arguments that this
// bridge previously minted for the same tool. It reads the tool's encrypted
// session mapping; when there is none, or masking is off, it is a no-op.
//
// A missing or corrupt mapping is not an error here: a placeholder the bridge
// never minted must be passed through as-is rather than blocking the call.
func (p *PrivacyBridge) RestoreArgs(ctx context.Context, tool string, args map[string]any) map[string]any {
	return p.restoreArgs(ctx, nexusBoundary, tool, args)
}

// RestoreServerArgs is RestoreArgs for the /mcp server boundary. An MCP client
// commonly copies a value out of one tool's result into the next call's
// arguments — read_file content into file_edit, a path into bash — so a
// placeholder left unmasked would be written to disk as literal text.
//
// It looks the mapping up across every session of this boundary rather than
// only the calling tool's own session, unlike RestoreArgs: masking still mints
// placeholders under a per-tool session (so the console ledger stays per-tool),
// but the value that flows from read_file into a file_edit argument has to be
// restored, and the placeholder for one original is the same token in either
// session — the token is derived from the value and the global key alone.
// Cross-boundary lookup stays impossible because the scan is prefix-scoped: a
// placeholder minted for the Nexus console or the outbound MCP protector is
// never visible here.
//
// It never errors: a placeholder this boundary never minted passes through
// as-is and the tool fails on it naturally, which is far better than refusing
// every /mcp call whose arguments merely look like a marker.
func (p *PrivacyBridge) RestoreServerArgs(ctx context.Context, tool string, args map[string]any) map[string]any {
	if !p.enabled() || args == nil {
		return args
	}
	originals := p.loadSessionOriginals(ctx, mcpServerPrivacySessionID(tool))
	if len(originals) == 0 {
		originals = p.loadBoundaryOriginals(ctx, mcpServerSessionPrefix)
	} else {
		// The calling tool's own session is only part of the boundary: a value
		// that reached the client through another tool still has to restore.
		for token, original := range p.loadBoundaryOriginals(ctx, mcpServerSessionPrefix) {
			if _, ok := originals[token]; !ok {
				originals[token] = original
			}
		}
	}
	if len(originals) == 0 {
		return args
	}
	restored, ok := mcpRestoreStrings(args, originals).(map[string]any)
	if !ok {
		return args
	}
	return restored
}

func (p *PrivacyBridge) restoreArgs(ctx context.Context, boundary privacyBoundary, tool string, args map[string]any) map[string]any {
	if !p.enabled() || args == nil {
		return args
	}
	originals := p.loadSessionOriginals(ctx, boundary.sessionID(tool))
	if len(originals) == 0 {
		return args
	}
	restored, ok := mcpRestoreStrings(args, originals).(map[string]any)
	if !ok {
		return args
	}
	return restored
}

// loadBoundaryOriginals merges the placeholder→original mappings of every
// session of one boundary whose ID starts with prefix. It is what lets a value
// a client read from one tool be restored in another tool's arguments without
// making the Nexus and /mcp mappings visible to each other. An unreadable
// session is skipped: restore is best-effort by design.
func (p *PrivacyBridge) loadBoundaryOriginals(ctx context.Context, prefix string) map[string]string {
	wrapping, err := p.privacy.sessionCipher(ctx)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(p.privacy.dir, "sessions"))
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) != ".json" || !strings.HasPrefix(name, prefix) {
			continue
		}
		path := filepath.Join(p.privacy.dir, "sessions", name)
		session, _, err := p.privacy.loadSession(path, wrapping)
		if err != nil {
			continue
		}
		for token, original := range session.Originals {
			out[token] = original
		}
	}
	return out
}

// loadSessionOriginals reads one session's placeholder→original mapping from
// the encrypted store. A missing session is an empty map; a corrupt one is
// also treated as empty so a bad file cannot block tool calls.
func (p *PrivacyBridge) loadSessionOriginals(ctx context.Context, id string) map[string]string {
	wrapping, err := p.privacy.sessionCipher(ctx)
	if err != nil {
		return nil
	}
	path := filepath.Join(p.privacy.dir, "sessions", id+".json")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	session, _, err := p.privacy.loadSession(path, wrapping)
	if err != nil {
		return nil
	}
	return session.Originals
}
