package httpx

import (
	"testing"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/basemetadata"
)

func TestValidateMetadataRequestRequiresCanonicalUUIDv7References(t *testing.T) {
	definition := basemetadata.ResourceDefinition{Fields: map[string]basemetadata.FieldDefinition{
		"provider_id": basemetadata.ReferenceField("ProviderID", "provider_id", "AIProvider", "name", "not null", true, true, true, true, false),
	}}
	opts := BindOptions{ResourceDefinition: definition, Operation: OperationCreate}

	for _, body := range []string{
		`{"provider_id":"not-a-uuid"}`,
		`{"provider_id":"550e8400-e29b-41d4-a716-446655440000"}`,
		`{"provider_id":"018F0000-0000-7000-8000-000000000001"}`,
	} {
		if err := validateMetadataRequest([]byte(body), opts); err == nil {
			t.Fatalf("invalid reference %s was accepted", body)
		}
	}

	valid := uuid.Must(uuid.NewV7()).String()
	if err := validateMetadataRequest([]byte(`{"provider_id":"`+valid+`"}`), opts); err != nil {
		t.Fatalf("canonical UUIDv7 reference error = %v", err)
	}
}

func TestValidateMetadataRequestKeepsExternalReferencesAsStrings(t *testing.T) {
	definition := basemetadata.ResourceDefinition{Fields: map[string]basemetadata.FieldDefinition{
		"source_ref": basemetadata.ExternalReferenceField("SourceRef", "source_ref", "not null", true, true, true, true, false),
	}}
	opts := BindOptions{ResourceDefinition: definition, Operation: OperationCreate}
	if err := validateMetadataRequest([]byte(`{"source_ref":"provider/object/42"}`), opts); err != nil {
		t.Fatalf("external reference error = %v", err)
	}
}
