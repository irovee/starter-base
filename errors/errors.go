package errors

import "fmt"

// Kind classifies an application error into the stable categories exposed by
// HTTP handlers and response mappers.
type Kind string

// Code is the stable machine-readable error enum returned by base and module
// HTTP APIs. It remains a string alias so existing module error plumbing can
// adopt the catalog without broad call-site churn.
type Code = string

const (
	// KindValidation identifies client input or request-shape failures.
	KindValidation Kind = "validation"
	// KindNotFound identifies missing resources.
	KindNotFound Kind = "not_found"
	// KindConflict identifies state conflicts such as duplicate resources.
	KindConflict Kind = "conflict"
	// KindInternal identifies unexpected server-side failures.
	KindInternal Kind = "internal"
	// KindUnauthorized identifies requests without valid authentication.
	KindUnauthorized Kind = "unauthorized"
	// KindForbidden identifies authenticated requests that lack permission.
	KindForbidden Kind = "forbidden"
	// KindRateLimited identifies requests rejected by rate limiting policy.
	KindRateLimited Kind = "rate_limited"
	// KindUnsupportedMediaType identifies requests whose declared media type is
	// incompatible with the exact endpoint contract.
	KindUnsupportedMediaType Kind = "unsupported_media_type"
)

// Stable namespaced error codes returned by base HTTP handlers and logs.
const (
	CodeValidationFailed     Code = "validation.failed"
	CodeQueryInvalid         Code = "query.invalid"
	CodeQueryLimitExceeded   Code = "query.limit_exceeded"
	CodeRepositoryNotFound   Code = "repository.not_found"
	CodeRepositoryConflict   Code = "repository.conflict"
	CodeRepositoryDenied     Code = "repository.permission_denied"
	CodeRepositorySchema     Code = "repository.schema_mismatch"
	CodeRepositoryDown       Code = "repository.unavailable"
	CodeAuthUnauthorized     Code = "auth.unauthorized"
	CodeAuthForbidden        Code = "auth.forbidden"
	CodeRateLimitExceeded    Code = "rate.limit_exceeded"
	CodeUnsupportedMediaType Code = "request.unsupported_media_type"
	CodeRequestBodyTooLarge  Code = "request.body_too_large"
	CodeInternalUnexpected   Code = "internal.unexpected"
)

// AppError is the canonical error type passed across base repository, use-case,
// and HTTP layers.
//
// Message is safe for callers. Cause preserves the lower-level error for logs
// and errors.Is/errors.As without leaking it directly into API responses.
type AppError struct {
	Kind    Kind
	Code    string
	Message string
	Cause   error
}

func (e *AppError) Error() string {
	if e.Cause == nil {
		return fmt.Sprintf("%s: %s", e.Kind, e.Message)
	}
	return fmt.Sprintf("%s: %s: %v", e.Kind, e.Message, e.Cause)
}

// Unwrap returns the underlying cause for errors.Is and errors.As.
func (e *AppError) Unwrap() error { return e.Cause }

// New creates an AppError with the supplied classification and optional cause.
func New(kind Kind, msg string, cause error) *AppError {
	return &AppError{Kind: kind, Message: msg, Cause: cause}
}

// NewWithCode creates an AppError with a stable machine-readable error code.
func NewWithCode(kind Kind, code string, msg string, cause error) *AppError {
	return &AppError{Kind: kind, Code: code, Message: msg, Cause: cause}
}
