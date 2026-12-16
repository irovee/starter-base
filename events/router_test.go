package events

import (
	"context"
	"testing"
)

func TestRouterUsesExactSourceTypeAndVersion(t *testing.T) {
	called := 0
	router, err := NewRouter(Route{SourceModule: "project", EventType: "project.milestone.certified", Version: 1, Handler: HandlerFunc(func(context.Context, Envelope) error { called++; return nil })})
	if err != nil {
		t.Fatal(err)
	}
	if err := router.Handle(context.Background(), Envelope{SourceModule: "project", EventType: "project.milestone.certified", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("called=%d", called)
	}
	for _, envelope := range []Envelope{{SourceModule: "other", EventType: "project.milestone.certified", Version: 1}, {SourceModule: "project", EventType: "project.milestone.certified", Version: 2}} {
		if err := router.Handle(context.Background(), envelope); err == nil {
			t.Fatalf("expected unsupported contract for %#v", envelope)
		}
	}
}

func TestRouterRejectsDuplicateRegistration(t *testing.T) {
	handler := HandlerFunc(func(context.Context, Envelope) error { return nil })
	_, err := NewRouter(Route{SourceModule: "project", EventType: "project.milestone.certified", Version: 1, Handler: handler}, Route{SourceModule: "project", EventType: "project.milestone.certified", Version: 1, Handler: handler})
	if err == nil {
		t.Fatal("expected duplicate route error")
	}
}
