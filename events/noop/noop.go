// Package noop exposes dependency-free no-op event adapters.
package noop

import "github.com/irovee/starter-base/events"

// NewProvider returns no-op publisher and consumer contracts.
func NewProvider() events.Provider {
	return events.Provider{
		Publisher: events.NopPublisher(),
		Consumer:  events.NopConsumer(),
	}
}
