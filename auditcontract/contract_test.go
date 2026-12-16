package auditcontract

import (
	"reflect"
	"testing"
	"time"
)

func TestEnvelopeNormalizesChangedFields(t *testing.T) {
	record := Record{
		EventID:       "evt-1",
		OccurredAt:    time.Unix(1, 0).UTC(),
		SourceModule:  "crm",
		Actor:         Actor{Type: ActorUser, ID: "user-1"},
		Category:      CategoryData,
		Action:        "update",
		Resource:      "contact",
		Outcome:       OutcomeSuccess,
		ChangedFields: []string{"name", " email ", "name", ""},
	}

	envelope, err := Envelope(record)
	if err != nil {
		t.Fatalf("Envelope() error = %v", err)
	}
	if envelope.EventType != EventType || envelope.Version != Version {
		t.Fatalf("unexpected envelope identity: %#v", envelope)
	}
	decoded, err := RecordFromEnvelope(envelope)
	if err != nil {
		t.Fatalf("RecordFromEnvelope() error = %v", err)
	}
	got := decoded.ChangedFields
	want := []string{"email", "name"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed fields = %#v, want %#v", got, want)
	}
}

func TestRecordFromEnvelopeRejectsUnknownFields(t *testing.T) {
	record := Record{
		EventID:      "evt-1",
		OccurredAt:   time.Unix(1, 0).UTC(),
		SourceModule: "crm",
		Actor:        Actor{Type: ActorSystem},
		Category:     CategorySystem,
		Action:       "reconcile",
		Resource:     "contact",
		Outcome:      OutcomeSuccess,
	}
	envelope, err := Envelope(record)
	if err != nil {
		t.Fatalf("Envelope() error = %v", err)
	}
	envelope.Data["unexpected"] = true
	if _, err := RecordFromEnvelope(envelope); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestValidateDefinitionRejectsIncompleteEnabledDefinition(t *testing.T) {
	err := ValidateDefinition(Definition{Enabled: true, Category: CategoryData})
	if err == nil {
		t.Fatal("expected validation error")
	}
}
