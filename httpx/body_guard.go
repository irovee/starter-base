package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// ForbiddenJSONFieldInBody reads a JSON request body, restores it for downstream
// handlers, and reports the first configured field present in the payload.
//
// Architecture role:
//   - Keeps middleware-style body inspection in base instead of duplicating
//     io.ReadAll/json.Unmarshal logic inside modules.
//   - Lets modules keep domain-specific error envelopes while base owns request
//     body restoration and JSON shape inspection.
//
// Contract:
//   - Empty bodies and non-object/invalid JSON bodies do not match a forbidden
//     field; normal binding can still produce the final request error.
//   - The request body is restored when it can be read.
func ForbiddenJSONFieldInBody(c *gin.Context, fields ...string) (string, bool, error) {
	if c == nil || c.Request == nil || c.Request.Body == nil || len(fields) == 0 {
		return "", false, nil
	}
	raw, err := readJSONBody(c.Request, ConfiguredMaxJSONBodyBytes())
	if err != nil {
		return "", false, err
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", false, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false, nil
	}
	for _, field := range fields {
		if _, ok := payload[field]; ok {
			return field, true, nil
		}
	}
	return "", false, nil
}

// ForbiddenBodyFieldPolicy describes how base should translate body read and
// forbidden-field failures into the standard error envelope.
type ForbiddenBodyFieldPolicy struct {
	InvalidBodyCode    string
	InvalidBodyMessage func(error) string
	ForbiddenKind      baseerrors.Kind
	ForbiddenCode      string
	ForbiddenMessage   func(string) string
}

var protectedMutationFields = []string{
	"id",
	"tenant_id",
	"created_at",
	"updated_at",
	"deleted_at",
	"created_by",
	"updated_by",
	"completed_at",
	"completed_by",
}

// RejectForbiddenJSONFields writes a standard error response when the request
// body cannot be inspected or when it contains a forbidden JSON field.
func RejectForbiddenJSONFields(c *gin.Context, policy ForbiddenBodyFieldPolicy, fields ...string) bool {
	field, found, err := ForbiddenJSONFieldInBody(c, fields...)
	if err != nil {
		var appErr *baseerrors.AppError
		if errors.As(err, &appErr) && appErr.Code == baseerrors.CodeRequestBodyTooLarge {
			WriteError(c, appErr, nil)
			return false
		}
		message := "request body could not be read"
		if policy.InvalidBodyMessage != nil {
			message = policy.InvalidBodyMessage(err)
		}
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, policy.InvalidBodyCode, message, err), nil)
		return false
	}
	if found {
		kind := policy.ForbiddenKind
		if kind == "" {
			kind = baseerrors.KindValidation
		}
		message := field + " is not accepted"
		if policy.ForbiddenMessage != nil {
			message = policy.ForbiddenMessage(field)
		}
		WriteError(c, baseerrors.NewWithCode(kind, policy.ForbiddenCode, message, nil), nil)
		return false
	}
	return true
}

// RejectProtectedMutationJSONFields rejects standard server-owned mutation
// fields that must never be accepted from authored workflow CRUD handlers.
func RejectProtectedMutationJSONFields(c *gin.Context) bool {
	return RejectForbiddenJSONFields(c, ForbiddenBodyFieldPolicy{
		InvalidBodyCode: "validation.failed",
		InvalidBodyMessage: func(err error) string {
			return err.Error()
		},
		ForbiddenCode: "validation.protected_field",
		ForbiddenMessage: func(field string) string {
			return "protected field " + field + " is not allowed"
		},
	}, protectedMutationFields...)
}
