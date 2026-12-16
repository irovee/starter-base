package aws

import (
	"context"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/observability"
)

// NewProviderFromConfig creates an AWS SNS/SQS provider from shared config.
func NewProviderFromConfig(ctx context.Context, cfg events.Config, logger observability.Logger) (events.Provider, error) {
	if err := cfg.Validate(); err != nil {
		return events.Provider{}, err
	}
	publisher, err := NewPublisherFromConfig(ctx, cfg)
	if err != nil {
		return events.Provider{}, err
	}
	provider := events.Provider{Publisher: publisher, Consumer: events.NopConsumer()}
	if cfg.ConsumerEnabled {
		consumer, err := NewConsumerFromConfig(ctx, cfg, logger)
		if err != nil {
			return events.Provider{}, err
		}
		provider.Consumer = consumer
	}
	if cfg.DLQConsumerEnabled {
		consumer, err := NewDeadLetterConsumerFromConfig(ctx, cfg, logger)
		if err != nil {
			return events.Provider{}, err
		}
		provider.DeadLetterConsumer = consumer
	}
	return events.NormalizeProvider(provider), nil
}
