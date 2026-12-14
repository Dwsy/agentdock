package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/nexusclient"
)

const workersArtifactMaxBytes = 64 << 20

// RuntimeArtifactNexusLink issues an explicit, short-lived link via the paired
// Nexus. Only metadata leaves the Core at signing time.
func (r *Runtime) RuntimeArtifactNexusLink(ctx context.Context, id string) (Result, error) {
	meta, file, err := r.RuntimeArtifactOpen(id)
	if err != nil {
		return nil, err
	}
	_ = file.Close()
	if meta.Size > workersArtifactMaxBytes {
		return nil, toolError("NEXUS_ARTIFACT_TOO_LARGE", "Nexus Workers supports files up to 64 MiB", "validation")
	}
	identity, err := r.resourceIdentity()
	if err != nil {
		return nil, toolError("NEXUS_PAIRING_REQUIRED", "pair with Nexus Workers first", "conflict")
	}
	endpoint, err := url.Parse(identity.Endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.Trim(endpoint.Path, "/") != "" {
		return nil, toolError("NEXUS_HTTPS_REQUIRED", "the paired Nexus endpoint must use HTTPS", "validation")
	}
	expires := time.Now().Add(time.Hour)
	if meta.ExpiresAt.Before(expires) {
		expires = meta.ExpiresAt
	}
	body, err := json.Marshal(map[string]any{
		"artifact_id": meta.ArtifactID, "filename": meta.Filename, "sha256": meta.SHA256,
		"expires_at": expires.UTC(), "size_bytes": meta.Size,
	})
	if err != nil {
		return nil, toolError("NEXUS_ARTIFACT_INVALID", "could not encode artifact metadata", "validation")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := nexusclient.New(identity.Endpoint, identity.DeviceToken).Do(ctx, http.MethodPost, "/v1/nodes/artifacts/sign", body)
	if err != nil {
		return nil, toolError("NEXUS_SIGN_UNREACHABLE", "could not reach paired Nexus signing service", "runtime")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, toolError("NEXUS_SIGN_UNSUPPORTED", "paired Nexus Workers does not support device artifact signing yet", "conflict")
	}
	if response.StatusCode != http.StatusOK {
		return nil, toolError("NEXUS_SIGN_FAILED", "paired Nexus refused the link request", "runtime")
	}
	data, err := nexusclient.ReadBoundedBody(response.Body, 8192)
	var signed struct {
		URL string // Worker uses the JSON key "url".
	}
	if err != nil || json.Unmarshal(data, &signed) != nil ||
		!validNexusArtifactLink(signed.URL, endpoint, identity.NodeID, meta.ArtifactID, meta.Filename, meta.SHA256, expires) {
		return nil, toolError("NEXUS_SIGN_BAD_RESPONSE", "paired Nexus returned an invalid artifact link", "runtime")
	}
	return Result{"ok": true, "url": signed.URL}, nil
}

func validNexusArtifactLink(raw string, endpoint *url.URL, node, id, filename, sha string, expires time.Time) bool {
	link, err := url.Parse(raw)
	if err != nil || link.Scheme != "https" || !strings.EqualFold(link.Host, endpoint.Host) ||
		link.User != nil || link.Fragment != "" || link.Path != "/artifacts/public/"+node+"/"+id+"/"+filename {
		return false
	}
	q := link.Query()
	unix, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	return err == nil && unix > time.Now().Unix() && unix <= expires.Unix() &&
		q.Get("sha256") == sha && q.Get("sig") != ""
}
