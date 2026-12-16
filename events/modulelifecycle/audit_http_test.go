package modulelifecycle

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/serviceclient"
)

func TestAuditRetentionClientUsesTrustedOAuthTargetMetadata(t *testing.T) {
	tenantID := uuid.Must(uuid.NewV7()).String()
	var calls atomic.Int32
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		if request.Method != http.MethodPost || request.URL.Path != "/v1/internal/retention-decisions:resolve" {
			t.Fatalf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer service-token" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := request.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("Content-Type = %q", got)
		}
		if got := request.Header.Get("X-Tenant-ID"); got != tenantID {
			t.Fatalf("X-Tenant-ID = %q", got)
		}
		if got := request.Header.Get(serviceclient.HeaderRequestID); got != "attempt-123" {
			t.Fatalf("X-Request-ID = %q", got)
		}
		if got := request.Header.Get(serviceclient.HeaderIdempotencyKey); got != "attempt-123" {
			t.Fatalf("Idempotency-Key = %q", got)
		}
		body := `{"decision_id":"decision-123","decision":"retain","disposition":"delete","policy_version_id":"policy-v1","evidence_ref":"audit://retention/decision-123","decision_digest":"digest-123","retain_until":"2030-01-02T03:04:05Z","legal_hold_ids":[]}`
		if calls.Load() == 3 {
			body += `{}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})}

	factory, err := serviceclient.NewFactory(serviceclient.Config{
		HTTPClient: httpClient,
		TokenSource: serviceclient.TokenSourceFunc(func(context.Context, string) (string, error) {
			return "service-token", nil
		}),
		Targets: []serviceclient.Target{{Name: "audit", BaseURL: "https://audit.internal", Audience: "audit-api", Scopes: []string{"audit.retention_decision.execute"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	target, err := factory.Client("audit")
	if err != nil {
		t.Fatal(err)
	}
	client := AuditRetentionClient{Target: target}
	input := RetentionEvidenceRequest{
		Request: PurgeRequest{JobID: "job-123", AttemptID: "attempt-123", Generation: 1, TenantID: tenantID, AppID: "app-123", ModuleKey: "ai", DueAt: time.Now().UTC()},
		Step:    PurgeStep{Key: "ai_records", Table: "ai_records", RetentionClass: "ai_record"}, ManifestVersion: "ai-purge-v1", ManifestHash: "manifest-digest", SnapshotAnchor: time.Now().UTC(),
	}
	for range 2 {
		evidence, err := client.ResolveRetentionEvidence(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		if evidence.Reference != "audit://retention/decision-123" || evidence.Decision != "retain" || evidence.Disposition != "delete" || evidence.DecisionDigest != "digest-123" {
			t.Fatalf("unexpected evidence: %#v", evidence)
		}
	}
	if _, err := client.ResolveRetentionEvidence(context.Background(), input); err == nil {
		t.Fatal("expected trailing Audit JSON rejection")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("Audit calls = %d, want 3", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}
