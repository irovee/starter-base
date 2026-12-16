package secret

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLocalSecretStoreSealOpenRotateRedact(t *testing.T) {
	store := mustStore(t)
	ctx := context.Background()

	env, err := store.Seal(ctx, SealRequest{
		TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		Subject:  "account-1",
		Purpose:  "social_account",
		Secret:   Secret{Values: map[string]string{"access_token": "access-secret", "refresh_token": "refresh-secret"}},
	})
	if err != nil {
		t.Fatalf("Seal() error = %v", err)
	}
	if strings.Contains(string(env), "access-secret") || strings.Contains(string(env), "refresh-secret") {
		t.Fatalf("sealed envelope leaked plaintext: %s", env)
	}

	opened, err := store.Open(ctx, env)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if opened.Values["access_token"] != "access-secret" || opened.Values["refresh_token"] != "refresh-secret" {
		t.Fatalf("Open() values = %#v", opened.Values)
	}

	rotated, err := store.Rotate(ctx, env)
	if err != nil {
		t.Fatalf("Rotate() error = %v", err)
	}
	if rotated == env {
		t.Fatal("Rotate() returned identical envelope")
	}
	opened, err = store.Open(ctx, rotated)
	if err != nil {
		t.Fatalf("Open(rotated) error = %v", err)
	}
	if opened.Values["access_token"] != "access-secret" {
		t.Fatalf("Open(rotated) values = %#v", opened.Values)
	}
	if redacted := store.Redact(rotated); strings.Contains(redacted, "access-secret") || !strings.Contains(redacted, "[redacted]") {
		t.Fatalf("Redact() = %q", redacted)
	}
}

func TestRotatingLocalSecretStoreOpensPreviousKeyAndRotatesToActive(t *testing.T) {
	ctx := context.Background()
	oldStore, err := NewLocalSecretStore("v1", []byte("11111111111111111111111111111111"))
	if err != nil {
		t.Fatalf("NewLocalSecretStore old: %v", err)
	}
	oldEnvelope, err := oldStore.Seal(ctx, SealRequest{
		TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		Subject:  "environment-1",
		Purpose:  "testing.environment.credentials",
		Secret:   Secret{Values: map[string]string{"credentials": `{"api_key":"old"}`}},
	})
	if err != nil {
		t.Fatalf("old Seal: %v", err)
	}

	rotating, err := NewRotatingLocalSecretStore("v2", []byte("22222222222222222222222222222222"), map[string][]byte{
		"v1": []byte("11111111111111111111111111111111"),
	})
	if err != nil {
		t.Fatalf("NewRotatingLocalSecretStore: %v", err)
	}
	opened, err := rotating.Open(ctx, oldEnvelope)
	if err != nil {
		t.Fatalf("Open old envelope: %v", err)
	}
	if opened.Values["credentials"] != `{"api_key":"old"}` {
		t.Fatalf("Open old envelope values = %#v", opened.Values)
	}

	rotated, err := rotating.Rotate(ctx, oldEnvelope)
	if err != nil {
		t.Fatalf("Rotate old envelope: %v", err)
	}
	if !strings.Contains(string(rotated), `"key_id":"v2"`) {
		t.Fatalf("rotated envelope did not use active key: %s", rotated)
	}
	activeOnly, err := NewLocalSecretStore("v2", []byte("22222222222222222222222222222222"))
	if err != nil {
		t.Fatalf("NewLocalSecretStore active: %v", err)
	}
	if _, err := activeOnly.Open(ctx, oldEnvelope); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("active-only old open error = %v, want ErrInvalidKey", err)
	}
	if _, err := activeOnly.Open(ctx, rotated); err != nil {
		t.Fatalf("active-only rotated open: %v", err)
	}
}

func TestLocalSecretStoreErrors(t *testing.T) {
	if _, err := NewLocalSecretStore("bad", []byte("short")); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("NewLocalSecretStore short key error = %v, want ErrInvalidKey", err)
	}

	store := mustStore(t)
	if _, err := store.Open(context.Background(), Envelope("not-json")); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("Open malformed error = %v, want ErrInvalidEnvelope", err)
	}
	if _, err := (*LocalSecretStore)(nil).Seal(context.Background(), SealRequest{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil Seal error = %v, want ErrUnavailable", err)
	}
}

func mustStore(t *testing.T) *LocalSecretStore {
	t.Helper()
	store, err := NewLocalSecretStore("test", []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("NewLocalSecretStore() error = %v", err)
	}
	return store
}
