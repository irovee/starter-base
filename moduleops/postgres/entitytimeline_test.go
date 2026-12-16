package postgres

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
)

func TestEntityTimelineProjectsExplicitScheduledJobExecution(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "auth", LeaseDuration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	tenantID := scope.New().String()
	jobID, runID := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	links := []entityflow.EntityLink{
		{EntityType: "auth.partner_onboarding_run", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "primary"},
		{EntityType: "workflow_instance", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "approval_workflow"},
	}
	metadata, err := entityflow.MetadataForEntityLinks(links, entityflow.Execution{
		Kind: entityflow.ExecutionKindScheduledJob, JobID: jobID,
		WorkflowID: "auth.partner-onboarding.approval.v4", ExecutionID: runID, Attempt: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	eventID := uuid.Must(uuid.NewV7()).String()
	if err := store.AddOutbox(context.Background(), moduleops.OutboxRecord{
		ID: eventID, AggregateID: links[0].EntityType + "/" + links[0].EntityID, AvailableAt: now,
		Envelope: events.Envelope{EventID: eventID, EventType: "auth.partner_onboarding.readiness_recorded", Version: 1, OccurredAt: now, TenantID: tenantID, SourceModule: "auth", Metadata: metadata},
	}); err != nil {
		t.Fatal(err)
	}

	for _, ref := range []entityflow.Ref{{EntityType: links[0].EntityType, EntityID: links[0].EntityID}, {EntityType: links[1].EntityType, EntityID: links[1].EntityID}} {
		rows, err := store.ListOutboxByEntity(context.Background(), tenantID, ref, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].EventID != eventID || rows[0].JobID != jobID || rows[0].ExecutionID != runID || rows[0].ExecutionAttempt != 2 || rows[0].ExecutionKind != entityflow.ExecutionKindScheduledJob {
			t.Fatalf("timeline projection for %+v = %+v", ref, rows)
		}
	}
}

func TestEntityTimelineCastsTextBackedPayloadsToJSONB(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, `CREATE TABLE event_outbox (
		id uuid PRIMARY KEY, tenant_id uuid NOT NULL, payload_json text NOT NULL,
		event_type text NOT NULL, status text NOT NULL, attempts integer NOT NULL,
		next_attempt_at timestamptz NOT NULL, delivered_at timestamptz, created_at timestamptz NOT NULL
	)`)
	pg.ExecSQL(t, `CREATE TABLE event_dead_letters (
		id uuid PRIMARY KEY, tenant_id uuid NOT NULL, envelope_json text NOT NULL,
		queue_family text NOT NULL, created_at timestamptz NOT NULL
	)`)
	store, err := NewStore(pg.DB, Config{Module: "auth", LeaseDuration: time.Minute, EntityTimelineOutbox: EntityTimelineOutboxMapping{
		AvailableAtColumn: "next_attempt_at", PublishedAtColumn: "delivered_at",
	}})
	if err != nil {
		t.Fatal(err)
	}
	tenantID := scope.New().String()
	ref := entityflow.Ref{EntityType: "auth.partner_onboarding_run", EntityID: uuid.Must(uuid.NewV7()).String()}
	related := entityflow.EntityLink{EntityType: "workflow_instance", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "approval_workflow"}
	eventID := uuid.Must(uuid.NewV7()).String()
	now := time.Now().UTC()
	metadata, err := entityflow.MetadataForEntityLinks([]entityflow.EntityLink{{EntityType: ref.EntityType, EntityID: ref.EntityID, Relation: "primary"}, related}, entityflow.Execution{})
	if err != nil {
		t.Fatal(err)
	}
	envelope := events.Envelope{
		EventID: eventID, EventType: "auth.partner_onboarding.readiness_recorded", Version: 1,
		OccurredAt: now, TenantID: tenantID, SourceModule: "auth", Metadata: metadata,
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	pg.ExecSQL(t, "INSERT INTO event_outbox (id,tenant_id,payload_json,event_type,status,attempts,next_attempt_at,created_at) VALUES (?,?,?,?,?,?,?,?)",
		eventID, tenantID, string(payload), envelope.EventType, "pending", 0, now, now)
	deadLetterID := uuid.Must(uuid.NewV7()).String()
	pg.ExecSQL(t, "INSERT INTO event_dead_letters (id,tenant_id,envelope_json,queue_family,created_at) VALUES (?,?,?,?,?)",
		deadLetterID, tenantID, string(payload), "auth-local", now)

	outbox, err := store.ListOutboxByEntity(context.Background(), tenantID, ref, 10)
	if err != nil {
		t.Fatalf("read text-backed outbox payload: %v", err)
	}
	if len(outbox) != 1 || outbox[0].EventID != eventID || len(outbox[0].EntityLinks) != 1 || outbox[0].EntityLinks[0].EntityID != related.EntityID {
		t.Fatalf("unexpected outbox projection: %+v", outbox)
	}
	deadLetters, err := store.ListDeadLettersByEntity(context.Background(), tenantID, ref, 10)
	if err != nil {
		t.Fatalf("read text-backed dead-letter payload: %v", err)
	}
	if len(deadLetters) != 1 || deadLetters[0].ID != deadLetterID || deadLetters[0].EventID != eventID {
		t.Fatalf("unexpected dead-letter projection: %+v", deadLetters)
	}
}
