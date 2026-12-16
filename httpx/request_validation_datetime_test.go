package httpx

import (
	"errors"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestValidateMetadataRequestRequiresTimezoneForDateTime(t *testing.T) {
	definition := basemetadata.ResourceDefinition{Fields: map[string]basemetadata.FieldDefinition{
		"effective_at": {
			Name:        "Effective At",
			JSONName:    "effective_at",
			DataType:    basemetadata.DATETIME,
			Requestable: true,
			Creatable:   true,
		},
	}}
	opts := BindOptions{ResourceDefinition: definition, Operation: OperationCreate}

	err := validateMetadataRequest([]byte(`{"effective_at":"2026-08-13T20:49"}`), opts)
	var validationErr *baseerrors.ValidationErrors
	if !errors.As(err, &validationErr) {
		t.Fatalf("timezone-less datetime error = %v, want ValidationErrors", err)
	}
	if len(validationErr.Fields) != 1 || validationErr.Fields[0].Field != "effective_at" || validationErr.Fields[0].Tag != "type" {
		t.Fatalf("timezone-less datetime fields = %#v", validationErr.Fields)
	}

	for _, body := range []string{
		`{"effective_at":"2026-08-13T15:19:00Z"}`,
		`{"effective_at":"2026-08-13T20:49:00+05:30"}`,
	} {
		if err := validateMetadataRequest([]byte(body), opts); err != nil {
			t.Fatalf("RFC3339 datetime %s error = %v", body, err)
		}
	}
}
