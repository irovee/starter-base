package coordination

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryManagerUsesFencingTokens(t *testing.T) {
	now := time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)
	manager := NewMemoryManagerWithClock(func() time.Time { return now })
	first, err := manager.Acquire(context.Background(), "job", "worker-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Acquire(context.Background(), "job", "worker-2", time.Minute); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("second Acquire() err = %v", err)
	}
	now = now.Add(time.Minute)
	second, err := manager.Acquire(context.Background(), "job", "worker-2", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.FencingToken <= first.FencingToken {
		t.Fatalf("fencing token did not increase: first=%d second=%d", first.FencingToken, second.FencingToken)
	}
	if _, err := manager.Renew(context.Background(), first, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale Renew() err = %v", err)
	}
	if err := manager.Release(context.Background(), first); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale Release() err = %v", err)
	}
}

func TestTenantLeaseKeyRejectsAmbiguousSegments(t *testing.T) {
	key, err := TenantLeaseKey("notification", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", "send", "job-1")
	if err != nil || key != "notification:01890f8e-7b6d-7cc0-88c4-dc0c0c07398f:send:job-1" {
		t.Fatalf("TenantLeaseKey() = %q, %v", key, err)
	}
	if _, err := TenantLeaseKey("notification", "tenant:2", "send", "job-1"); err == nil {
		t.Fatal("ambiguous lease segment unexpectedly accepted")
	}
}
