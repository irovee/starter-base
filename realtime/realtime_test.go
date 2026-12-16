package realtime

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestValidateTopic(t *testing.T) {
	for _, topic := range []string{"school.transport.trip.trip-1", "module.entity.id"} {
		if err := ValidateTopic(topic); err != nil {
			t.Fatalf("ValidateTopic(%q) error = %v", topic, err)
		}
	}
	for _, topic := range []string{"", "school.*", "school.transport.", "school transport.trip.1"} {
		if !errors.Is(ValidateTopic(topic), ErrInvalidTopic) {
			t.Fatalf("ValidateTopic(%q) did not return ErrInvalidTopic", topic)
		}
	}
}

func TestRegistryPublishScopesByTenant(t *testing.T) {
	registry := NewRegistry(1)
	connA, err := registry.Register("01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", "actor-a")
	if err != nil {
		t.Fatal(err)
	}
	connB, err := registry.Register("01890f8e-7b6d-7cc0-88c4-dc0c0c07398b", "actor-b")
	if err != nil {
		t.Fatal(err)
	}
	topic := "school.transport.trip.trip-1"
	if err := registry.Subscribe(connA, topic); err != nil {
		t.Fatal(err)
	}
	if err := registry.Subscribe(connB, topic); err != nil {
		t.Fatal(err)
	}

	sent, err := registry.Publish(context.Background(), NewEnvelope("event", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", topic, map[string]string{"id": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if sent != 1 {
		t.Fatalf("sent = %d, want 1", sent)
	}
	select {
	case got := <-connA.Messages():
		if got.TenantID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a" || got.Topic != topic {
			t.Fatalf("message = %+v, want 01890f8e-7b6d-7cc0-88c4-dc0c0c07398a topic", got)
		}
	default:
		t.Fatal("01890f8e-7b6d-7cc0-88c4-dc0c0c07398a connection did not receive message")
	}
	select {
	case got := <-connB.Messages():
		t.Fatalf("01890f8e-7b6d-7cc0-88c4-dc0c0c07398b connection received cross-tenant message: %+v", got)
	default:
	}
}

func TestUpgradeRequested(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Connection", "keep-alive, Upgrade")
	req.Header.Set("Upgrade", "websocket")
	if !UpgradeRequested(req) {
		t.Fatal("UpgradeRequested() = false, want true")
	}
}

func TestWebSocketAccept(t *testing.T) {
	got := websocketAccept("dGhlIHNhbXBsZSBub25jZQ==")
	if got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("accept = %q, want RFC6455 sample", got)
	}
}
