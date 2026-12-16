package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/objectstore"
)

func TestPresignRequestsAreTenantScoped(t *testing.T) {
	store, err := New(context.Background(), Config{Endpoint: "https://s3.example.com", Region: "us-east-1", Bucket: "artifacts", AccessKeyID: "access", SecretAccessKey: "secret", PathStyle: true})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	put, err := store.PresignPut(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/ai/run/a/v1.mp4", objectstore.PresignPutOptions{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", Type: objectstore.TypeVideo, Mime: "video/mp4", Size: 100, SHA256: strings.Repeat("a", 64), TTL: 15 * time.Minute})
	if err != nil {
		t.Fatalf("presign put: %v", err)
	}
	parsed, err := url.Parse(put.URL)
	if err != nil || !strings.Contains(parsed.Path, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/ai/run/a/v1.mp4") {
		t.Fatalf("presigned URL = %q, %v", put.URL, err)
	}
	if put.ExpiresAt.IsZero() || put.Headers["Content-Type"] != "video/mp4" {
		t.Fatalf("presigned request = %#v", put)
	}
	if _, err := store.PresignPut(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398b/file", objectstore.PresignPutOptions{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", TTL: time.Minute}); err == nil {
		t.Fatal("expected cross-tenant presign to fail")
	}
}

func TestHashCountingReaderDigestsExactlyWhatWasRead(t *testing.T) {
	payload := []byte("portable mobile build")
	counter, err := (&Store{}).seekableCounter(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(counter); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	if counter.digest() != hex.EncodeToString(sum[:]) {
		t.Fatalf("digest = %q, want sha256 of payload", counter.digest())
	}
	if counter.count != int64(len(payload)) {
		t.Fatalf("count = %d, want %d", counter.count, len(payload))
	}
	if _, err := counter.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(counter); err != nil {
		t.Fatal(err)
	}
	if counter.digest() != hex.EncodeToString(sum[:]) {
		t.Fatal("digest must survive rewind-and-reread for SDK retries")
	}
}
