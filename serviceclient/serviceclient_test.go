package serviceclient

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestClientBuildsTrustedServiceRequest(t *testing.T) {
	var audience string
	factory, err := NewFactory(Config{
		Targets: []Target{{Name: "audit", BaseURL: "https://audit.example/base", Audience: "audit-api"}},
		TokenSource: TokenSourceFunc(func(_ context.Context, requested string) (string, error) {
			audience = requested
			return "service-token", nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	client, err := factory.Client("audit")
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRequestMetadata(context.Background(), RequestMetadata{
		TenantID: StringTenant("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"), RequestID: "request-1", TraceParent: "trace-1",
		IdempotencyKey: "operation-1", ActorUserID: "user-1", CorrelationID: "correlation-1",
		CausationID: "causation-1", Purpose: "tenant_onboarding",
	})
	request, err := client.NewRequest(ctx, http.MethodPost, "v1/events?limit=1", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := request.URL.String(), "https://audit.example/base/v1/events?limit=1"; got != want {
		t.Fatalf("URL = %q, want %q", got, want)
	}
	if audience != "audit-api" || request.Header.Get("Authorization") != "Bearer service-token" {
		t.Fatalf("service credential was not acquired for the configured audience")
	}
	for header, want := range map[string]string{
		"X-Tenant-ID": "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", HeaderRequestID: "request-1", HeaderTraceParent: "trace-1",
		HeaderIdempotencyKey: "operation-1", HeaderActorUserID: "user-1", HeaderCorrelationID: "correlation-1",
		HeaderCausationID: "causation-1", HeaderPurpose: "tenant_onboarding",
	} {
		if got := request.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if request.Header.Get("Cookie") != "" {
		t.Fatal("browser cookies must not be propagated")
	}
}

func TestFactoryAndClientRejectUnsafeTargets(t *testing.T) {
	tests := []Config{
		{Targets: []Target{{Name: "x", BaseURL: "/relative"}}},
		{Targets: []Target{{Name: "x", BaseURL: "https://example.test", TenantHeader: "Authorization"}}},
		{Targets: []Target{{Name: "x", BaseURL: "https://example.test"}, {Name: "x", BaseURL: "https://other.test"}}},
	}
	for _, config := range tests {
		if _, err := NewFactory(config); err == nil {
			t.Fatalf("NewFactory(%+v) unexpectedly succeeded", config)
		}
	}
	factory, err := NewFactory(Config{Targets: []Target{{Name: "x", BaseURL: "https://example.test/base"}}})
	if err != nil {
		t.Fatal(err)
	}
	client, _ := factory.Client("x")
	for _, unsafePath := range []string{"https://attacker.test/x", "../secret", ""} {
		if _, err := client.NewRequest(context.Background(), http.MethodGet, unsafePath, nil); err == nil {
			t.Fatalf("unsafe path %q unexpectedly succeeded", unsafePath)
		}
	}
}
