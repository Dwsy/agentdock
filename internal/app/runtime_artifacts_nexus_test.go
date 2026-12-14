package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/publicartifacts"
)

func TestRuntimeArtifactUploadWithoutPublicOrigin(t *testing.T) {
	rt := newArtifactTestRuntime(t, config.TraceModeOff)
	rt.cfg.OAuthServerURL = ""
	rt.artifacts = publicartifacts.New(rt.cfg.AgentDockHome, "", rt.cfg.Port)
	res, err := rt.RuntimeArtifactPublish(t.Context(), ArtifactPublishInput{Filename: "test.txt", Data: []byte("local file")})
	if err != nil {
		t.Fatal(err)
	}
	uploaded := res["artifact"].(publicartifacts.PublishResult)
	if uploaded.URL != "" {
		t.Fatalf("unconfigured publication must not return a public URL: %q", uploaded.URL)
	}
	if _, err := rt.RuntimeArtifactNexusLink(t.Context(), uploaded.ArtifactID); toolErrorCode(err) != "NEXUS_PAIRING_REQUIRED" {
		t.Fatalf("unexpected result from unpaired signer: %v", err)
	}
	_, file, err := rt.RuntimeArtifactOpen(uploaded.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "local file" {
		t.Fatalf("saved upload = %q, %v", data, err)
	}
}

func TestPairedNexusArtifactLinkChecksOriginPayloadAndExpiry(t *testing.T) {
	endpoint, _ := url.Parse("https://worker.example")
	sha := strings.Repeat("a", 64)
	expires := time.Now().Add(time.Hour)
	good := "https://worker.example/artifacts/public/2/id/report%20one.txt?sha256=" + sha + "&sig=good&expires=" + strconv.FormatInt(expires.Unix(), 10)
	valid := func(raw string) bool {
		return validNexusArtifactLink(raw, endpoint, "2", "id", "report one.txt", sha, expires)
	}
	if !valid(good) {
		t.Fatal("valid link rejected")
	}
	for _, bad := range []string{
		strings.Replace(good, "worker.example", "another.example", 1),
		strings.Replace(good, "https:", "http:", 1),
		strings.Replace(good, "/2/id/", "/1/id/", 1),
		strings.Replace(good, "/2/id/", "/2/other/", 1),
		strings.Replace(good, "sig=good", "sig=", 1),
		strings.Replace(good, "expires="+strconv.FormatInt(expires.Unix(), 10), "expires="+strconv.FormatInt(expires.Add(time.Minute).Unix(), 10), 1),
	} {
		if valid(bad) {
			t.Fatalf("accepted invalid link: %s", bad)
		}
	}
}

func TestRuntimeArtifactRelayCommitVerifiesBytesAndOwner(t *testing.T) {
	rt := newArtifactTestRuntime(t, config.TraceModeOff)
	rt.cfg.OAuthServerURL = ""
	rt.artifacts = publicartifacts.New(rt.cfg.AgentDockHome, "", rt.cfg.Port)
	payload := []byte(strings.Repeat("proof", 70_000))
	digest := sha256.Sum256(payload)
	meta := ArtifactRelayInput{Action: "start", Filename: "remote.txt", Size: len(payload), SHA256: hex.EncodeToString(digest[:])}
	st, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", meta)
	if err != nil {
		t.Fatal(err)
	}
	id := st["upload_id"].(string)
	part := ArtifactRelayInput{Action: "append", UploadID: id, Data: payload[:ArtifactRelayPartLimit]}
	if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired-b", part); toolErrorCode(err) != "NEXUS_UPLOAD_NOT_FOUND" {
		t.Fatalf("cross-device append was not denied: %v", err)
	}
	if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", part); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", part); toolErrorCode(err) != "NEXUS_UPLOAD_PART_INVALID" {
		t.Fatalf("repeated offset = %v", err)
	}
	part.Offset = ArtifactRelayPartLimit
	part.Data = payload[ArtifactRelayPartLimit:]
	if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", part); err != nil {
		t.Fatal(err)
	}
	commit := ArtifactRelayInput{Action: "commit", UploadID: id}
	got, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", commit)
	if err != nil {
		t.Fatal(err)
	}
	uploaded := got["artifact"].(publicartifacts.PublishResult)
	if uploaded.URL != "" {
		t.Fatalf("upload unexpectedly got public URL: %q", uploaded.URL)
	}
	_, file, err := rt.RuntimeArtifactOpen(uploaded.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("host bytes not preserved: %v", err)
	}
	if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired-a", commit); toolErrorCode(err) != "NEXUS_UPLOAD_NOT_FOUND" {
		t.Fatalf("commit replay accepted: %v", err)
	}
}

func TestRuntimeArtifactRelayAbortAndDigestMismatchCreateNoFile(t *testing.T) {
	rt := newArtifactTestRuntime(t, config.TraceModeOff)
	for _, action := range []string{"abort", "commit"} {
		got, err := rt.RuntimeArtifactRelay(t.Context(), "paired", ArtifactRelayInput{
			Action: "start", Filename: "never.txt", Size: 1, SHA256: strings.Repeat("0", 64),
		})
		if err != nil {
			t.Fatal(err)
		}
		id := got["upload_id"].(string)
		if _, err := rt.RuntimeArtifactRelay(t.Context(), "paired", ArtifactRelayInput{Action: "append", UploadID: id, Data: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		_, err = rt.RuntimeArtifactRelay(t.Context(), "paired", ArtifactRelayInput{Action: action, UploadID: id})
		if action == "abort" && err != nil {
			t.Fatal(err)
		}
		if action == "commit" && toolErrorCode(err) != "NEXUS_UPLOAD_DIGEST_MISMATCH" {
			t.Fatalf("mismatch: %v", err)
		}
	}
	list, err := rt.RuntimeArtifacts(t.Context())
	if err != nil || list["count"] != 0 {
		t.Fatalf("partial artifacts persisted: %#v %v", list, err)
	}
}
