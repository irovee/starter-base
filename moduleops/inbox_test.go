package moduleops

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/events"
)

type inboxStoreFunc func(context.Context, events.Envelope, events.Handler) (bool, error)

func (fn inboxStoreFunc) ProcessInbox(ctx context.Context, event events.Envelope, next events.Handler) (bool, error) {
	return fn(ctx, event, next)
}

func TestInboxHandlerDelegatesToStore(t *testing.T) {
	called := false
	store := inboxStoreFunc(func(ctx context.Context, event events.Envelope, next events.Handler) (bool, error) {
		if err := next.Handle(ctx, event); err != nil {
			return false, err
		}
		return true, nil
	})
	handler, err := NewInboxHandler(store, events.HandlerFunc(func(context.Context, events.Envelope) error {
		called = true
		return nil
	}))
	if err != nil {
		t.Fatalf("NewInboxHandler() error = %v", err)
	}
	if err := handler.Handle(context.Background(), events.Envelope{}); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if !called {
		t.Fatal("wrapped handler was not called")
	}
}

func TestInboxHandlerReturnsStoreError(t *testing.T) {
	want := errors.New("store failed")
	handler, err := NewInboxHandler(
		inboxStoreFunc(func(context.Context, events.Envelope, events.Handler) (bool, error) {
			return false, want
		}),
		events.HandlerFunc(func(context.Context, events.Envelope) error { return nil }),
	)
	if err != nil {
		t.Fatalf("NewInboxHandler() error = %v", err)
	}
	if err := handler.Handle(context.Background(), events.Envelope{}); !errors.Is(err, want) {
		t.Fatalf("Handle() error = %v, want %v", err, want)
	}
}

func TestValidateDeadLetterReplayRequiresGovernedEvidence(t *testing.T) {
	valid := DeadLetterReplay{ID: "dlq-1", ModuleName: "billing", TenantID: "018f0000-0000-7000-8000-000000000001", ActorID: "operator", Reason: "verified poison fix", CorrelationID: "corr-1", ExpectedEnvelopeDigest: "digest", CommandID: "cmd-1"}
	if err := ValidateDeadLetterReplay(valid); err != nil {
		t.Fatal(err)
	}
	valid.Reason = ""
	if err := ValidateDeadLetterReplay(valid); err == nil {
		t.Fatal("expected missing reason rejection")
	}
}

func TestDeadLetterReplayCommandDigestIsCanonicalAndChangeSensitive(t *testing.T) {
	command := DeadLetterReplay{
		ID: "dlq-1", ModuleName: "billing", TenantID: "018f0000-0000-7000-8000-000000000001",
		ActorID: "operator", Reason: "verified poison fix", CorrelationID: "corr-1",
		ExpectedEnvelopeDigest: strings.Repeat("a", 64), CommandID: "cmd-1",
	}
	first, err := command.CommandDigest()
	if err != nil {
		t.Fatal(err)
	}
	replay, err := command.CommandDigest()
	if err != nil || replay != first || !ValidSHA256Digest(first) {
		t.Fatalf("canonical replay digest first=%q replay=%q err=%v", first, replay, err)
	}
	changes := []struct {
		name string
		edit func(*DeadLetterReplay)
	}{
		{"dead letter", func(value *DeadLetterReplay) { value.ID = "dlq-2" }},
		{"module", func(value *DeadLetterReplay) { value.ModuleName = "analytics" }},
		{"tenant", func(value *DeadLetterReplay) { value.TenantID = "018f0000-0000-7000-8000-000000000002" }},
		{"actor", func(value *DeadLetterReplay) { value.ActorID = "other-operator" }},
		{"reason", func(value *DeadLetterReplay) { value.Reason = "changed reason" }},
		{"correlation", func(value *DeadLetterReplay) { value.CorrelationID = "corr-2" }},
		{"envelope", func(value *DeadLetterReplay) { value.ExpectedEnvelopeDigest = strings.Repeat("b", 64) }},
		{"command", func(value *DeadLetterReplay) { value.CommandID = "cmd-2" }},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			changed := command
			change.edit(&changed)
			digest, digestErr := changed.CommandDigest()
			if digestErr != nil {
				t.Fatal(digestErr)
			}
			if digest == first {
				t.Fatalf("changed %s retained command digest %s", change.name, digest)
			}
		})
	}
}

func TestGovernedDeadLetterReplayCommandDigestBindsStableCoordinatesOnly(t *testing.T) {
	command := GovernedDeadLetterReplay{
		DeadLetterReplay: DeadLetterReplay{
			ID: "dlq-1", ModuleName: "billing", TenantID: "018f0000-0000-7000-8000-000000000001",
			ActorID: "operator", Reason: "verified poison fix", CorrelationID: "corr-1",
			ExpectedEnvelopeDigest: strings.Repeat("a", 64), CommandID: "cmd-1",
		},
		ActorType: "service", SourceEvidenceID: "audit-1", ExpectedPayloadDigest: strings.Repeat("b", 64),
		ExpectedConsumerGroup: "billing-orders", ExpectedQueueFamily: "billing-orders-v1",
		OccurredAt: time.Date(2026, 8, 14, 1, 0, 0, 0, time.UTC),
	}
	first, err := command.CommandDigest()
	if err != nil {
		t.Fatal(err)
	}
	later := command
	later.OccurredAt = later.OccurredAt.Add(time.Hour)
	laterDigest, err := later.CommandDigest()
	if err != nil || laterDigest != first {
		t.Fatalf("server receipt time changed command digest: first=%s later=%s err=%v", first, laterDigest, err)
	}
	changes := []struct {
		name string
		edit func(*GovernedDeadLetterReplay)
	}{
		{"actor type", func(value *GovernedDeadLetterReplay) { value.ActorType = "other-service-type" }},
		{"source evidence", func(value *GovernedDeadLetterReplay) { value.SourceEvidenceID = "audit-2" }},
		{"payload digest", func(value *GovernedDeadLetterReplay) { value.ExpectedPayloadDigest = strings.Repeat("c", 64) }},
		{"consumer group", func(value *GovernedDeadLetterReplay) { value.ExpectedConsumerGroup = "other-group" }},
		{"queue family", func(value *GovernedDeadLetterReplay) { value.ExpectedQueueFamily = "other-family" }},
	}
	for _, change := range changes {
		changed := command
		change.edit(&changed)
		digest, digestErr := changed.CommandDigest()
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		if digest == first {
			t.Fatalf("changed %s retained governed command digest %s", change.name, digest)
		}
	}
}
