package moduleops

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/irovee/starter-base/events"
)

type outboxStoreStub struct {
	leases    []OutboxLease
	published int
	failed    int
	dead      int
	terminal  int
	failure   OutboxTerminalFailure
}

func (store *outboxStoreStub) ClaimOutbox(context.Context, string, time.Time, int) ([]OutboxLease, error) {
	return store.leases, nil
}
func (store *outboxStoreStub) MarkOutboxPublished(context.Context, OutboxLease, time.Time) error {
	store.published++
	return nil
}
func (store *outboxStoreStub) MarkOutboxFailed(context.Context, OutboxLease, time.Time, time.Time, string) error {
	store.failed++
	return nil
}
func (store *outboxStoreStub) MarkOutboxDeadLettered(context.Context, OutboxLease, time.Time, string) error {
	store.dead++
	return nil
}
func (store *outboxStoreStub) MarkOutboxTerminalFailure(ctx context.Context, lease OutboxLease, failedAt time.Time, reason string, handler OutboxTerminalFailureHandler) error {
	store.terminal++
	store.failure = OutboxTerminalFailure{OutboxID: lease.ID, EventID: lease.Envelope.EventID, EventType: lease.Envelope.EventType, EventVersion: lease.Envelope.Version, Attempt: lease.Attempt, FailedAt: failedAt, ErrorDigest: DigestTerminalError(reason)}
	_, err := handler.ReconciliationEvent(ctx, store.failure)
	return err
}

type publisherStub struct{ err error }

func (publisher publisherStub) Publish(context.Context, events.Envelope) error { return publisher.err }

func TestOutboxDispatcherPublishesAndAcknowledges(t *testing.T) {
	store := &outboxStoreStub{leases: []OutboxLease{{ID: "event-1", Envelope: events.Envelope{EventID: "event-1"}}}}
	dispatcher, err := NewOutboxDispatcher(OutboxDispatcherConfig{Name: "outbox", WorkerID: "worker", PollInterval: time.Second, RetryBackoff: time.Second, BatchSize: 10}, store, publisherStub{})
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.published != 1 || store.failed != 0 {
		t.Fatalf("unexpected acknowledgements: published=%d failed=%d", store.published, store.failed)
	}
}

func TestOutboxDispatcherSchedulesFailedPublish(t *testing.T) {
	store := &outboxStoreStub{leases: []OutboxLease{{ID: "event-1", Envelope: events.Envelope{EventID: "event-1"}}}}
	dispatcher, err := NewOutboxDispatcher(OutboxDispatcherConfig{Name: "outbox", WorkerID: "worker", PollInterval: time.Second, RetryBackoff: time.Second, BatchSize: 10}, store, publisherStub{err: errors.New("unavailable")})
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.published != 0 || store.failed != 1 {
		t.Fatalf("unexpected acknowledgements: published=%d failed=%d", store.published, store.failed)
	}
}

func TestOutboxDispatcherDeadLettersAtMaximumAttempts(t *testing.T) {
	store := &outboxStoreStub{leases: []OutboxLease{{ID: "event-1", Attempt: 3, Envelope: events.Envelope{EventID: "event-1"}}}}
	dispatcher, err := NewOutboxDispatcher(OutboxDispatcherConfig{Name: "outbox", WorkerID: "worker", PollInterval: time.Second, RetryBackoff: time.Second, BatchSize: 10, MaxAttempts: 3}, store, publisherStub{err: errors.New("unavailable")})
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.dead != 1 || store.failed != 0 {
		t.Fatalf("unexpected terminal acknowledgements: dead=%d failed=%d", store.dead, store.failed)
	}
}

func TestOutboxDispatcherInvokesTerminalFailureHandlerAtMaximumAttempts(t *testing.T) {
	store := &outboxStoreStub{leases: []OutboxLease{{ID: "outbox-1", Attempt: 3, Envelope: events.Envelope{EventID: "event-1", EventType: "sales.order.confirmed", Version: 1}}}}
	called := 0
	handler := OutboxTerminalFailureHandlerFunc(func(_ context.Context, failure OutboxTerminalFailure) (OutboxRecord, error) {
		called++
		if failure.OutboxID != "outbox-1" || failure.EventID != "event-1" || failure.Attempt != 3 || len(failure.ErrorDigest) != 64 {
			t.Fatalf("unexpected terminal failure: %+v", failure)
		}
		return OutboxRecord{}, nil
	})
	dispatcher, err := NewOutboxDispatcher(OutboxDispatcherConfig{Name: "outbox", WorkerID: "worker", PollInterval: time.Second, RetryBackoff: time.Second, BatchSize: 10, MaxAttempts: 3, TerminalFailureHandler: handler}, store, publisherStub{err: errors.New("unavailable")})
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called != 1 || store.terminal != 1 || store.dead != 0 || store.failed != 0 {
		t.Fatalf("terminal=%d called=%d dead=%d failed=%d", store.terminal, called, store.dead, store.failed)
	}
}
