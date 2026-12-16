package response

import (
	"errors"
	"net/http"

	baseerrors "github.com/irovee/starter-base/errors"
)

// Stable error codes returned by base HTTP handlers.
const (
	CodeValidationFailed     = baseerrors.CodeValidationFailed
	CodeQueryInvalid         = baseerrors.CodeQueryInvalid
	CodeQueryLimitExceeded   = baseerrors.CodeQueryLimitExceeded
	CodeRepositoryNotFound   = baseerrors.CodeRepositoryNotFound
	CodeRepositoryConflict   = baseerrors.CodeRepositoryConflict
	CodeRepositoryDenied     = baseerrors.CodeRepositoryDenied
	CodeRepositorySchema     = baseerrors.CodeRepositorySchema
	CodeRepositoryDown       = baseerrors.CodeRepositoryDown
	CodeAuthUnauthorized     = baseerrors.CodeAuthUnauthorized
	CodeAuthForbidden        = baseerrors.CodeAuthForbidden
	CodeRateLimitExceeded    = baseerrors.CodeRateLimitExceeded
	CodeUnsupportedMediaType = baseerrors.CodeUnsupportedMediaType
	CodeInternal             = baseerrors.CodeInternalUnexpected
)

// ErrorBody is the stable JSON error envelope used by base HTTP handlers.
//
// API contract:
//   - code is the machine-readable error identifier.
//   - message is safe for clients.
//   - details is reserved for structured validation metadata.
//
// AI-MAINTENANCE-NOTE:
// Do not reintroduce legacy envelopes that expose an error string as the primary
// contract. Clients should branch on code.
type ErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
	Details   any    `json:"details,omitempty"`
}

// Error maps domain/base errors to HTTP status codes and safe response bodies.
//
// Security:
//   - Unknown errors are collapsed to CodeInternal with a generic message.
//   - Validation details may be returned only when already structured by the
//     base errors package.
func Error(err error) (int, ErrorBody) {
	var validationErr *baseerrors.ValidationErrors
	if errors.As(err, &validationErr) {
		return http.StatusBadRequest, ErrorBody{
			Code:    CodeValidationFailed,
			Message: validationErr.Message,
			Details: validationErr.Fields,
		}
	}

	appErr, ok := err.(*baseerrors.AppError)
	if !ok {
		return http.StatusInternalServerError, ErrorBody{
			Code:    CodeInternal,
			Message: "unexpected error",
		}
	}

	status := http.StatusInternalServerError
	code := CodeInternal
	message := "unexpected error"
	switch appErr.Kind {
	case baseerrors.KindValidation:
		status = http.StatusBadRequest
		code = CodeValidationFailed
		message = appErr.Message
	case baseerrors.KindNotFound:
		status = http.StatusNotFound
		code = CodeRepositoryNotFound
		message = appErr.Message
	case baseerrors.KindConflict:
		status = http.StatusConflict
		code = CodeRepositoryConflict
		message = appErr.Message
	case baseerrors.KindUnauthorized:
		status = http.StatusUnauthorized
		code = CodeAuthUnauthorized
		message = appErr.Message
	case baseerrors.KindForbidden:
		status = http.StatusForbidden
		code = CodeAuthForbidden
		message = appErr.Message
	case baseerrors.KindRateLimited:
		status = http.StatusTooManyRequests
		code = CodeRateLimitExceeded
		message = appErr.Message
	case baseerrors.KindUnsupportedMediaType:
		status = http.StatusUnsupportedMediaType
		code = CodeUnsupportedMediaType
		message = appErr.Message
	}
	if appErr.Code != "" {
		code = appErr.Code
		switch appErr.Code {
		case CodeRepositoryDenied, CodeRepositorySchema, CodeRepositoryDown:
			message = appErr.Message
		}
	}

	return status, ErrorBody{
		Code:    code,
		Message: message,
	}
}
