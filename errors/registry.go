package errors

import (
	"fmt"
	"regexp"
	"strings"
)

// CodeDefinition describes one stable base error code.
type CodeDefinition struct {
	Code        Code
	Category    string
	Description string
}

// CodeProvider is the optional module extension for publishing module-owned
// error codes. Modules can adopt this without changing the base.Module
// interface.
type CodeProvider interface {
	ErrorCodes() []CodeDefinition
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// Registry returns every stable error code owned by the base module.
func Registry() []CodeDefinition {
	return []CodeDefinition{
		{Code: CodeValidationFailed, Category: "validation", Description: "request shape, binding, validation, or constraint validation failed"},
		{Code: CodeQueryInvalid, Category: "validation", Description: "list query syntax, field, include, filter, or sort is invalid"},
		{Code: CodeQueryLimitExceeded, Category: "validation", Description: "query complexity or pagination limits were exceeded"},
		{Code: CodeRepositoryNotFound, Category: "repository", Description: "requested resource does not exist"},
		{Code: CodeRepositoryConflict, Category: "repository", Description: "duplicate key, exclusion constraint, or write conflict"},
		{Code: CodeRepositoryDenied, Category: "repository", Description: "database permission denied"},
		{Code: CodeRepositorySchema, Category: "repository", Description: "database schema drift or mismatch"},
		{Code: CodeRepositoryDown, Category: "repository", Description: "database connection or capacity failure"},
		{Code: CodeAuthUnauthorized, Category: "auth", Description: "request is missing valid authentication"},
		{Code: CodeAuthForbidden, Category: "auth", Description: "authenticated principal is not allowed"},
		{Code: CodeRateLimitExceeded, Category: "rate_limit", Description: "request was rejected by rate limiting policy"},
		{Code: CodeInternalUnexpected, Category: "internal", Description: "unexpected server-side failure"},
	}
}

func CodeSet() map[string]CodeDefinition {
	defs := Registry()
	out := make(map[string]CodeDefinition, len(defs))
	for _, def := range defs {
		out[string(def.Code)] = def
	}
	return out
}

// ValidateCodeDefinitions verifies that stable error codes are complete,
// unique, and namespaced.
func ValidateCodeDefinitions(defs []CodeDefinition) error {
	seen := map[Code]struct{}{}
	for i, def := range defs {
		code := Code(strings.TrimSpace(string(def.Code)))
		if code == "" {
			return fmt.Errorf("error code %d is required", i)
		}
		if _, exists := seen[code]; exists {
			return fmt.Errorf("duplicate error code %q", code)
		}
		seen[code] = struct{}{}
		if !codePattern.MatchString(string(code)) {
			return fmt.Errorf("error code %q must follow <namespace>.<code>", code)
		}
		if strings.TrimSpace(def.Category) == "" {
			return fmt.Errorf("error code %q category is required", code)
		}
		if strings.TrimSpace(def.Description) == "" {
			return fmt.Errorf("error code %q description is required", code)
		}
	}
	return nil
}
