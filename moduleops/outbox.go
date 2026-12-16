package moduleops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/scope"
)

type OutboxLease struct {
	ID       string
	WorkerID string
	Envelope events.Envelope
	Attempt  int
}

type OutboxRecord struct {
	ID          string
	AggregateID string
	Envelope    events.Envelope
	AvailableAt time.Time
}

type OutboxWriter interface {
	AddOutbox(ctx context.Context, record OutboxRecord) error
}

type PublishedOutboxReplay struct {
	OutboxID, ModuleName, TenantID, ExpectedEnvelopeDigest      string
	CommandID, ActorID, Reason, CorrelationID, SourceEvidenceID string
	OccurredAt                                                  time.Time
}

type PublishedOutboxReplayReceipt struct {
	CommandID, OriginalOutboxID, ReplayOutboxID, CorrelationID string
	AcceptedAt                                                 time.Time
}

type PublishedOutboxRecoveryStore interface {
	InspectPublishedOutbox(context.Context, string, string, string) ([]PublishedOutboxCandidate, error)
	SchedulePendingOutbox(context.Context, PublishedOutboxReplay) (PublishedOutboxReplayReceipt, error)
	ReplayPublishedOutbox(context.Context, PublishedOutboxReplay) (PublishedOutboxReplayReceipt, error)
}

type PublishedOutboxCandidate struct {
	OutboxID, EventID, EventType, CorrelationID, EnvelopeDigest, ResultDigest, Status string
}

func (command PublishedOutboxReplay) Validate() error {
	for name, value := range map[string]string{"outbox_id": command.OutboxID, "module": command.ModuleName, "tenant": command.TenantID, "expected_envelope_digest": command.ExpectedEnvelopeDigest, "command_id": command.CommandID, "actor_id": command.ActorID, "reason": command.Reason, "correlation_id": command.CorrelationID, "source_evidence_id": command.SourceEvidenceID} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("published outbox replay %s is required", name)
		}
	}
	if command.OccurredAt.IsZero() {
		return fmt.Errorf("published outbox replay occurred_at is required")
	}
	return nil
}

type OutboxStore interface {
	ClaimOutbox(ctx context.Context, workerID string, now time.Time, limit int) ([]OutboxLease, error)
	MarkOutboxPublished(ctx context.Context, lease OutboxLease, publishedAt time.Time) error
	MarkOutboxFailed(ctx context.Context, lease OutboxLease, failedAt, retryAt time.Time, reason string) error
}

type UnifiedOutboxStore interface {
	OutboxStore
	ClaimOutboxByID(ctx context.Context, id, workerID string, now time.Time) (OutboxLease, error)
}

const OutboxPublishJobKey = "base.outbox.publish"

type outboxJobPayload struct {
	OutboxID string `json:"outbox_id"`
}

type OutboxDeadLetterStore interface {
	MarkOutboxDeadLettered(ctx context.Context, lease OutboxLease, failedAt time.Time, reason string) error
}

type OutboxTerminalFailure struct {
	EvidenceID   string
	OutboxID     string
	EventID      string
	EventType    string
	EventVersion int
	AggregateID  string
	TenantID     scope.ID
	Attempt      int
	FailedAt     time.Time
	ErrorDigest  string
}

type OutboxTerminalFailureHandler interface {
	ReconciliationEvent(context.Context, OutboxTerminalFailure) (OutboxRecord, error)
}

type OutboxTerminalFailureHandlerFunc func(context.Context, OutboxTerminalFailure) (OutboxRecord, error)

func (function OutboxTerminalFailureHandlerFunc) ReconciliationEvent(ctx context.Context, failure OutboxTerminalFailure) (OutboxRecord, error) {
	return function(ctx, failure)
}

type OutboxTerminalFailureStore interface {
	MarkOutboxTerminalFailure(context.Context, OutboxLease, time.Time, string, OutboxTerminalFailureHandler) error
}

type OutboxDispatcherConfig struct {
	Name                   string
	WorkerID               string
	PollInterval           time.Duration
	RetryBackoff           time.Duration
	BatchSize              int
	MaxAttempts            int
	TerminalFailureHandler OutboxTerminalFailureHandler
}

type OutboxDispatcher struct {
	config    OutboxDispatcherConfig
	store     OutboxStore
	publisher events.Publisher
	now       func() time.Time
}

func NewOutboxDispatcher(config OutboxDispatcherConfig, store OutboxStore, publisher events.Publisher) (*OutboxDispatcher, error) {
	if strings.TrimSpace(config.Name) == "" || strings.TrimSpace(config.WorkerID) == "" {
		return nil, fmt.Errorf("outbox dispatcher name and worker ID are required")
	}
	if config.PollInterval <= 0 || config.RetryBackoff < 0 || config.BatchSize < 1 || config.MaxAttempts < 0 {
		return nil, fmt.Errorf("outbox dispatcher intervals and positive batch size are required")
	}
	if store == nil || publisher == nil {
		return nil, fmt.Errorf("outbox store and publisher are required")
	}
	return &OutboxDispatcher{config: config, store: store, publisher: publisher, now: time.Now}, nil
}

func (dispatcher *OutboxDispatcher) Name() string { return dispatcher.config.Name }

func (dispatcher *OutboxDispatcher) JobRegistration() JobRegistration {
	return JobRegistration{Definition: dispatcher.JobDefinition(), Handler: dispatcher}
}

func (dispatcher *OutboxDispatcher) Run(ctx context.Context) error {
	schedulerStore, ok := dispatcher.store.(SchedulerStore)
	if !ok {
		return fmt.Errorf("outbox store does not support unified background work")
	}
	moduleStore, ok := dispatcher.store.(interface{ ModuleName() string })
	if !ok || strings.TrimSpace(moduleStore.ModuleName()) == "" {
		return fmt.Errorf("outbox store does not expose its module identity")
	}
	definition := dispatcher.JobDefinition()
	worker, err := NewWorker(WorkerConfig{
		Module: moduleStore.ModuleName(), Name: dispatcher.config.Name, WorkerID: dispatcher.config.WorkerID,
		PollInterval: dispatcher.config.PollInterval, LeaseDuration: 3 * dispatcher.config.PollInterval,
		BatchSize: dispatcher.config.BatchSize, MaxConcurrency: dispatcher.config.BatchSize,
	}, schedulerStore, []JobDefinition{definition}, map[string]JobHandler{OutboxPublishJobKey: dispatcher})
	if err != nil {
		return err
	}
	return worker.Run(ctx)
}

func (dispatcher *OutboxDispatcher) RunOnce(ctx context.Context) error {
	now := dispatcher.now().UTC()
	leases, err := dispatcher.store.ClaimOutbox(ctx, dispatcher.config.WorkerID, now, dispatcher.config.BatchSize)
	if err != nil {
		return fmt.Errorf("claim outbox events: %w", err)
	}
	for _, lease := range leases {
		if err := dispatcher.publisher.Publish(ctx, lease.Envelope); err != nil {
			failedAt := dispatcher.now().UTC()
			if dispatcher.config.MaxAttempts > 0 && lease.Attempt >= dispatcher.config.MaxAttempts {
				if dispatcher.config.TerminalFailureHandler != nil {
					store, ok := dispatcher.store.(OutboxTerminalFailureStore)
					if !ok {
						return fmt.Errorf("record terminal outbox event %s: store does not support terminal failure handler", lease.ID)
					}
					if storeErr := store.MarkOutboxTerminalFailure(ctx, lease, failedAt, err.Error(), dispatcher.config.TerminalFailureHandler); storeErr != nil {
						return fmt.Errorf("record terminal outbox event %s: %w", lease.ID, storeErr)
					}
					continue
				}
				store, ok := dispatcher.store.(OutboxDeadLetterStore)
				if !ok {
					return fmt.Errorf("record dead-lettered outbox event %s: store does not support terminal failure", lease.ID)
				}
				if storeErr := store.MarkOutboxDeadLettered(ctx, lease, failedAt, err.Error()); storeErr != nil {
					return fmt.Errorf("record dead-lettered outbox event %s: %w", lease.ID, storeErr)
				}
				continue
			}
			if storeErr := dispatcher.store.MarkOutboxFailed(ctx, lease, failedAt, failedAt.Add(dispatcher.config.RetryBackoff), err.Error()); storeErr != nil {
				return fmt.Errorf("record failed outbox event %s: %w", lease.ID, storeErr)
			}
			continue
		}
		if err := dispatcher.store.MarkOutboxPublished(ctx, lease, dispatcher.now().UTC()); err != nil {
			return fmt.Errorf("mark outbox event %s published: %w", lease.ID, err)
		}
	}
	return nil
}

// HandleJob publishes exactly the outbox row referenced by a unified work
// item. It performs no polling; retry ownership remains with scheduled_jobs.
func (dispatcher *OutboxDispatcher) HandleJob(ctx context.Context, job JobLease) error {
	store, ok := dispatcher.store.(UnifiedOutboxStore)
	if !ok {
		return fmt.Errorf("outbox store does not support unified work")
	}
	decoder := json.NewDecoder(bytes.NewReader(job.Payload))
	decoder.DisallowUnknownFields()
	var payload outboxJobPayload
	if err := decoder.Decode(&payload); err != nil {
		return fmt.Errorf("decode unified outbox job payload: %w", err)
	}
	if strings.TrimSpace(payload.OutboxID) == "" {
		return fmt.Errorf("decode unified outbox job payload: outbox_id is required")
	}
	lease, err := store.ClaimOutboxByID(ctx, payload.OutboxID, job.WorkerID, dispatcher.now().UTC())
	if err != nil {
		return err
	}
	if err := dispatcher.publisher.Publish(ctx, lease.Envelope); err != nil {
		failedAt := dispatcher.now().UTC()
		if dispatcher.config.MaxAttempts > 0 && job.Attempt >= dispatcher.config.MaxAttempts {
			if dispatcher.config.TerminalFailureHandler != nil {
				terminalStore, ok := dispatcher.store.(OutboxTerminalFailureStore)
				if !ok {
					return fmt.Errorf("record terminal outbox event %s: store does not support terminal failure handler", lease.ID)
				}
				return terminalStore.MarkOutboxTerminalFailure(ctx, lease, failedAt, err.Error(), dispatcher.config.TerminalFailureHandler)
			}
			deadLetterStore, ok := dispatcher.store.(OutboxDeadLetterStore)
			if !ok {
				return fmt.Errorf("record terminal outbox event %s: store does not support terminal failure", lease.ID)
			}
			return deadLetterStore.MarkOutboxDeadLettered(ctx, lease, failedAt, err.Error())
		}
		if storeErr := dispatcher.store.MarkOutboxFailed(ctx, lease, failedAt, failedAt, err.Error()); storeErr != nil {
			return storeErr
		}
		return err
	}
	return dispatcher.store.MarkOutboxPublished(ctx, lease, dispatcher.now().UTC())
}

func (dispatcher *OutboxDispatcher) JobDefinition() JobDefinition {
	maxAttempts := dispatcher.config.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 8
	}
	return JobDefinition{
		Key: OutboxPublishJobKey, Timeout: time.Minute, Concurrency: ConcurrencyAllow,
		Retry: RetryPolicy{MaxAttempts: maxAttempts, Backoff: dispatcher.config.RetryBackoff, MaxBackoff: time.Minute},
	}
}

func DigestTerminalError(reason string) string {
	digest := sha256.Sum256([]byte(reason))
	return fmt.Sprintf("%x", digest[:])
}
