package memory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/irovee/starter-base/objectstore"
)

type Store struct {
	mu   sync.RWMutex
	objs map[string]objectstore.Object
	blob map[string][]byte
	now  func() time.Time
}

func New() *Store {
	return &Store{objs: map[string]objectstore.Object{}, blob: map[string][]byte{}, now: time.Now}
}

func index(tenantID, key string) string { return tenantID + "|" + key }

func (s *Store) Put(_ context.Context, key string, body io.Reader, opts objectstore.PutOptions) (objectstore.Object, error) {
	if err := objectstore.ValidateTenantKey(opts.TenantID, key); err != nil {
		return objectstore.Object{}, err
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return objectstore.Object{}, err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if opts.Size > 0 && opts.Size != int64(len(data)) {
		return objectstore.Object{}, fmt.Errorf("objectstore: size mismatch")
	}
	if opts.SHA256 != "" && opts.SHA256 != digest {
		return objectstore.Object{}, fmt.Errorf("objectstore: SHA-256 mismatch")
	}
	obj := objectstore.Object{Key: key, Mime: opts.Mime, Size: int64(len(data)), TenantID: opts.TenantID, Type: opts.Type, SHA256: digest, LastModified: s.now()}
	if opts.TTL > 0 {
		obj.ExpiresAt = s.now().Add(opts.TTL)
	} else {
		obj.ExpiresAt = opts.RetentionTo
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[index(opts.TenantID, key)] = obj
	s.blob[index(opts.TenantID, key)] = append([]byte(nil), data...)
	return obj, nil
}

func (s *Store) Get(_ context.Context, tenantID, key string) (io.ReadCloser, objectstore.Object, error) {
	obj, err := s.Head(context.Background(), tenantID, key)
	if err != nil {
		return nil, objectstore.Object{}, err
	}
	s.mu.RLock()
	data := append([]byte(nil), s.blob[index(tenantID, key)]...)
	s.mu.RUnlock()
	return io.NopCloser(bytes.NewReader(data)), obj, nil
}

func (s *Store) Head(_ context.Context, tenantID, key string) (objectstore.Object, error) {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return objectstore.Object{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	obj, ok := s.objs[index(tenantID, key)]
	if !ok || (!obj.ExpiresAt.IsZero() && s.now().After(obj.ExpiresAt)) {
		return objectstore.Object{}, fmt.Errorf("objectstore: object not found")
	}
	return obj, nil
}

func (s *Store) PresignPut(_ context.Context, key string, opts objectstore.PresignPutOptions) (objectstore.PresignedRequest, error) {
	if err := objectstore.ValidateTenantKey(opts.TenantID, key); err != nil {
		return objectstore.PresignedRequest{}, err
	}
	if err := objectstore.ValidatePresignTTL(opts.TTL); err != nil {
		return objectstore.PresignedRequest{}, err
	}
	expires := s.now().Add(opts.TTL)
	return objectstore.PresignedRequest{URL: fmt.Sprintf("mem:///%s?expires=%d", key, expires.Unix()), Headers: map[string]string{"Content-Type": opts.Mime}, ExpiresAt: expires}, nil
}

func (s *Store) PresignGet(_ context.Context, tenantID, key string, ttl time.Duration) (string, error) {
	if _, err := s.Head(context.Background(), tenantID, key); err != nil {
		return "", err
	}
	if err := objectstore.ValidatePresignTTL(ttl); err != nil {
		return "", err
	}
	return fmt.Sprintf("mem:///%s?expires=%d", key, s.now().Add(ttl).Unix()), nil
}

func (s *Store) Delete(_ context.Context, tenantID, key string) error {
	if err := objectstore.ValidateTenantKey(tenantID, key); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, index(tenantID, key))
	delete(s.blob, index(tenantID, key))
	return nil
}

func (s *Store) PurgeExpired(_ context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for key, obj := range s.objs {
		if !obj.ExpiresAt.IsZero() && now.After(obj.ExpiresAt) {
			delete(s.objs, key)
			delete(s.blob, key)
			count++
		}
	}
	return count, nil
}

var _ objectstore.Store = (*Store)(nil)
