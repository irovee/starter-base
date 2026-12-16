package httpx

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
)

type bindTestRequest struct {
	DocumentID string  `json:"document_id"`
	Note       *string `json:"note,omitempty"`
}

type metadataBindTestRequest struct {
	DocumentID *string `json:"document_id,omitempty"`
	Status     any     `json:"status,omitempty"`
	Count      any     `json:"count,omitempty"`
	SecretRef  string  `json:"secret_ref,omitempty"`
}

func TestBindJSONBodyRejectsNullForNonNullableField(t *testing.T) {
	c := bindTestContext(`{"document_id":null}`)

	var req bindTestRequest
	_, err := BindJSONBody(c, &req)
	if err == nil {
		t.Fatal("expected validation error")
	}
	var validationErr *baseerrors.ValidationErrors
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected validation errors, got %T: %v", err, err)
	}
	if len(validationErr.Fields) != 1 {
		t.Fatalf("expected one field error, got %+v", validationErr.Fields)
	}
	if validationErr.Fields[0].Field != "document_id" {
		t.Fatalf("expected document_id field, got %+v", validationErr.Fields[0])
	}
	if validationErr.Fields[0].Tag != "nonnull" {
		t.Fatalf("expected nonnull tag, got %+v", validationErr.Fields[0])
	}
}

func TestBindJSONBodyAllowsNullForPointerField(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","note":null}`)

	var req bindTestRequest
	if _, err := BindJSONBody(c, &req); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if req.DocumentID != "018f0000-0000-7000-8000-000000000001" {
		t.Fatalf("expected document_id to bind, got %q", req.DocumentID)
	}
	if req.Note != nil {
		t.Fatalf("expected nil note, got %q", *req.Note)
	}
}

func TestBindJSONBodyAllowsOmittedNonNullableField(t *testing.T) {
	c := bindTestContext(`{}`)

	var req bindTestRequest
	if _, err := BindJSONBody(c, &req); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestBindJSONBodyRejectsUnknownField(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","extra":"nope"}`)

	var req bindTestRequest
	_, err := BindJSONBody(c, &req)
	if err == nil {
		t.Fatal("expected validation error")
	}
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Kind != baseerrors.KindValidation {
		t.Fatalf("expected validation kind, got %s", appErr.Kind)
	}
}

func TestBindJSONBodyWithOptionsRejectsForbiddenFieldWithStableCode(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","tenant_id":"client-tenant"}`)

	var req bindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ForbiddenFields: map[string]ForbiddenJSONField{
			"tenant_id": {Code: "tenant.body_tenant_forbidden", Message: "tenant_id is not accepted in request body"},
		},
	})
	assertAppErrorCode(t, err, "tenant.body_tenant_forbidden")
}

func TestBindJSONBodyWithOptionsRejectsUnknownFieldWithStableCode(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","extra":"nope"}`)

	var req bindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		UnknownFieldCode: "validation.unknown_field",
	})
	assertAppErrorCode(t, err, "validation.unknown_field")
}

func TestBindJSONBodyWithOptionsMapsValidationTagAndFieldCodes(t *testing.T) {
	type codedBindRequest struct {
		Status string `json:"status" binding:"oneof=active inactive"`
	}
	c := bindTestContext(`{"status":"deleted"}`)

	var req codedBindRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ValidationCodeByTag: map[string]string{"oneof": "validation.invalid_enum"},
		ValidationFieldCodes: map[string]string{
			"status": "resource.invalid_status",
		},
	})
	assertAppErrorCode(t, err, "resource.invalid_status")
}

func TestBindJSONBodyRejectsMetadataNullForPatch(t *testing.T) {
	c := bindTestContext(`{"document_id":null}`)

	var req metadataBindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ResourceDefinition: metadataBindDefinition(),
		Operation:          OperationPatch,
	})
	assertValidationField(t, err, "document_id", "nonnull")
}

func TestBindJSONBodyRejectsMetadataMissingRequiredCreateField(t *testing.T) {
	c := bindTestContext(`{"status":"ACTIVE"}`)

	var req metadataBindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ResourceDefinition: metadataBindDefinition(),
		Operation:          OperationCreate,
	})
	assertValidationField(t, err, "document_id", "required")
}

func TestBindJSONBodyRejectsMetadataFieldNotAllowedForOperation(t *testing.T) {
	c := bindTestContext(`{"count":3}`)

	var req metadataBindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ResourceDefinition: metadataBindDefinition(),
		Operation:          OperationPatch,
	})
	assertValidationField(t, err, "count", "allowed")
}

func TestBindJSONBodyAllowsRequestableSensitiveWriteOnlyField(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","status":"ACTIVE","secret_ref":"vault://secret"}`)

	var req metadataBindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ResourceDefinition: metadataBindDefinition(),
		Operation:          OperationCreate,
	})
	if err != nil {
		t.Fatalf("BindJSONBodyWithOptions() error = %v", err)
	}
}

func TestBindJSONBodyRejectsMetadataTypeAndEnumErrors(t *testing.T) {
	c := bindTestContext(`{"document_id":"018f0000-0000-7000-8000-000000000001","status":"DELETED","count":1.2}`)

	var req metadataBindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{
		ResourceDefinition: metadataBindDefinition(),
		Operation:          OperationCreate,
	})
	var validationErr *baseerrors.ValidationErrors
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected validation errors, got %T: %v", err, err)
	}
	if !hasValidationField(validationErr, "status", "type") {
		t.Fatalf("expected status enum error, got %+v", validationErr.Fields)
	}
	if !hasValidationField(validationErr, "count", "type") {
		t.Fatalf("expected count type error, got %+v", validationErr.Fields)
	}
}

func bindTestContext(body string) *gin.Context {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

func metadataBindDefinition() basemetadata.ResourceDefinition {
	return basemetadata.ResourceDefinition{
		Fields: map[string]basemetadata.FieldDefinition{
			"document_id": {
				Name:        "document_id",
				JSONName:    "document_id",
				DataType:    basemetadata.REFERENCE,
				Nullable:    false,
				Requestable: true,
				Creatable:   true,
				Updatable:   true,
				Patchable:   true,
				Required:    true,
			},
			"status": {
				Name:        "status",
				JSONName:    "status",
				DataType:    basemetadata.ENUM,
				Nullable:    false,
				Requestable: true,
				Creatable:   true,
				Updatable:   true,
				Patchable:   true,
				Enum: &basemetadata.EnumDefinition{Values: []basemetadata.EnumValue{
					{Value: "ACTIVE"},
				}},
			},
			"count": {
				Name:        "count",
				JSONName:    "count",
				DataType:    basemetadata.INTEGER,
				Nullable:    false,
				Requestable: true,
				Creatable:   true,
				Updatable:   true,
				Patchable:   false,
			},
			"secret_ref": {
				Name:        "SecretRef",
				JSONName:    "secret_ref",
				DataType:    basemetadata.STRING,
				Nullable:    false,
				Requestable: true,
				Creatable:   true,
				Updatable:   true,
				Patchable:   true,
				Sensitive:   true,
			},
		},
	}
}

func assertAppErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Code != code {
		t.Fatalf("expected code %q, got %q", code, appErr.Code)
	}
}

func assertValidationField(t *testing.T, err error, field string, tag string) {
	t.Helper()
	var validationErr *baseerrors.ValidationErrors
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected validation errors, got %T: %v", err, err)
	}
	if !hasValidationField(validationErr, field, tag) {
		t.Fatalf("expected %s/%s validation error, got %+v", field, tag, validationErr.Fields)
	}
}

func hasValidationField(err *baseerrors.ValidationErrors, field string, tag string) bool {
	for _, item := range err.Fields {
		if item.Field == field && item.Tag == tag {
			return true
		}
	}
	return false
}
