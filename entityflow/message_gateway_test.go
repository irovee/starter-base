package entityflow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

func testTenant(t *testing.T) string {
	t.Helper()
	return uuid.Must(uuid.NewV7()).String()
}

func testMessage(tenantID string) Message {
	return Message{
		ID:          NewMessageID(),
		TenantID:    tenantID,
		EntityType:  "Employee",
		EntityID:    "EMP-123",
		WorkflowID:  "tenant|Employee.Onboarding|Employee|EMP-123",
		ExecutionID: "exec-1",
		Type:        "hr.employee.onboarding_started",
		Version:     1,
		Payload:     []byte(`{"step":"validate"}`),
		CreatedAt:   time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC),
		Headers:     map[string]string{"priority": "high"},
	}
}

func TestMessageEnvelopeRoundTrip(t *testing.T) {
	message := testMessage(testTenant(t))
	message.Related = []EntityLink{{EntityType: "Billing.Subscription", EntityID: "sub-123", Relation: "created_by"}}
	envelope, err := message.ToEnvelope("hr", "actor-1")
	if err != nil {
		t.Fatal(err)
	}
	if envelope.SourceModule != "hr" || envelope.TenantID != message.TenantID {
		t.Fatalf("envelope lost routing identity: %+v", envelope)
	}
	if envelope.Metadata[MetadataEntityType] != "Employee" || envelope.Metadata[MetadataEntityID] != "EMP-123" {
		t.Fatalf("envelope lost entity identity: %+v", envelope.Metadata)
	}
	if err := envelope.Validate(); err != nil {
		t.Fatalf("mapped envelope must satisfy the Base envelope contract: %v", err)
	}
	back, err := FromEnvelope(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if back.EntityType != "Employee" || back.EntityID != "EMP-123" || back.Type != message.Type || len(back.Related) != 1 || back.Related[0] != message.Related[0] {
		t.Fatalf("round trip lost identity: %+v", back)
	}
	var payload map[string]any
	if err := json.Unmarshal(back.Payload, &payload); err != nil || payload["step"] != "validate" {
		t.Fatalf("round trip lost payload: %s", back.Payload)
	}
	if back.Headers["priority"] != "high" {
		t.Fatalf("round trip lost headers: %+v", back.Headers)
	}
}

func TestGatewayAddsCronExecutionContextAndRelatedEntityReferences(t *testing.T) {
	tenantID := testTenant(t)
	writer := &recordingWriter{}
	gateway, err := NewOutboxGateway(writer, "auth")
	if err != nil {
		t.Fatal(err)
	}
	message := testMessage(tenantID)
	message.WorkflowID = ""
	message.ExecutionID = ""
	message.Related = []EntityLink{{EntityType: "auth.tenant", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "customer_workspace"}}
	lease := moduleops.JobLease{Module: "auth", JobID: "019a0000-0000-7000-8000-000000000002", JobKey: "auth.partner-onboarding.approval.v4", RunID: "019a0000-0000-7000-8000-000000000001", TenantID: tenantID, Attempt: 3}
	ctx := moduleops.WithJobExecution(context.Background(), lease)
	if err := gateway.Send(ctx, message); err != nil {
		t.Fatal(err)
	}
	if len(writer.records) != 1 {
		t.Fatalf("outbox records=%d, want 1", len(writer.records))
	}
	envelope := writer.records[0].Envelope
	if envelope.Metadata[MetadataWorkflowID] != lease.JobKey || envelope.Metadata[MetadataExecutionID] != lease.RunID {
		t.Fatalf("cron execution context was not propagated: %#v", envelope.Metadata)
	}
	if envelope.Metadata[MetadataExecutionKind] != ExecutionKindScheduledJob || envelope.Metadata[MetadataJobID] != lease.JobID || envelope.Metadata[MetadataExecutionAttempt] != lease.Attempt {
		t.Fatalf("cron kind, job and attempt were not propagated: %#v", envelope.Metadata)
	}
	projected, err := FromEnvelope(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.Related) != 1 || projected.Related[0] != message.Related[0] || projected.ExecutionKind != ExecutionKindScheduledJob || projected.JobID != lease.JobID || projected.ExecutionAttempt != lease.Attempt {
		t.Fatalf("related entity links changed: %+v", projected.Related)
	}
}

func TestGatewayCopiesSagaEntityLinksIntoEvents(t *testing.T) {
	writer := &recordingWriter{}
	gateway, err := NewOutboxGateway(writer, "billing")
	if err != nil {
		t.Fatal(err)
	}
	message := testMessage(testTenant(t))
	message.EntityType, message.EntityID = "tenant", uuid.Must(uuid.NewV7()).String()
	message.WorkflowID, message.ExecutionID = "", ""
	message.Related = []EntityLink{{EntityType: "billing.subscription", EntityID: "subscription-1", Relation: "customer_subscription"}}
	links := []EntityLink{
		{EntityType: "billing.partner_checkout", EntityID: "checkout-1", Relation: "primary"},
		{EntityType: "partner", EntityID: "partner-1", Relation: "seller"},
		{EntityType: "tenant", EntityID: message.EntityID, Relation: "customer_workspace"},
	}
	ctx := WithExecution(context.Background(), Execution{Kind: ExecutionKindSagaStep, WorkflowID: "billing.partner_provisioning@1/tenant", ExecutionID: "run-1"})
	ctx = WithEntityLinks(ctx, links)
	if err := gateway.Send(ctx, message); err != nil {
		t.Fatal(err)
	}
	if len(writer.records) != 1 {
		t.Fatalf("outbox records=%d, want 1", len(writer.records))
	}
	projected, err := FromEnvelope(writer.records[0].Envelope)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.Related) != 3 || projected.ExecutionKind != ExecutionKindSagaStep || projected.ExecutionID != "run-1" {
		t.Fatalf("saga lineage was not copied to the event: %+v", projected)
	}
	for _, link := range projected.Related {
		if link.EntityType == message.EntityType && link.EntityID == message.EntityID {
			t.Fatalf("message primary entity was duplicated as related: %+v", projected.Related)
		}
	}
}

func TestMessageValidationRejects(t *testing.T) {
	tenantID := testTenant(t)
	cases := []Message{
		{EntityType: "Employee", EntityID: "EMP-123", Type: "hr.employee.started", Version: 1},
		{ID: NewMessageID(), TenantID: "not-a-uuid", EntityType: "Employee", EntityID: "EMP-123", Type: "hr.employee.started", Version: 1},
		{ID: NewMessageID(), TenantID: tenantID, EntityID: "EMP-123", Type: "hr.employee.started", Version: 1},
		{ID: NewMessageID(), TenantID: tenantID, EntityType: "Employee", Type: "hr.employee.started", Version: 1},
		{ID: NewMessageID(), TenantID: tenantID, EntityType: "Employee", EntityID: "EMP-123", Type: "shapeless", Version: 1},
		{ID: NewMessageID(), TenantID: tenantID, EntityType: "Employee", EntityID: "EMP-123", Type: "hr.employee.started", Version: 0},
		{ID: NewMessageID(), TenantID: tenantID, EntityType: "Employee", EntityID: "EMP-123", Type: "hr.employee.started", Version: 1, Payload: []byte(`[1,2]`)},
	}
	for i, message := range cases {
		if err := message.Validate(); err == nil {
			t.Fatalf("case %d must fail validation", i)
		}
	}
}

func TestFromEnvelopeRejectsMissingEntityIdentity(t *testing.T) {
	envelope := events.Envelope{
		EventID: "e1", EventType: "hr.employee.started", Version: 1,
		OccurredAt: time.Now().UTC(), TenantID: testTenant(t), SourceModule: "hr",
		Data: map[string]any{}, Metadata: map[string]any{},
	}
	if _, err := FromEnvelope(envelope); err == nil {
		t.Fatal("envelope without entityflow metadata must be rejected")
	}
}

type recordingWriter struct {
	records []moduleops.OutboxRecord
}

func (w *recordingWriter) AddOutbox(_ context.Context, record moduleops.OutboxRecord) error {
	w.records = append(w.records, record)
	return nil
}

type recordingPublisher struct {
	envelopes []events.Envelope
}

func (p *recordingPublisher) Publish(_ context.Context, envelope events.Envelope) error {
	p.envelopes = append(p.envelopes, envelope)
	return nil
}

// TestGatewayConformance proves identical observable semantics across the
// outbox and SNS adapters: same envelope shape, same entity metadata, same
// validation. Switching transports must not change business-visible meaning.
func TestGatewayConformance(t *testing.T) {
	tenantID := testTenant(t)
	message := testMessage(tenantID)

	writer := &recordingWriter{}
	outboxGateway, err := NewOutboxGateway(writer, "hr")
	if err != nil {
		t.Fatal(err)
	}
	if err := outboxGateway.Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(writer.records) != 1 {
		t.Fatalf("outbox gateway must append one record, got %d", len(writer.records))
	}
	record := writer.records[0]
	if record.ID != message.ID {
		t.Fatalf("outbox record id = %q, want %q", record.ID, message.ID)
	}
	if record.AggregateID != SagaBusinessKey(message.Ref()) {
		t.Fatalf("outbox aggregate = %q, want entity business key", record.AggregateID)
	}
	conformEnvelope(t, record.Envelope, message)

	publisher := &recordingPublisher{}
	snsGateway, err := NewSNSGateway(publisher, "hr")
	if err != nil {
		t.Fatal(err)
	}
	if err := snsGateway.Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(publisher.envelopes) != 1 {
		t.Fatalf("sns gateway must publish one envelope, got %d", len(publisher.envelopes))
	}
	conformEnvelope(t, publisher.envelopes[0], message)
}

func conformEnvelope(t *testing.T, envelope events.Envelope, message Message) {
	t.Helper()
	if err := envelope.Validate(); err != nil {
		t.Fatalf("gateway envelope must satisfy the Base envelope contract: %v", err)
	}
	back, err := FromEnvelope(envelope)
	if err != nil {
		t.Fatalf("gateway envelope must project back onto the canonical message: %v", err)
	}
	if back.EntityType != message.EntityType || back.EntityID != message.EntityID || back.Type != message.Type || back.TenantID != message.TenantID {
		t.Fatalf("gateway changed business-visible meaning: %+v", back)
	}
}

func TestGatewayRejectsInvalidMessage(t *testing.T) {
	writer := &recordingWriter{}
	gateway, err := NewOutboxGateway(writer, "hr")
	if err != nil {
		t.Fatal(err)
	}
	if err := gateway.Send(context.Background(), Message{}); err == nil {
		t.Fatal("gateway must reject invalid messages")
	}
	if len(writer.records) != 0 {
		t.Fatal("invalid message must not reach the outbox")
	}
}

func TestSelectProvider(t *testing.T) {
	aws := events.Config{Provider: events.ProviderAWSSNSSQS}
	if got := SelectProvider(aws, true); got != ProviderSNSSQS {
		t.Fatalf("direct aws send must select sns_sqs, got %q", got)
	}
	if got := SelectProvider(aws, false); got != ProviderOutbox {
		t.Fatalf("transactional aws send must stay on outbox, got %q", got)
	}
	noop := events.Config{Provider: events.ProviderNoop}
	if got := SelectProvider(noop, false); got != ProviderOutbox {
		t.Fatalf("transactional noop send must stay on outbox, got %q", got)
	}
	if !strings.EqualFold(string(SelectProvider(noop, true)), string(ProviderNoop)) {
		t.Fatalf("direct noop send must select noop, got %q", SelectProvider(noop, true))
	}
}
