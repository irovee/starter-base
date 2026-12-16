package moduleops

import (
	"context"
	"fmt"

	"github.com/irovee/starter-base/events"
)

// InboxStore atomically reserves an event, invokes its handler, and records
// successful processing. It returns false for an already processed event.
type InboxStore interface {
	ProcessInbox(context.Context, events.Envelope, events.Handler) (bool, error)
}

// InboxHandler adds durable duplicate suppression to an event handler.
type InboxHandler struct {
	store InboxStore
	next  events.Handler
}

func NewInboxHandler(store InboxStore, next events.Handler) (*InboxHandler, error) {
	if store == nil {
		return nil, fmt.Errorf("inbox store is required")
	}
	if next == nil {
		return nil, fmt.Errorf("inbox handler is required")
	}
	return &InboxHandler{store: store, next: next}, nil
}

func (handler *InboxHandler) Handle(ctx context.Context, event events.Envelope) error {
	_, err := handler.store.ProcessInbox(ctx, event, handler.next)
	return err
}
