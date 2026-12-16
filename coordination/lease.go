package coordination

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrLeaseHeld = errors.New("lease is held")
	ErrLeaseLost = errors.New("lease is lost")
)

// Lease contains the fencing token required to reject stale owners.
type Lease struct {
	Key          string
	Owner        string
	FencingToken uint64
	ExpiresAt    time.Time
}

// Manager coordinates exclusive work. Production implementations must be distributed.
type Manager interface {
	Acquire(context.Context, string, string, time.Duration) (Lease, error)
	Renew(context.Context, Lease, time.Duration) (Lease, error)
	Release(context.Context, Lease) error
}

// TenantLeaseKey creates a tenant-scoped coordination key.
func TenantLeaseKey(module, tenantID, operation, subject string) (string, error) {
	parts := []string{module, tenantID, operation, subject}
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || strings.ContainsAny(part, ":\r\n") {
			return "", fmt.Errorf("lease key segment %d is invalid", i)
		}
		parts[i] = part
	}
	return strings.Join(parts, ":"), nil
}

// MemoryManager is for deterministic tests and local development only.
type MemoryManager struct {
	mu      sync.Mutex
	now     func() time.Time
	leases  map[string]Lease
	fencing map[string]uint64
}

func NewMemoryManager() *MemoryManager {
	return NewMemoryManagerWithClock(time.Now)
}

func NewMemoryManagerWithClock(now func() time.Time) *MemoryManager {
	if now == nil {
		now = time.Now
	}
	return &MemoryManager{now: now, leases: map[string]Lease{}, fencing: map[string]uint64{}}
}

func (m *MemoryManager) Acquire(ctx context.Context, key, owner string, ttl time.Duration) (Lease, error) {
	if err := validateLeaseInput(ctx, key, owner, ttl); err != nil {
		return Lease{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if current, ok := m.leases[key]; ok && now.Before(current.ExpiresAt) {
		return Lease{}, ErrLeaseHeld
	}
	m.fencing[key]++
	lease := Lease{Key: key, Owner: owner, FencingToken: m.fencing[key], ExpiresAt: now.Add(ttl)}
	m.leases[key] = lease
	return lease, nil
}

func (m *MemoryManager) Renew(ctx context.Context, lease Lease, ttl time.Duration) (Lease, error) {
	if err := validateLeaseInput(ctx, lease.Key, lease.Owner, ttl); err != nil {
		return Lease{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.leases[lease.Key]
	if !ok || current.Owner != lease.Owner || current.FencingToken != lease.FencingToken || !m.now().Before(current.ExpiresAt) {
		return Lease{}, ErrLeaseLost
	}
	current.ExpiresAt = m.now().Add(ttl)
	m.leases[lease.Key] = current
	return current, nil
}

func (m *MemoryManager) Release(ctx context.Context, lease Lease) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.leases[lease.Key]
	if !ok || current.Owner != lease.Owner || current.FencingToken != lease.FencingToken || !m.now().Before(current.ExpiresAt) {
		return ErrLeaseLost
	}
	delete(m.leases, lease.Key)
	return nil
}

func validateLeaseInput(ctx context.Context, key, owner string, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" || strings.TrimSpace(owner) == "" || ttl <= 0 {
		return errors.New("lease key, owner, and positive ttl are required")
	}
	return nil
}
