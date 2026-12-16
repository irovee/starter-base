package httpx

// ForbiddenFieldsFromCodes converts a code map keyed by JSON field name into
// BindOptions.ForbiddenFields using the provided message builder.
func ForbiddenFieldsFromCodes(fields map[string]string, message func(field string, code string) string) map[string]ForbiddenJSONField {
	if len(fields) == 0 {
		return nil
	}
	result := make(map[string]ForbiddenJSONField, len(fields))
	for field, code := range fields {
		msg := field + " is not accepted"
		if message != nil {
			msg = message(field, code)
		}
		result[field] = ForbiddenJSONField{Code: code, Message: msg}
	}
	return result
}

// MergeValidationFieldCodes merges field-level validation code maps with
// later maps overriding earlier values.
func MergeValidationFieldCodes(items ...map[string]string) map[string]string {
	merged := map[string]string{}
	for _, item := range items {
		for key, value := range item {
			merged[key] = value
		}
	}
	return merged
}
