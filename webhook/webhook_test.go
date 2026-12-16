package webhook

import (
	"testing"
	"time"
)

func TestHMACSHA256SignerVerifiesExactPayload(t *testing.T) {
	signer := HMACSHA256Signer{}
	timestamp := time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)
	signature, err := signer.Sign([]byte("secret"), []byte(`{"id":"1"}`), timestamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := signer.Verify([]byte("secret"), []byte(`{"id":"1"}`), timestamp, signature, timestamp, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := signer.Verify([]byte("secret"), []byte(`{"id":"2"}`), timestamp, signature, timestamp, time.Minute); err == nil {
		t.Fatal("tampered payload unexpectedly verified")
	}
	if err := signer.Verify([]byte("secret"), []byte(`{"id":"1"}`), timestamp, signature, timestamp.Add(2*time.Minute), time.Minute); err == nil {
		t.Fatal("stale timestamp unexpectedly verified")
	}
}

func TestDeliveryRequiresHTTPSOutsideLoopback(t *testing.T) {
	delivery := Delivery{ID: "delivery-1", Endpoint: "http://example.test/hook", EventType: "auth.user.created", EventVersion: 1}
	if err := delivery.Validate(); err == nil {
		t.Fatal("non-local HTTP endpoint unexpectedly accepted")
	}
	delivery.Endpoint = "http://127.0.0.1:9000/hook"
	if err := delivery.Validate(); err != nil {
		t.Fatal(err)
	}
	signature, _ := (HMACSHA256Signer{}).Sign([]byte("secret"), nil, time.Unix(10, 0))
	headers, err := SignedHeaders(delivery, time.Unix(10, 0), signature)
	if err != nil {
		t.Fatal(err)
	}
	if headers[HeaderDeliveryID] != "delivery-1" || headers[HeaderEventVersion] != "1" || headers[HeaderTimestamp] != "10" {
		t.Fatalf("unexpected webhook headers: %#v", headers)
	}
}
