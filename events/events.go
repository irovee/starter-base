package events

import "context"

// Publisher publishes one event envelope to the configured event backbone.
type Publisher interface {
	Publish(ctx context.Context, event Envelope) error
}

// PublisherFunc adapts a function into a Publisher.
type PublisherFunc func(context.Context, Envelope) error

// Publish publishes an event.
func (f PublisherFunc) Publish(ctx context.Context, event Envelope) error {
	if f == nil {
		return nil
	}
	return f(ctx, event)
}

// Handler processes one consumed event. Returning an error leaves retry policy
// to the provider adapter.
type Handler interface {
	Handle(ctx context.Context, event Envelope) error
}

// HandlerFunc adapts a function into a Handler.
type HandlerFunc func(context.Context, Envelope) error

// Handle processes one consumed event.
func (f HandlerFunc) Handle(ctx context.Context, event Envelope) error {
	if f == nil {
		return nil
	}
	return f(ctx, event)
}

// Consumer starts a blocking consume loop until ctx is cancelled or the provider
// returns a terminal startup/runtime error.
type Consumer interface {
	Start(ctx context.Context, handler Handler) error
}

// ConsumerFunc adapts a function into a Consumer.
type ConsumerFunc func(context.Context, Handler) error

// Start begins consuming events.
func (f ConsumerFunc) Start(ctx context.Context, handler Handler) error {
	if f == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return f(ctx, handler)
}

// Provider groups optional event contracts for bootstrap dependency passing.
type Provider struct {
	Publisher          Publisher
	Consumer           Consumer
	DeadLetterConsumer Consumer
}

// NormalizeProvider fills missing event contracts with no-op behavior.
func NormalizeProvider(provider Provider) Provider {
	if provider.Publisher == nil {
		provider.Publisher = NopPublisher()
	}
	if provider.Consumer == nil {
		provider.Consumer = NopConsumer()
	}
	if provider.DeadLetterConsumer == nil {
		provider.DeadLetterConsumer = NopConsumer()
	}
	return provider
}

// NopPublisher returns a publisher that drops all events.
func NopPublisher() Publisher {
	return PublisherFunc(func(context.Context, Envelope) error { return nil })
}

// NopConsumer returns a consumer that waits for context cancellation.
func NopConsumer() Consumer {
	return ConsumerFunc(func(ctx context.Context, _ Handler) error {
		<-ctx.Done()
		return ctx.Err()
	})
}
