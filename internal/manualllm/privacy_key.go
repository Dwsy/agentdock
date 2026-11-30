package manualllm

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/fs/processlock"
	"github.com/uvwt/agentdock/internal/fs/securepath"
)

const (
	privacyMasterKeyName = "master.key"
	// The HMAC key ring is sealed with the master key. It holds the one global
	// key every session and every MCP call shares, plus retired keys whose
	// placeholders must keep restoring.
	privacyKeyringName    = "keys.bin"
	privacyKeyringVersion = 1
	// Retired keys are kept for 13 rotations (13 × 30 days ≈ 13 months), then
	// the oldest is dropped and its placeholders no longer restore. Documented
	// in docs/runtime-access-and-recovery.md.
	privacyMaxKeys = 13
	// Key identifiers are short so placeholders stay readable.
	privacyKeyIDBytes = 4
)

// privacyKey is one global HMAC key. Tokens carry its ID, so a rotation keeps
// every earlier placeholder restorable for as long as its key is retained.
type privacyKey struct {
	ID        string    `json:"id"`
	Key       []byte    `json:"key"`
	CreatedAt time.Time `json:"created_at"`
	RetiredAt time.Time `json:"retired_at,omitempty"`
}

type privacyKeyring struct {
	Version   int          `json:"version"`
	CurrentID string       `json:"current_id"`
	Keys      []privacyKey `json:"keys"`
}

func privacyKeyringAAD() []byte {
	return []byte("agentdock/manual-llm-privacy/v1/keyring")
}

// masterCipher loads (and on first use creates) the local master key that seals
// the key ring and every session mapping file.
func (p *privacyService) masterCipher(ctx context.Context) (cipher.AEAD, error) {
	path := filepath.Join(p.dir, privacyMasterKeyName)
	key, err := readPrivacyMaster(path)
	if errors.Is(err, os.ErrNotExist) {
		key, err = p.createPrivacyMaster(ctx, path)
	}
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// sessionCipher seals per-session mapping files.
func (p *privacyService) sessionCipher(ctx context.Context) (cipher.AEAD, error) {
	return p.masterCipher(ctx)
}

func readPrivacyMaster(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != 32 {
		return nil, errPrivacy
	}
	if runtime.GOOS == "windows" {
		if err := securepath.EnsurePrivate(path); err != nil {
			return nil, errPrivacy
		}
	} else if info.Mode().Perm() != 0o600 {
		return nil, errPrivacy
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errPrivacy
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errPrivacy
	}
	key, err := io.ReadAll(io.LimitReader(file, 33))
	if err != nil || len(key) != 32 {
		clear(key)
		return nil, errPrivacy
	}
	return key, nil
}

func (p *privacyService) createPrivacyMaster(ctx context.Context, path string) ([]byte, error) {
	lock, err := processlock.Acquire(ctx, path+".lock")
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	key, err := readPrivacyMaster(path)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}

	// A missing key in an existing store must not initialize a new key.
	entries, err := os.ReadDir(filepath.Join(p.dir, "sessions"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".json" {
			return nil, errPrivacy
		}
	}
	if _, err := os.Lstat(filepath.Join(p.dir, privacyKeyringName)); err == nil {
		return nil, errPrivacy
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := atomicfile.Write(path, key, 0o600); err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

// loadPrivacyKeyring reads the sealed key ring, creating it on first use.
func (p *privacyService) loadPrivacyKeyring(ctx context.Context) (privacyKeyring, cipher.AEAD, error) {
	wrapping, err := p.masterCipher(ctx)
	if err != nil {
		return privacyKeyring{}, nil, err
	}
	ring, err := p.readKeyring(ctx, wrapping)
	if errors.Is(err, os.ErrNotExist) {
		ring, err = p.createKeyring(ctx, wrapping)
	}
	if err != nil {
		return privacyKeyring{}, nil, err
	}
	return ring, wrapping, nil
}

func (p *privacyService) keyringPath() string {
	return filepath.Join(p.dir, privacyKeyringName)
}

func (p *privacyService) readKeyring(ctx context.Context, wrapping cipher.AEAD) (privacyKeyring, error) {
	path := p.keyringPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return privacyKeyring{}, err
	}
	plaintext, err := wrapping.Open(nil, nil, data, privacyKeyringAAD())
	if err != nil {
		return privacyKeyring{}, errPrivacy
	}
	var ring privacyKeyring
	if err := json.Unmarshal(plaintext, &ring); err != nil {
		return privacyKeyring{}, errPrivacy
	}
	if ring.Version != privacyKeyringVersion || len(ring.Keys) == 0 || len(ring.Keys) > privacyMaxKeys {
		return privacyKeyring{}, errPrivacy
	}
	for _, key := range ring.Keys {
		if len(key.Key) != 32 || len(key.ID) != privacyKeyIDBytes*2 || key.CreatedAt.IsZero() {
			return privacyKeyring{}, errPrivacy
		}
	}
	if _, ok := ring.find(ring.CurrentID); !ok {
		return privacyKeyring{}, errPrivacy
	}
	return ring, nil
}

func (p *privacyService) createKeyring(ctx context.Context, wrapping cipher.AEAD) (privacyKeyring, error) {
	lock, err := processlock.Acquire(ctx, p.keyringPath()+".lock")
	if err != nil {
		return privacyKeyring{}, err
	}
	defer lock.Release()
	// Another process may have created it while we waited for the lock.
	if ring, err := p.readKeyring(ctx, wrapping); err == nil {
		return ring, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return privacyKeyring{}, err
	}
	now := p.now().UTC()
	key, err := newPrivacyKey(now)
	if err != nil {
		return privacyKeyring{}, err
	}
	ring := privacyKeyring{Version: privacyKeyringVersion, CurrentID: key.ID, Keys: []privacyKey{key}}
	if err := p.saveKeyring(wrapping, ring); err != nil {
		return privacyKeyring{}, err
	}
	return ring, nil
}

func (p *privacyService) saveKeyring(wrapping cipher.AEAD, ring privacyKeyring) error {
	data, err := json.Marshal(ring)
	if err != nil {
		return err
	}
	return atomicfile.Write(p.keyringPath(), wrapping.Seal(nil, nil, data, privacyKeyringAAD()), 0o600)
}

func newPrivacyKey(now time.Time) (privacyKey, error) {
	key := privacyKey{ID: randomHexBytes(privacyKeyIDBytes), Key: make([]byte, 32), CreatedAt: now}
	if _, err := rand.Read(key.Key); err != nil {
		return privacyKey{}, err
	}
	return key, nil
}

func randomHexBytes(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (r privacyKeyring) find(id string) (privacyKey, bool) {
	for _, key := range r.Keys {
		if key.ID == id {
			return key, true
		}
	}
	return privacyKey{}, false
}

func (r privacyKeyring) expired(key privacyKey, now time.Time) bool {
	return !now.Before(key.CreatedAt.Add(privacyLifetime))
}

// activeKey returns the one global key in use, rotating it at expiry. Rotation
// retires the old key instead of deleting it, so placeholders minted with it
// still restore; only after privacyMaxKeys rotations does the oldest drop.
func (p *privacyService) activeKey(ctx context.Context) (privacyKey, cipher.AEAD, error) {
	ring, wrapping, err := p.loadPrivacyKeyring(ctx)
	if err != nil {
		return privacyKey{}, nil, err
	}
	now := p.now().UTC()
	current, ok := ring.find(ring.CurrentID)
	if !ok {
		return privacyKey{}, nil, errPrivacy
	}
	if !ring.expired(current, now) {
		return current, wrapping, nil
	}
	lock, err := processlock.Acquire(ctx, p.keyringPath()+".lock")
	if err != nil {
		return privacyKey{}, nil, err
	}
	defer lock.Release()
	// Re-read under the lock: another process may have rotated already.
	ring, err = p.readKeyring(ctx, wrapping)
	if err != nil {
		return privacyKey{}, nil, err
	}
	now = p.now().UTC()
	current, ok = ring.find(ring.CurrentID)
	if !ok {
		return privacyKey{}, nil, errPrivacy
	}
	if !ring.expired(current, now) {
		return current, wrapping, nil
	}
	for i := range ring.Keys {
		if ring.Keys[i].ID == current.ID {
			ring.Keys[i].RetiredAt = current.CreatedAt.Add(privacyLifetime)
		}
	}
	replacement, err := newPrivacyKey(now)
	if err != nil {
		return privacyKey{}, nil, err
	}
	ring.Keys = append(ring.Keys, replacement)
	ring.CurrentID = replacement.ID
	ring.trim()
	if err := p.saveKeyring(wrapping, ring); err != nil {
		return privacyKey{}, nil, err
	}
	return replacement, wrapping, nil
}

// trim drops the oldest retired keys beyond the retention bound.
func (r *privacyKeyring) trim() {
	if len(r.Keys) <= privacyMaxKeys {
		return
	}
	sort.SliceStable(r.Keys, func(i, j int) bool { return r.Keys[i].CreatedAt.Before(r.Keys[j].CreatedAt) })
	kept := make([]privacyKey, 0, privacyMaxKeys)
	drop := len(r.Keys) - privacyMaxKeys
	for _, key := range r.Keys {
		if drop > 0 && key.ID != r.CurrentID {
			drop--
			continue
		}
		kept = append(kept, key)
	}
	r.Keys = kept
}

func privacySessionAAD(path string) []byte {
	// The filename carries the session identity. Use a relative storage path
	// so a backup of the complete private store can be restored elsewhere.
	return []byte("agentdock/manual-llm-privacy/v1/sessions/" + filepath.Base(path))
}
