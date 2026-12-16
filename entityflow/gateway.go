package entityflow

import (
	"context"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

// Provider selects the transport behind a Gateway. Switching providers is
// configuration; business code calling Gateway.Send never changes.
type Provider string

const (
	// ProviderOutbox publishes through the module-local transactional outbox
	// (event_outbox + unified worker + events.Publisher). The message commits
	// atomically with the calling business transaction.
	ProviderOutbox Provider = "outbox"
	// ProviderSNSSQS publishes directly to the configured SNS/SQS backbone via
	// the Base event ports. Use only when the caller has no business
	// transaction to atomically join.
	ProviderSNSSQS Provider = "sns_sqs"
	// ProviderNoop drops messages. Valid for tests and local development only;
	// production runtimes must never silently use it for required delivery.
	ProviderNoop Provider = "noop"
)

// Gateway is the transport-neutral send port owned by Base. Implementations
// adapt the canonical Message onto an existing transport.
type Gateway interface {
	Send(ctx context.Context, message Message) error
}

// OutboxGateway publishes through the module-local transactional outbox. The
// caller must execute Send inside the business transaction carrying the
// repository GORM handle so the outbox row commits atomically with source
// state. Delivery itself remains the unified worker's job.
type OutboxGateway struct {
	writer       moduleops.OutboxWriter
	sourceModule string
	actor        func(ctx context.Context) string
	availableAt  func() time.Time
}

// NewOutboxGateway builds a Gateway over a moduleops outbox writer. The
// writer is the module-owned repository port; no SQL lives here.
func NewOutboxGateway(writer moduleops.OutboxWriter, sourceModule string) (*OutboxGateway, error) {
	if writer == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "outbox writer is required", nil)
	}
	if strings.TrimSpace(sourceModule) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "source module is required", nil)
	}
	return &OutboxGateway{writer: writer, sourceModule: strings.TrimSpace(sourceModule)}, nil
}

// WithActor binds an actor resolver used as the envelope actor. When unset,
// envelopes carry no actor.
func (g *OutboxGateway) WithActor(resolve func(ctx context.Context) string) *OutboxGateway {
	g.actor = resolve
	return g
}

// Send validates the message, maps it onto the single Base envelope, and
// appends one outbox record in the caller's transaction.
func (g *OutboxGateway) Send(ctx context.Context, message Message) error {
	if g == nil || g.writer == nil {
		return baseerrors.New(baseerrors.KindValidation, "outbox gateway is required", nil)
	}
	if err := bindExecution(ctx, &message); err != nil {
		return err
	}
	actor := ""
	if g.actor != nil {
		actor = g.actor(ctx)
	}
	envelope, err := message.ToEnvelope(g.sourceModule, actor)
	if err != nil {
		return err
	}
	envelope = envelope.Normalize(nil)
	if err := envelope.Validate(); err != nil {
		return err
	}
	availableAt := time.Now().UTC()
	if g.availableAt != nil {
		availableAt = g.availableAt().UTC()
	}
	return g.writer.AddOutbox(ctx, moduleops.OutboxRecord{
		ID:          envelope.EventID,
		AggregateID: SagaBusinessKey(message.Ref()),
		Envelope:    envelope,
		AvailableAt: availableAt,
	})
}

// SNSGateway publishes through the configured Base event backbone (SNS/SQS
// via the event ports, LocalStack substitutes locally). It performs no
// persistence itself: use the outbox provider whenever the send must commit
// atomically with business state.
type SNSGateway struct {
	publisher    events.Publisher
	sourceModule string
	actor        func(ctx context.Context) string
}

// NewSNSGateway builds a Gateway over an events.Publisher. The publisher
// comes from the Base event ports and never leaks broker SDKs into modules.
func NewSNSGateway(publisher events.Publisher, sourceModule string) (*SNSGateway, error) {
	if publisher == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "event publisher is required", nil)
	}
	if strings.TrimSpace(sourceModule) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "source module is required", nil)
	}
	return &SNSGateway{publisher: publisher, sourceModule: strings.TrimSpace(sourceModule)}, nil
}

// WithActor binds an actor resolver used as the envelope actor.
func (g *SNSGateway) WithActor(resolve func(ctx context.Context) string) *SNSGateway {
	g.actor = resolve
	return g
}

// Send validates the message, maps it onto the single Base envelope, and
// publishes it to the configured backbone.
func (g *SNSGateway) Send(ctx context.Context, message Message) error {
	if g == nil || g.publisher == nil {
		return baseerrors.New(baseerrors.KindValidation, "sns gateway is required", nil)
	}
	if err := bindExecution(ctx, &message); err != nil {
		return err
	}
	actor := ""
	if g.actor != nil {
		actor = g.actor(ctx)
	}
	envelope, err := message.ToEnvelope(g.sourceModule, actor)
	if err != nil {
		return err
	}
	return g.publisher.Publish(ctx, envelope.Normalize(nil))
}

func bindExecution(ctx context.Context, message *Message) error {
	execution, ok := ExecutionFromContext(ctx)
	if ok && strings.TrimSpace(message.WorkflowID) != "" && strings.TrimSpace(message.WorkflowID) != strings.TrimSpace(execution.WorkflowID) {
		return baseerrors.New(baseerrors.KindConflict, "message workflow ID conflicts with execution context", nil)
	}
	if ok && strings.TrimSpace(message.ExecutionID) != "" && strings.TrimSpace(message.ExecutionID) != strings.TrimSpace(execution.ExecutionID) {
		return baseerrors.New(baseerrors.KindConflict, "message execution ID conflicts with execution context", nil)
	}
	if ok && strings.TrimSpace(message.ExecutionKind) != "" && strings.TrimSpace(message.ExecutionKind) != strings.TrimSpace(execution.Kind) {
		return baseerrors.New(baseerrors.KindConflict, "message execution kind conflicts with execution context", nil)
	}
	if ok && strings.TrimSpace(message.JobID) != "" && strings.TrimSpace(message.JobID) != strings.TrimSpace(execution.JobID) {
		return baseerrors.New(baseerrors.KindConflict, "message job ID conflicts with execution context", nil)
	}
	if ok && message.ExecutionAttempt != 0 && message.ExecutionAttempt != execution.Attempt {
		return baseerrors.New(baseerrors.KindConflict, "message execution attempt conflicts with execution context", nil)
	}
	if ok && strings.TrimSpace(message.ExecutionKind) == "" {
		message.ExecutionKind = strings.TrimSpace(execution.Kind)
	}
	if ok && strings.TrimSpace(message.JobID) == "" {
		message.JobID = strings.TrimSpace(execution.JobID)
	}
	if ok && strings.TrimSpace(message.WorkflowID) == "" {
		message.WorkflowID = strings.TrimSpace(execution.WorkflowID)
	}
	if ok && strings.TrimSpace(message.ExecutionID) == "" {
		message.ExecutionID = strings.TrimSpace(execution.ExecutionID)
	}
	if ok && message.ExecutionAttempt == 0 {
		message.ExecutionAttempt = execution.Attempt
	}
	boundLinks := EntityLinksFromContext(ctx)
	if err := ValidateEntityLinks(boundLinks); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(message.Related)+len(boundLinks))
	for _, link := range message.Related {
		seen[link.EntityType+"\x00"+link.EntityID+"\x00"+link.Relation] = struct{}{}
	}
	for _, link := range boundLinks {
		if strings.TrimSpace(link.EntityType) == strings.TrimSpace(message.EntityType) && strings.TrimSpace(link.EntityID) == strings.TrimSpace(message.EntityID) {
			continue
		}
		key := link.EntityType + "\x00" + link.EntityID + "\x00" + link.Relation
		if _, exists := seen[key]; exists {
			continue
		}
		message.Related = append(message.Related, link)
		seen[key] = struct{}{}
	}
	if err := ValidateEntityLinks(message.Related); err != nil {
		return err
	}
	return nil
}

// SelectProvider maps Base event configuration onto the gateway provider so
// switching SNS to database delivery (or the reverse) is configuration, never
// business-code change. Direct backbone sends require an explicit opt-in
// because they cannot commit atomically with business state.
func SelectProvider(cfg events.Config, direct bool) Provider {
	if direct && strings.EqualFold(strings.TrimSpace(cfg.Provider), events.ProviderAWSSNSSQS) {
		return ProviderSNSSQS
	}
	if strings.EqualFold(strings.TrimSpace(cfg.Provider), events.ProviderNoop) && direct {
		return ProviderNoop
	}
	return ProviderOutbox
}

// NewSNSBackedGateway builds a direct-backbone gateway from an events
// provider, for sends with no business transaction to join.
func NewSNSBackedGateway(provider events.Provider, sourceModule string) (Gateway, error) {
	provider = events.NormalizeProvider(provider)
	return NewSNSGateway(provider.Publisher, sourceModule)
}
