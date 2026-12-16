package entityflow

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOutboxMappingProjectsExistingRow(t *testing.T) {
	mapping := OutboxMapping{
		IDColumn:           "id",
		TenantIDColumn:     "tenant_id",
		EntityTypeFallback: "Employee",
		EntityIDColumn:     "employee_id",
		TypeColumn:         "event_type",
		VersionColumn:      "event_version",
		PayloadColumn:      "payload",
		CreatedAtColumn:    "created_at",
		CorrelationColumn:  "correlation_id",
		ExecutionKind:      ExecutionKindScheduledJob,
	}
	tenantID := uuid.Must(uuid.NewV7()).String()
	row := ExistingRow{
		"id": "msg-1", "tenant_id": tenantID, "employee_id": "EMP-123",
		"event_type": "hr.employee.onboarding_started", "event_version": 2,
		"payload": `{"step":"validate"}`, "created_at": "2026-10-27T12:00:00Z",
		"correlation_id": "corr-1",
	}
	message, err := mapping.ProjectRow(row)
	if err != nil {
		t.Fatal(err)
	}
	if message.EntityType != "Employee" || message.EntityID != "EMP-123" || message.Version != 2 || message.CorrelationID != "corr-1" || message.ExecutionKind != ExecutionKindScheduledJob {
		t.Fatalf("projection lost columns: %+v", message)
	}
}

func TestOutboxMappingRejects(t *testing.T) {
	if _, err := (OutboxMapping{}).ProjectRow(ExistingRow{}); err == nil {
		t.Fatal("empty mapping must be rejected")
	}
	mapping := OutboxMapping{
		IDColumn: "id", TenantIDColumn: "tenant_id", EntityTypeFallback: "Employee",
		EntityIDColumn: "employee_id", TypeColumn: "event_type", PayloadColumn: "payload",
	}
	if _, err := mapping.ProjectRow(ExistingRow{"id": "m", "tenant_id": "x", "employee_id": "e", "event_type": "hr.employee.started", "payload": `[1]`}); err == nil {
		t.Fatal("non-object payload must be rejected")
	}
}

type stubOutbox struct{ rows []OutboxEvidence }

func (s stubOutbox) ListOutboxByEntity(_ context.Context, _ string, _ Ref, _ int) ([]OutboxEvidence, error) {
	return s.rows, nil
}

type stubInbox struct{ rows []InboxEvidence }

func (s stubInbox) ListInboxByEventIDs(_ context.Context, _ string, _ []string) ([]InboxEvidence, error) {
	return s.rows, nil
}

type stubDead struct{ rows []DeadLetterEvidence }

func (s stubDead) ListDeadLettersByEntity(_ context.Context, _ string, _ Ref, _ int) ([]DeadLetterEvidence, error) {
	return s.rows, nil
}

type stubSaga struct{ rows []SagaRunEvidence }

func (s stubSaga) ListSagaRunsByEntity(_ context.Context, _ string, _ Ref, _ int) ([]SagaRunEvidence, error) {
	return s.rows, nil
}

func contextWithTenant(t *testing.T) context.Context {
	t.Helper()
	return WithScopeTenantID(context.Background(), uuid.Must(uuid.NewV7()).String())
}

func TestTimelineOrdersStuckCommunication(t *testing.T) {
	now := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
	service, err := NewService(
		stubOutbox{rows: []OutboxEvidence{
			{OutboxID: "o1", EventID: "e1", EventType: "hr.employee.started", ExecutionKind: ExecutionKindScheduledJob, JobID: "job-1", WorkflowID: "hr.employee.onboarding", ExecutionID: "run-1", ExecutionAttempt: 2, Status: "failed", Attempts: 3, CreatedAt: now.Add(-time.Hour), AvailableAt: now.Add(-time.Hour)},
			{OutboxID: "o2", EventID: "e2", EventType: "hr.employee.verified", Status: "pending", Attempts: 0, CreatedAt: now.Add(-30 * time.Minute), AvailableAt: now.Add(-30 * time.Minute)},
		}},
		stubInbox{rows: []InboxEvidence{
			{EventID: "e1", EventType: "hr.employee.started", Status: "pending", ReceivedAt: now.Add(-50 * time.Minute)},
		}},
		stubDead{rows: []DeadLetterEvidence{
			{ID: "d1", EventID: "e0", EventType: "hr.employee.invited", Group: "hr-events", CreatedAt: now.Add(-2 * time.Hour)},
		}},
		stubSaga{rows: []SagaRunEvidence{
			{RunID: "r1", Definition: "onboarding", Version: 3, EntityLinks: []EntityLink{{EntityType: "Employee", EntityID: "EMP-123", Relation: "primary"}}, Status: "running", UpdatedAt: now.Add(-10 * time.Minute)},
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	events, err := service.Timeline(contextWithTenant(t), TimelineQuery{EntityType: "Employee", EntityID: "EMP-123"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 timeline rows, got %d", len(events))
	}
	for i := 1; i < len(events); i++ {
		if events[i].OccurredAt.Before(events[i-1].OccurredAt) {
			t.Fatal("timeline must be time-ordered oldest first")
		}
	}
	if events[0].Kind != EvidenceDeadLetter || events[len(events)-1].Kind != EvidenceSagaRun {
		t.Fatalf("unexpected timeline order: %+v", events)
	}
	failed := events[1]
	if failed.Kind != EvidenceOutbox || failed.Status != "failed" {
		t.Fatalf("failed outbox must surface the stuck signal: %+v", failed)
	}
	if failed.ExecutionKind != ExecutionKindScheduledJob || failed.JobID != "job-1" || failed.ExecutionID != "run-1" || failed.ExecutionAttempt != 2 {
		t.Fatalf("timeline must retain exact scheduled execution links: %+v", failed)
	}
}

func TestTimelineRequiresTenantAndEntity(t *testing.T) {
	service, err := NewService(stubOutbox{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Timeline(context.Background(), TimelineQuery{EntityType: "E", EntityID: "1"}); err == nil {
		t.Fatal("timeline without tenant context must fail closed")
	}
	if _, err := service.Timeline(contextWithTenant(t), TimelineQuery{}); err == nil {
		t.Fatal("timeline without entity identity must fail closed")
	}
}
