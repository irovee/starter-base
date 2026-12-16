package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

const EnvelopeVersionV2 = "base.secret.v2"

var uuidV7KeyID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

var (
	ErrContextMismatch = errors.New("secret_store.context_mismatch")
	ErrDestroyed       = errors.New("secret_store.destroyed")
)

type OpenRequest struct {
	TenantID string
	Subject  string
	Purpose  string
	Envelope Envelope
}

type RotateRequest = OpenRequest

type KeyState string

const (
	KeyCandidate   KeyState = "candidate"
	KeyActive      KeyState = "active"
	KeyDecryptOnly KeyState = "decrypt_only"
)

type WrappedKeyVersion struct {
	ID          string    `json:"id"`
	State       KeyState  `json:"state"`
	WrappedKey  string    `json:"wrapped_key"`
	CreatedAt   time.Time `json:"created_at"`
	PromotedAt  time.Time `json:"promoted_at,omitempty"`
	RetireAfter time.Time `json:"retire_after,omitempty"`
}

type KeyringManifest struct {
	SchemaVersion int                 `json:"schema_version"`
	Generation    int64               `json:"generation"`
	Environment   string              `json:"environment"`
	Purpose       string              `json:"purpose"`
	KMSKeyARN     string              `json:"kms_key_arn"`
	Keys          []WrappedKeyVersion `json:"keys"`
}

type KeyUnwrapper interface {
	Unwrap(context.Context, []byte, map[string]string) ([]byte, error)
}

type ManifestLoader interface {
	Load(context.Context) (KeyringManifest, error)
}

type KeyringStatus struct {
	Environment  string    `json:"environment"`
	Purpose      string    `json:"purpose"`
	Generation   int64     `json:"generation"`
	ActiveKeyID  string    `json:"active_key_id"`
	CandidateIDs []string  `json:"candidate_key_ids,omitempty"`
	DecryptIDs   []string  `json:"decrypt_only_key_ids,omitempty"`
	LoadedAt     time.Time `json:"loaded_at"`
	Destroyed    bool      `json:"destroyed"`
}

type MemoryKeyring struct {
	mu        sync.RWMutex
	manifest  KeyringManifest
	keys      map[string][]byte
	activeID  string
	loadedAt  time.Time
	destroyed bool
	rand      io.Reader
}

func LoadMemoryKeyring(ctx context.Context, loader ManifestLoader, unwrapper KeyUnwrapper) (*MemoryKeyring, error) {
	if loader == nil || unwrapper == nil {
		return nil, ErrUnavailable
	}
	manifest, err := loader.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: load keyring manifest", ErrUnavailable)
	}
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	result := &MemoryKeyring{manifest: manifest, keys: make(map[string][]byte, len(manifest.Keys)), loadedAt: time.Now().UTC(), rand: rand.Reader}
	for _, version := range manifest.Keys {
		wrapped, err := base64.RawStdEncoding.DecodeString(version.WrappedKey)
		if err != nil {
			result.Destroy()
			return nil, ErrInvalidKey
		}
		key, err := unwrapper.Unwrap(ctx, wrapped, KeyEncryptionContext(manifest.Environment, manifest.Purpose, version.ID))
		if err != nil || len(key) != 32 {
			zero(key)
			result.Destroy()
			return nil, fmt.Errorf("%w: unwrap key %s", ErrInvalidKey, version.ID)
		}
		result.keys[version.ID] = append([]byte(nil), key...)
		zero(key)
		if version.State == KeyActive {
			result.activeID = version.ID
		}
	}
	return result, nil
}

func validateManifest(manifest KeyringManifest) error {
	if manifest.SchemaVersion != 1 || manifest.Generation < 1 || strings.TrimSpace(manifest.Environment) == "" || strings.TrimSpace(manifest.Purpose) == "" || strings.TrimSpace(manifest.KMSKeyARN) == "" || len(manifest.Keys) == 0 {
		return ErrInvalidKey
	}
	seen, active := map[string]bool{}, 0
	for _, version := range manifest.Keys {
		if !uuidV7KeyID.MatchString(strings.ToLower(strings.TrimSpace(version.ID))) || seen[version.ID] || version.WrappedKey == "" {
			return ErrInvalidKey
		}
		seen[version.ID] = true
		switch version.State {
		case KeyActive:
			active++
		case KeyCandidate, KeyDecryptOnly:
		default:
			return ErrInvalidKey
		}
	}
	if active != 1 {
		return ErrInvalidKey
	}
	return nil
}

func KeyEncryptionContext(environment, purpose, keyID string) map[string]string {
	return map[string]string{"environment": environment, "purpose": purpose, "key_id": keyID, "schema": "base.keyring.v1"}
}

func (k *MemoryKeyring) Seal(_ context.Context, req SealRequest) (Envelope, error) {
	if k == nil || len(req.Secret.Values) == 0 || strings.TrimSpace(req.Purpose) == "" {
		return "", ErrInvalidEnvelope
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.destroyed {
		return "", ErrDestroyed
	}
	key := k.keys[k.activeID]
	if len(key) != 32 || req.Purpose != k.manifest.Purpose {
		return "", ErrInvalidKey
	}
	plaintext, err := json.Marshal(req.Secret)
	if err != nil {
		return "", ErrInvalidEnvelope
	}
	env := sealedEnvelopeV2{Version: EnvelopeVersionV2, Algorithm: "AES-256-GCM", KeyID: k.activeID, TenantID: req.TenantID, Subject: req.Subject, Purpose: req.Purpose}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(k.reader(), nonce); err != nil {
		return "", ErrUnavailable
	}
	env.Nonce = base64.RawStdEncoding.EncodeToString(nonce)
	env.Ciphertext = base64.RawStdEncoding.EncodeToString(gcm.Seal(nil, nonce, plaintext, env.aad()))
	raw, err := json.Marshal(env)
	if err != nil {
		return "", ErrInvalidEnvelope
	}
	return Envelope(raw), nil
}

func (k *MemoryKeyring) Open(ctx context.Context, envelope Envelope) (Secret, error) {
	env, err := parseEnvelopeV2(envelope)
	if err != nil {
		return Secret{}, err
	}
	return k.OpenBound(ctx, OpenRequest{TenantID: env.TenantID, Subject: env.Subject, Purpose: env.Purpose, Envelope: envelope})
}

func (k *MemoryKeyring) OpenBound(_ context.Context, req OpenRequest) (Secret, error) {
	if k == nil {
		return Secret{}, ErrUnavailable
	}
	env, err := parseEnvelopeV2(req.Envelope)
	if err != nil {
		return Secret{}, err
	}
	if env.TenantID != req.TenantID || env.Subject != req.Subject || env.Purpose != req.Purpose || req.Purpose != k.manifest.Purpose {
		return Secret{}, ErrContextMismatch
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.destroyed {
		return Secret{}, ErrDestroyed
	}
	key := k.keys[env.KeyID]
	if len(key) != 32 {
		return Secret{}, ErrInvalidKey
	}
	gcm, err := newGCM(key)
	if err != nil {
		return Secret{}, err
	}
	nonce, err := base64.RawStdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return Secret{}, ErrInvalidEnvelope
	}
	ciphertext, err := base64.RawStdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return Secret{}, ErrInvalidEnvelope
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, env.aad())
	if err != nil {
		return Secret{}, ErrDecryptFailed
	}
	defer zero(plaintext)
	var value Secret
	if json.Unmarshal(plaintext, &value) != nil || len(value.Values) == 0 {
		return Secret{}, ErrInvalidEnvelope
	}
	return value, nil
}

func (k *MemoryKeyring) Rotate(ctx context.Context, envelope Envelope) (Envelope, error) {
	env, err := parseEnvelopeV2(envelope)
	if err != nil {
		return "", err
	}
	secret, err := k.OpenBound(ctx, OpenRequest{TenantID: env.TenantID, Subject: env.Subject, Purpose: env.Purpose, Envelope: envelope})
	if err != nil {
		return "", err
	}
	return k.Seal(ctx, SealRequest{TenantID: env.TenantID, Subject: env.Subject, Purpose: env.Purpose, Secret: secret})
}

func (k *MemoryKeyring) Redact(envelope Envelope) string {
	env, err := parseEnvelopeV2(envelope)
	if err != nil {
		return "[redacted]"
	}
	return fmt.Sprintf("%s:%s:%s:[redacted]", env.Version, env.KeyID, env.Purpose)
}

func (k *MemoryKeyring) ActiveKeyID() string { return k.Status().ActiveKeyID }

func (k *MemoryKeyring) Status() KeyringStatus {
	if k == nil {
		return KeyringStatus{Destroyed: true}
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	status := KeyringStatus{Environment: k.manifest.Environment, Purpose: k.manifest.Purpose, Generation: k.manifest.Generation, ActiveKeyID: k.activeID, LoadedAt: k.loadedAt, Destroyed: k.destroyed}
	for _, version := range k.manifest.Keys {
		switch version.State {
		case KeyCandidate:
			status.CandidateIDs = append(status.CandidateIDs, version.ID)
		case KeyDecryptOnly:
			status.DecryptIDs = append(status.DecryptIDs, version.ID)
		}
	}
	return status
}

func (k *MemoryKeyring) Destroy() {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for id, key := range k.keys {
		zero(key)
		delete(k.keys, id)
	}
	k.activeID = ""
	k.destroyed = true
}

func (k *MemoryKeyring) EnvelopeDigest(envelope Envelope) string {
	digest := sha256.Sum256([]byte(envelope))
	return fmt.Sprintf("%x", digest[:])
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidKey
	}
	return cipher.NewGCM(block)
}

func (k *MemoryKeyring) reader() io.Reader {
	if k.rand != nil {
		return k.rand
	}
	return rand.Reader
}

func zero(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

type sealedEnvelopeV2 struct {
	Version    string `json:"version"`
	Algorithm  string `json:"algorithm"`
	KeyID      string `json:"key_id"`
	TenantID   string `json:"tenant_id"`
	Subject    string `json:"subject"`
	Purpose    string `json:"purpose"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func parseEnvelopeV2(envelope Envelope) (sealedEnvelopeV2, error) {
	var env sealedEnvelopeV2
	if json.Unmarshal([]byte(envelope), &env) != nil || env.Version != EnvelopeVersionV2 || env.Algorithm != "AES-256-GCM" || env.KeyID == "" || env.Purpose == "" || env.Nonce == "" || env.Ciphertext == "" {
		return env, ErrInvalidEnvelope
	}
	return env, nil
}

func EnvelopeKeyIDV2(envelope Envelope) (string, error) {
	env, err := parseEnvelopeV2(envelope)
	if err != nil {
		return "", err
	}
	return env.KeyID, nil
}

func (e sealedEnvelopeV2) aad() []byte {
	return []byte(strings.Join([]string{e.Version, e.Algorithm, e.KeyID, e.TenantID, e.Subject, e.Purpose}, "\x00"))
}
