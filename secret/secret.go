package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

const (
	CodeUnavailable     = "secret_store.unavailable"
	CodeInvalidKey      = "secret_store.invalid_key"
	CodeDecryptFailed   = "secret_store.decrypt_failed"
	CodeInvalidEnvelope = "secret_store.invalid_envelope"
)

var (
	ErrUnavailable     = errors.New(CodeUnavailable)
	ErrInvalidKey      = errors.New(CodeInvalidKey)
	ErrDecryptFailed   = errors.New(CodeDecryptFailed)
	ErrInvalidEnvelope = errors.New(CodeInvalidEnvelope)
)

type Envelope string

type Secret struct {
	Values map[string]string `json:"values"`
}

type SealRequest struct {
	TenantID string
	Subject  string
	Purpose  string
	Secret   Secret
}

type SecretStore interface {
	Seal(ctx context.Context, req SealRequest) (Envelope, error)
	Open(ctx context.Context, envelope Envelope) (Secret, error)
	Rotate(ctx context.Context, envelope Envelope) (Envelope, error)
	Redact(envelope Envelope) string
}

type ActiveKeyStore interface {
	ActiveKeyID() string
}

type LocalSecretStore struct {
	mu    sync.RWMutex
	keyID string
	key   []byte
	rand  io.Reader
}

type RotatingLocalSecretStore struct {
	active *LocalSecretStore
	stores map[string]*LocalSecretStore
}

func NewLocalSecretStore(keyID string, key []byte) (*LocalSecretStore, error) {
	if strings.TrimSpace(keyID) == "" {
		keyID = "local"
	}
	if len(key) != 32 {
		return nil, ErrInvalidKey
	}
	cp := append([]byte(nil), key...)
	return &LocalSecretStore{keyID: keyID, key: cp, rand: rand.Reader}, nil
}

func NewRotatingLocalSecretStore(activeKeyID string, activeKey []byte, previousKeys map[string][]byte) (*RotatingLocalSecretStore, error) {
	active, err := NewLocalSecretStore(activeKeyID, activeKey)
	if err != nil {
		return nil, err
	}
	stores := map[string]*LocalSecretStore{active.keyID: active}
	for keyID, key := range previousKeys {
		keyID = strings.TrimSpace(keyID)
		if keyID == "" {
			return nil, ErrInvalidKey
		}
		if keyID == active.keyID {
			continue
		}
		store, err := NewLocalSecretStore(keyID, key)
		if err != nil {
			return nil, err
		}
		stores[store.keyID] = store
	}
	return &RotatingLocalSecretStore{active: active, stores: stores}, nil
}

func NewEphemeralSecretStore() (*LocalSecretStore, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("%w: generate key", ErrUnavailable)
	}
	return NewLocalSecretStore("ephemeral", key)
}

func (s *LocalSecretStore) Seal(_ context.Context, req SealRequest) (Envelope, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	if len(req.Secret.Values) == 0 {
		return "", ErrInvalidEnvelope
	}
	plaintext, err := json.Marshal(req.Secret)
	if err != nil {
		return "", fmt.Errorf("%w: marshal secret", ErrInvalidEnvelope)
	}
	gcm, keyID, err := s.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(s.reader(), nonce); err != nil {
		return "", fmt.Errorf("%w: nonce", ErrUnavailable)
	}
	env := sealedEnvelope{
		Version:   "base.secret.v1",
		Algorithm: "AES-256-GCM",
		KeyID:     keyID,
		TenantID:  req.TenantID,
		Subject:   req.Subject,
		Purpose:   req.Purpose,
		Nonce:     base64.RawStdEncoding.EncodeToString(nonce),
	}
	env.Ciphertext = base64.RawStdEncoding.EncodeToString(gcm.Seal(nil, nonce, plaintext, env.aad()))
	data, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("%w: marshal envelope", ErrInvalidEnvelope)
	}
	return Envelope(data), nil
}

func (s *LocalSecretStore) Open(_ context.Context, envelope Envelope) (Secret, error) {
	if s == nil {
		return Secret{}, ErrUnavailable
	}
	env, err := parseEnvelope(envelope)
	if err != nil {
		return Secret{}, err
	}
	gcm, keyID, err := s.gcm()
	if err != nil {
		return Secret{}, err
	}
	if env.KeyID != keyID {
		return Secret{}, ErrInvalidKey
	}
	nonce, err := base64.RawStdEncoding.DecodeString(env.Nonce)
	if err != nil {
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
	var out Secret
	if err := json.Unmarshal(plaintext, &out); err != nil {
		return Secret{}, ErrInvalidEnvelope
	}
	return out, nil
}

func (s *LocalSecretStore) Rotate(ctx context.Context, envelope Envelope) (Envelope, error) {
	secret, err := s.Open(ctx, envelope)
	if err != nil {
		return "", err
	}
	env, err := parseEnvelope(envelope)
	if err != nil {
		return "", err
	}
	return s.Seal(ctx, SealRequest{
		TenantID: env.TenantID,
		Subject:  env.Subject,
		Purpose:  env.Purpose,
		Secret:   secret,
	})
}

func (s *LocalSecretStore) Redact(envelope Envelope) string {
	if strings.TrimSpace(string(envelope)) == "" {
		return ""
	}
	env, err := parseEnvelope(envelope)
	if err != nil {
		return "[redacted]"
	}
	return fmt.Sprintf("%s:%s:%s:[redacted]", env.Version, env.KeyID, env.Purpose)
}

func (s *LocalSecretStore) ActiveKeyID() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.keyID
}

func (s *RotatingLocalSecretStore) Seal(ctx context.Context, req SealRequest) (Envelope, error) {
	if s == nil || s.active == nil {
		return "", ErrUnavailable
	}
	return s.active.Seal(ctx, req)
}

func (s *RotatingLocalSecretStore) Open(ctx context.Context, envelope Envelope) (Secret, error) {
	if s == nil {
		return Secret{}, ErrUnavailable
	}
	env, err := parseEnvelope(envelope)
	if err != nil {
		return Secret{}, err
	}
	store := s.stores[env.KeyID]
	if store == nil {
		return Secret{}, ErrInvalidKey
	}
	return store.Open(ctx, envelope)
}

func (s *RotatingLocalSecretStore) Rotate(ctx context.Context, envelope Envelope) (Envelope, error) {
	if s == nil || s.active == nil {
		return "", ErrUnavailable
	}
	secret, err := s.Open(ctx, envelope)
	if err != nil {
		return "", err
	}
	env, err := parseEnvelope(envelope)
	if err != nil {
		return "", err
	}
	return s.active.Seal(ctx, SealRequest{
		TenantID: env.TenantID,
		Subject:  env.Subject,
		Purpose:  env.Purpose,
		Secret:   secret,
	})
}

func (s *RotatingLocalSecretStore) Redact(envelope Envelope) string {
	if s == nil || s.active == nil {
		return ""
	}
	return s.active.Redact(envelope)
}

func (s *RotatingLocalSecretStore) ActiveKeyID() string {
	if s == nil || s.active == nil {
		return ""
	}
	return s.active.ActiveKeyID()
}

func (s *LocalSecretStore) gcm() (cipher.AEAD, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.key) != 32 {
		return nil, "", ErrInvalidKey
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	return gcm, s.keyID, nil
}

func (s *LocalSecretStore) reader() io.Reader {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.rand != nil {
		return s.rand
	}
	return rand.Reader
}

type sealedEnvelope struct {
	Version    string `json:"version"`
	Algorithm  string `json:"algorithm"`
	KeyID      string `json:"key_id"`
	TenantID   string `json:"tenant_id,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Purpose    string `json:"purpose,omitempty"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func parseEnvelope(envelope Envelope) (sealedEnvelope, error) {
	var env sealedEnvelope
	if strings.TrimSpace(string(envelope)) == "" {
		return env, ErrInvalidEnvelope
	}
	if err := json.Unmarshal([]byte(envelope), &env); err != nil {
		return env, ErrInvalidEnvelope
	}
	if env.Version != "base.secret.v1" || env.Algorithm != "AES-256-GCM" || env.KeyID == "" || env.Nonce == "" || env.Ciphertext == "" {
		return env, ErrInvalidEnvelope
	}
	return env, nil
}

func EnvelopeKeyID(envelope Envelope) (string, error) {
	env, err := parseEnvelope(envelope)
	if err != nil {
		return "", err
	}
	return env.KeyID, nil
}

func (e sealedEnvelope) aad() []byte {
	return []byte(e.Version + "\x00" + e.KeyID + "\x00" + e.TenantID + "\x00" + e.Subject + "\x00" + e.Purpose)
}
