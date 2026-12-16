package events

import (
	"context"
	"fmt"
	"strings"
)

// Route identifies one exact public event contract.
type Route struct {
	SourceModule string
	EventType    string
	Version      int
	Handler      Handler
}

type routeKey struct {
	sourceModule string
	eventType    string
	version      int
}

// Router dispatches envelopes without type or version guessing.
type Router struct{ routes map[routeKey]Handler }

func NewRouter(routes ...Route) (*Router, error) {
	router := &Router{routes: make(map[routeKey]Handler, len(routes))}
	for _, route := range routes {
		key := routeKey{strings.TrimSpace(route.SourceModule), strings.TrimSpace(route.EventType), route.Version}
		if key.sourceModule == "" || key.eventType == "" || key.version < 1 || route.Handler == nil {
			return nil, fmt.Errorf("event route requires source module, type, positive version and handler")
		}
		if _, exists := router.routes[key]; exists {
			return nil, fmt.Errorf("duplicate event route %s/%s/v%d", key.sourceModule, key.eventType, key.version)
		}
		router.routes[key] = route.Handler
	}
	return router, nil
}

func (router *Router) Handle(ctx context.Context, envelope Envelope) error {
	if router == nil {
		return fmt.Errorf("event router is required")
	}
	key := routeKey{strings.TrimSpace(envelope.SourceModule), strings.TrimSpace(envelope.EventType), envelope.Version}
	handler, exists := router.routes[key]
	if !exists {
		return fmt.Errorf("unsupported event contract %s/%s/v%d", key.sourceModule, key.eventType, key.version)
	}
	return handler.Handle(ctx, envelope)
}
