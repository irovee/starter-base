package errors

// FieldError describes one field-level validation failure in a machine-readable
// form suitable for API responses.
type FieldError struct {
	Field   string `json:"field"`
	Tag     string `json:"tag,omitempty"`
	Message string `json:"message"`
}

// ValidationErrors groups request validation failures while preserving per-field
// details for clients and tests.
type ValidationErrors struct {
	Message string       `json:"message"`
	Fields  []FieldError `json:"fields"`
}

func (e *ValidationErrors) Error() string {
	if e.Message == "" {
		return "validation error"
	}
	return "validation: " + e.Message
}

// NewValidationErrors creates a validation error with a summary and field list.
func NewValidationErrors(msg string, fields []FieldError) *ValidationErrors {
	return &ValidationErrors{
		Message: msg,
		Fields:  fields,
	}
}
