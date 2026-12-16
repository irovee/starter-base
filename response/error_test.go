package response

import (
	"errors"
	"net/http"
	"testing"

	baseerrors "github.com/irovee/starter-base/errors"
)

func TestErrorEnvelopeUsesStableCodeAndHidesCause(t *testing.T) {
	status, body := Error(baseerrors.NewWithCode(
		baseerrors.KindInternal,
		baseerrors.CodeRepositoryDenied,
		"repository permission denied",
		errors.New(`ERROR: permission denied for table secret_table`),
	))
	if status != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", status)
	}
	if body.Code != baseerrors.CodeRepositoryDenied {
		t.Fatalf("expected stable code, got %#v", body)
	}
	if body.Message != "repository permission denied" {
		t.Fatalf("expected safe message, got %#v", body)
	}
}

func TestErrorEnvelopeIncludesValidationDetails(t *testing.T) {
	status, body := Error(baseerrors.NewValidationErrors("validation failed", []baseerrors.FieldError{
		{Field: "email", Tag: "email", Message: "email must be an email"},
	}))
	if status != http.StatusBadRequest || body.Code != baseerrors.CodeValidationFailed {
		t.Fatalf("unexpected validation envelope: status=%d body=%#v", status, body)
	}
	if body.Details == nil {
		t.Fatalf("expected validation details, got %#v", body)
	}
}
