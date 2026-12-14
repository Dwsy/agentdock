package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ArtifactRelayPartLimit bounds data in one relay call. The total is still the
// same 20 MiB as the dashboard upload.
const ArtifactRelayPartLimit = 256 << 10
const artifactRelaySlots = 3
const artifactRelayTTL = 3 * time.Minute

// ArtifactRelayInput is only accepted over an authenticated Nexus connection.
type ArtifactRelayInput struct {
	Action   string `json:"action"`
	UploadID string `json:"upload_id,omitempty"`
	Filename string `json:"filename,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Size     int    `json:"size_bytes,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	Data     []byte `json:"data_base64,omitempty"`
}

type artifactRelayUpload struct {
	owner, filename, mime string
	size                  int
	data                  []byte
	sha                   string
	timer                 *time.Timer
}

type artifactRelayState struct {
	sync.Mutex
	closed bool
	active map[string]*artifactRelayUpload
}

func (s *artifactRelayState) close() {
	s.Lock()
	defer s.Unlock()
	s.closed = true
	for id, upload := range s.active {
		upload.timer.Stop()
		delete(s.active, id)
	}
}

// RuntimeArtifactRelay stages bounded chunks in Core memory, then publishes a
// local file only after validating the total size and checksum. Nothing is
// persisted until commit; a disconnect cannot leave a partial artifact.
func (r *Runtime) RuntimeArtifactRelay(ctx context.Context, owner string, in ArtifactRelayInput) (Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner == "" {
		return nil, toolError("NEXUS_RELAY_AUTH_REQUIRED", "an authenticated Nexus connection is required", "validation")
	}
	state := &r.artifactRelay
	state.Lock()
	defer state.Unlock()
	if state.closed {
		return nil, toolError("NEXUS_RELAY_CLOSED", "node is shutting down", "runtime")
	}
	if in.Action == "start" {
		return state.start(owner, in)
	}
	upload, ok := state.active[in.UploadID]
	if !ok || upload.owner != owner {
		return nil, toolError("NEXUS_UPLOAD_NOT_FOUND", "upload session is unavailable", "not_found")
	}
	switch in.Action {
	case "append":
		if in.Offset != len(upload.data) || len(in.Data) == 0 || len(in.Data) > ArtifactRelayPartLimit ||
			len(in.Data) > upload.size-len(upload.data) {
			return nil, toolError("NEXUS_UPLOAD_PART_INVALID", "upload part length or position is invalid", "validation")
		}
		upload.data = append(upload.data, in.Data...)
		return Result{"ok": true, "offset": len(upload.data)}, nil
	case "abort":
		delete(state.active, in.UploadID)
		upload.timer.Stop()
		return Result{"ok": true}, nil
	case "commit":
		delete(state.active, in.UploadID)
		upload.timer.Stop()
		digest := sha256.Sum256(upload.data)
		if len(upload.data) != upload.size || hex.EncodeToString(digest[:]) != upload.sha {
			return nil, toolError("NEXUS_UPLOAD_DIGEST_MISMATCH", "uploaded bytes do not match the declared size and digest", "validation")
		}
		return r.RuntimeArtifactPublish(ctx, ArtifactPublishInput{
			Filename: upload.filename, MimeType: upload.mime, Data: upload.data,
		})
	default:
		return nil, toolError("NEXUS_UPLOAD_ACTION_INVALID", "unsupported upload action", "validation")
	}
}

func (s *artifactRelayState) start(owner string, in ArtifactRelayInput) (Result, error) {
	name := strings.TrimSpace(in.Filename)
	digest, err := hex.DecodeString(in.SHA256)
	if in.Size < 1 || int64(in.Size) > MaxDashboardPublishBytes || len(in.Data) > 0 ||
		err != nil || len(digest) != sha256.Size || name == "" || len(name) > 255 ||
		name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "\\/\r\n\x00") ||
		len(in.MimeType) > 128 {
		return nil, toolError("NEXUS_UPLOAD_METADATA_INVALID", "invalid upload metadata", "validation")
	}
	if len(s.active) >= artifactRelaySlots {
		return nil, toolError("NEXUS_UPLOAD_BUSY", "too many uploads are in progress", "conflict")
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, toolError("NEXUS_UPLOAD_INIT_FAILED", "could not create upload session", "runtime")
	}
	id := hex.EncodeToString(nonce[:])
	if s.active == nil {
		s.active = make(map[string]*artifactRelayUpload)
	}
	upload := &artifactRelayUpload{owner: owner, filename: name, mime: in.MimeType, size: in.Size,
		data: make([]byte, 0, in.Size), sha: strings.ToLower(in.SHA256)}
	upload.timer = time.AfterFunc(artifactRelayTTL, func() {
		s.Lock()
		defer s.Unlock()
		delete(s.active, id)
	})
	s.active[id] = upload
	return Result{"ok": true, "upload_id": id}, nil
}
