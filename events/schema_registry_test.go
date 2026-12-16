package events

import (
	"errors"
	"testing"
	"time"
)

func TestSchemaRegistryValidatesExactVersionAndOwner(t *testing.T) {
	registry, err := NewSchemaRegistry(SchemaDefinition{
		EventType: "auth.user.created", Version: 1, SourceModule: "auth", SchemaID: "auth.user.created.v1",
		Payload: PayloadValidatorFunc(func(payload map[string]any) error {
			if payload["user_id"] == "" || payload["user_id"] == nil {
				return errors.New("user_id is required")
			}
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope := Envelope{
		EventID: "event-1", EventType: "auth.user.created", Version: 1,
		OccurredAt: time.Now(), SourceModule: "auth", Data: map[string]any{"user_id": "user-1"},
	}
	if err := registry.Validate(envelope); err != nil {
		t.Fatal(err)
	}
	envelope.Version = 2
	if err := registry.Validate(envelope); !errors.Is(err, ErrSchemaNotRegistered) {
		t.Fatalf("unknown version err = %v", err)
	}
	envelope.Version = 1
	envelope.SourceModule = "other"
	if err := registry.Validate(envelope); err == nil {
		t.Fatal("wrong source module unexpectedly accepted")
	}
}

func TestSchemaRegistryDefinitionsAreImmutableAndSorted(t *testing.T) {
	registry, err := NewSchemaRegistry(
		SchemaDefinition{EventType: "billing.invoice.created", Version: 2, SourceModule: "billing", SchemaID: "billing.invoice.created.v2"},
		SchemaDefinition{EventType: "auth.user.created", Version: 1, SourceModule: "auth", SchemaID: "auth.user.created.v1"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(SchemaDefinition{EventType: "auth.user.created", Version: 1, SourceModule: "auth", SchemaID: "replacement"}); err == nil {
		t.Fatal("duplicate schema version unexpectedly replaced")
	}
	definitions := registry.Definitions()
	if len(definitions) != 2 || definitions[0].EventType != "auth.user.created" {
		t.Fatalf("definitions are not sorted: %#v", definitions)
	}
}
