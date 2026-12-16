package memory

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/objectstore"
)

func TestStoreRoundTripAndTenantIsolation(t *testing.T) {
	store := New()
	body := []byte("artifact")
	obj, err := store.Put(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/ai/run/a/v1.txt", bytes.NewReader(body), objectstore.PutOptions{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", Type: objectstore.TypeDocument, Mime: "text/plain", Size: int64(len(body))})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if obj.SHA256 == "" || obj.Size != int64(len(body)) {
		t.Fatalf("object metadata = %#v", obj)
	}
	reader, head, err := store.Get(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", obj.Key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer reader.Close()
	got, _ := io.ReadAll(reader)
	if !bytes.Equal(got, body) || head.SHA256 != obj.SHA256 {
		t.Fatalf("round trip = %q, %#v", got, head)
	}
	if _, err := store.Head(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398b", obj.Key); err == nil {
		t.Fatal("expected cross-tenant head to fail")
	}
	if _, err := store.PresignGet(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398b", obj.Key, time.Minute); err == nil {
		t.Fatal("expected cross-tenant presign to fail")
	}
}

func TestStoreRejectsIntegrityMismatch(t *testing.T) {
	store := New()
	for name, opts := range map[string]objectstore.PutOptions{
		"size": {TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", Size: 99},
		"hash": {TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", SHA256: strings.Repeat("0", 64)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.Put(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/file", strings.NewReader("x"), opts); err == nil {
				t.Fatal("expected integrity error")
			}
		})
	}
}

func TestStoreExpiryAndDelete(t *testing.T) {
	store := New()
	current := time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return current }
	obj, err := store.Put(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/file", strings.NewReader("x"), objectstore.PutOptions{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", TTL: time.Minute})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	current = current.Add(2 * time.Minute)
	if _, err := store.Head(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", obj.Key); err == nil {
		t.Fatal("expected expired object to be unavailable")
	}
	if count, err := store.PurgeExpired(context.Background(), current); err != nil || count != 1 {
		t.Fatalf("purge = %d, %v", count, err)
	}
}
