package moduleops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/events/deterministic"
	"github.com/irovee/starter-base/scope"
)

// deterministicUUIDv7 creates a stable UUIDv7 for an idempotent dead-letter
// event. The timestamp supplies UUIDv7 ordering and the scope is hashed into
// the random bits. It is a local port of the identity contract so this
// package does not import the identity owner package.
func deterministicUUIDv7(at time.Time, scopeValue string) (uuid.UUID, error) {
	if strings.TrimSpace(scopeValue) == "" {
		return uuid.Nil, fmt.Errorf("deterministic UUIDv7 scope is required")
	}
	digest := sha256.Sum256([]byte(scopeValue))
	return newDeterministicUUIDv7At(at, bytes.NewReader(digest[:]))
}

func newDeterministicUUIDv7At(at time.Time, entropy io.Reader) (uuid.UUID, error) {
	if entropy == nil {
		return uuid.Nil, fmt.Errorf("entropy reader is required")
	}
	millis := at.UTC().UnixMilli()
	if millis < 0 || uint64(millis) > 0x0000ffffffffffff {
		return uuid.Nil, fmt.Errorf("timestamp is outside UUIDv7 range")
	}
	var id uuid.UUID
	if _, err := io.ReadFull(entropy, id[:]); err != nil {
		return uuid.Nil, fmt.Errorf("read UUIDv7 entropy: %w", err)
	}
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], uint64(millis))
	copy(id[0:6], timestamp[2:8])
	id[6] = (id[6] & 0x0f) | 0x70
	id[8] = (id[8] & 0x3f) | 0x80
	return id, nil
}

type DeadLetterRedriveAuditEvidence struct {
	DeadLetterID, ModuleName, ConsumerGroup, QueueFamily string
	EnvelopeDigest, PayloadDigest, ErrorDigest           string
	Attempts                                             int
	TenantID                                             scope.ID
	EventID, CorrelationID                               string
	FailedAt                                             time.Time
}

type DeadLetterRedriveAuditWriter interface {
	RecordDeadLetterRedriveAudit(context.Context, DeadLetterRedriveAuditEvidence) (string, error)
}

type DeadLetterRedriveAuditWriterFunc func(context.Context, DeadLetterRedriveAuditEvidence) (string, error)

func (f DeadLetterRedriveAuditWriterFunc) RecordDeadLetterRedriveAudit(ctx context.Context, evidence DeadLetterRedriveAuditEvidence) (string, error) {
	return f(ctx, evidence)
}

type DeadLetterTransitionStore interface {
	RecordDeadLetterTransition(context.Context, DeadLetterRecord, DeadLetterRedriveAuditWriter) error
}

type DeterministicRedriveConfig struct {
	ModuleName, ConsumerGroup, QueueFamily string
	Store                                  DeadLetterTransitionStore
	AuditWriter                            DeadLetterRedriveAuditWriter
}

type DeterministicRedriveAdapter struct{ config DeterministicRedriveConfig }

func NewDeterministicRedriveAdapter(config DeterministicRedriveConfig) (*DeterministicRedriveAdapter, error) {
	if err := ValidateModuleKey(strings.TrimSpace(config.ModuleName)); err != nil {
		return nil, err
	}
	if strings.TrimSpace(config.ConsumerGroup) == "" || strings.TrimSpace(config.QueueFamily) == "" || config.Store == nil || config.AuditWriter == nil {
		return nil, fmt.Errorf("deterministic redrive requires consumer group, queue family, store and Audit writer")
	}
	return &DeterministicRedriveAdapter{config: config}, nil
}

func (adapter *DeterministicRedriveAdapter) RecordRedrive(ctx context.Context, evidence deterministic.RedriveEvidence) error {
	if adapter == nil {
		return fmt.Errorf("deterministic redrive adapter is required")
	}
	if evidence.QueueFamily != adapter.config.QueueFamily || evidence.ReceiveCount < 1 || strings.TrimSpace(evidence.LastError) == "" || evidence.FailedAt.IsZero() {
		return fmt.Errorf("deterministic redrive evidence does not match configured family or terminal delivery")
	}
	if err := evidence.Envelope.Validate(); err != nil {
		return fmt.Errorf("validate deterministic redrive envelope: %w", err)
	}
	tenantID, err := scope.Parse(evidence.Envelope.TenantID)
	if err != nil {
		return fmt.Errorf("parse deterministic redrive tenant: %w", err)
	}
	envelopeDigest, err := events.Digest(evidence.Envelope)
	if err != nil {
		return err
	}
	payloadDigest, err := events.PayloadDigest(evidence.Envelope)
	if err != nil {
		return err
	}
	deadLetterID, err := deterministicUUIDv7(evidence.Envelope.OccurredAt, adapter.config.ModuleName+"/"+adapter.config.ConsumerGroup+"/"+adapter.config.QueueFamily+"/"+evidence.Envelope.EventID+"/dead-letter")
	if err != nil {
		return fmt.Errorf("derive deterministic dead-letter ID: %w", err)
	}
	return adapter.config.Store.RecordDeadLetterTransition(ctx, DeadLetterRecord{
		ID: deadLetterID.String(), ModuleName: adapter.config.ModuleName, ConsumerGroup: adapter.config.ConsumerGroup,
		QueueFamily: adapter.config.QueueFamily, TenantID: tenantID.String(), Envelope: evidence.Envelope,
		EnvelopeDigest: envelopeDigest, PayloadDigest: payloadDigest, Attempts: evidence.ReceiveCount,
		ErrorDigest: DigestTerminalError(evidence.LastError), FailedAt: evidence.FailedAt.UTC(),
	}, adapter.config.AuditWriter)
}

var _ deterministic.RedriveSink = (*DeterministicRedriveAdapter)(nil)
