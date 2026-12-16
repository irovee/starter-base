package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryStoreCopiesValuesAndExpiresEntries(t *testing.T) {
	now := time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStoreWithClock(func() time.Time { return now })
	value := []byte("value")
	if err := store.Set(context.Background(), "key", value, time.Minute); err != nil {
		t.Fatal(err)
	}
	value[0] = 'X'
	got, err := store.Get(context.Background(), "key")
	if err != nil || string(got) != "value" {
		t.Fatalf("Get() = %q, %v", got, err)
	}
	got[0] = 'Y'
	again, _ := store.Get(context.Background(), "key")
	if string(again) != "value" {
		t.Fatal("returned cache values must be copies")
	}
	now = now.Add(time.Minute)
	if _, err := store.Get(context.Background(), "key"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired Get() err = %v", err)
	}
}

func TestTenantKeyRequiresIsolatedSegments(t *testing.T) {
	key, err := TenantKey("auth", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", "sessions", "user-1")
	if err != nil || key != "auth:01890f8e-7b6d-7cc0-88c4-dc0c0c07398f:sessions:user-1" {
		t.Fatalf("TenantKey() = %q, %v", key, err)
	}
	if _, err := TenantKey("auth", "", "sessions", "user-1"); err == nil {
		t.Fatal("blank tenant unexpectedly accepted")
	}
	if _, err := TenantKey("auth", "tenant:other", "sessions", "user-1"); err == nil {
		t.Fatal("ambiguous tenant segment unexpectedly accepted")
	}
}
