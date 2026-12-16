package moduleops

import (
	"context"
	"fmt"
	"time"

	"github.com/irovee/starter-base/events/deterministic"
)

const TechnicalRecoveryReplayWindow = 24 * time.Hour

var TechnicalRecoveryRetryDelays = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

type DeliveryAttemptStore interface {
	RecordDeliveryAttempt(context.Context, deterministic.AttemptEvidence) error
}
type DeliveryAttemptAdapter struct{ store DeliveryAttemptStore }

func NewDeliveryAttemptAdapter(store DeliveryAttemptStore) (*DeliveryAttemptAdapter, error) {
	if store == nil {
		return nil, fmt.Errorf("delivery attempt store is required")
	}
	return &DeliveryAttemptAdapter{store: store}, nil
}
func (a *DeliveryAttemptAdapter) RecordAttempt(ctx context.Context, evidence deterministic.AttemptEvidence) error {
	if a == nil || a.store == nil {
		return fmt.Errorf("delivery attempt adapter is required")
	}
	return a.store.RecordDeliveryAttempt(ctx, evidence)
}

var _ deterministic.AttemptSink = (*DeliveryAttemptAdapter)(nil)
