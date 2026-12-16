package modulelifecycle

import (
	"context"
	"testing"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

type purgeRecorder struct{ calls int }

func (r *purgeRecorder) AcceptPurge(context.Context, events.Envelope, PurgeRequest, PurgeManifest, time.Time) (bool, error) {
	r.calls++
	return true, nil
}

func TestPurgeEventRoundTripAndHandler(t *testing.T) {
	now := time.Date(2026, 7, 27, 10, 0, 0, 0, time.UTC)
	request := PurgeRequest{JobID: "job-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	event, err := NewPurgeRequested(request, now)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParsePurgeRequested(event)
	if err != nil || parsed != request {
		t.Fatalf("parse: parsed=%+v err=%v", parsed, err)
	}
	purger := &purgeRecorder{}
	manifest := PurgeManifest{Module: "crm", Version: "1", Steps: []PurgeStep{{Key: "records", Table: "records", Scope: PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: PurgeDelete}}}
	handler := Handler{ModuleKey: "crm", Manifest: manifest, Store: purger, Now: func() time.Time { return now.Add(time.Minute) }}
	if err := handler.Handle(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if purger.calls != 1 {
		t.Fatalf("unexpected calls: %d", purger.calls)
	}
}

func TestPurgeHandlerIgnoresAnotherModule(t *testing.T) {
	now := time.Now().UTC()
	event, err := NewPurgeRequested(PurgeRequest{JobID: "job-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}, now)
	if err != nil {
		t.Fatal(err)
	}
	purger := &purgeRecorder{}
	if err := (Handler{ModuleKey: "finance", Manifest: PurgeManifest{Module: "finance"}, Store: purger}).Handle(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if purger.calls != 0 {
		t.Fatal("foreign module purge was processed")
	}
}

func TestPurgeCompletionNormalizesEmptyRetentionEvidenceToArray(t *testing.T) {
	now := time.Now().UTC()
	event, err := NewPurgeCompletedWithResult(PurgeRequest{
		JobID: "job-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "payment", DueAt: now,
	}, PurgeResult{ManifestVersion: "payment-v1", ManifestHash: "hash", ResultDigest: "digest"}, now)
	if err != nil {
		t.Fatal(err)
	}
	refs, ok := event.Data["retention_evidence_refs"].([]string)
	if !ok || refs == nil || len(refs) != 0 {
		t.Fatalf("retention evidence references = %#v, want non-nil empty array", event.Data["retention_evidence_refs"])
	}
}

func TestPurgeWorkerUsesPostgresSupportedRecurringConcurrency(t *testing.T) {
	worker := &PurgeWorker{config: PurgeWorkerConfig{
		PollInterval: time.Second,
		MaxAttempts:  3,
		RetryBackoff: time.Second,
	}}
	registration := worker.JobRegistration()
	if got := registration.Definition.Concurrency; got != moduleops.ConcurrencyForbid {
		t.Fatalf("purge concurrency = %q, want %q", got, moduleops.ConcurrencyForbid)
	}
}
