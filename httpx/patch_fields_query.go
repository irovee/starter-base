package httpx

import (
	"net/http"
	"strings"

	baseerrors "github.com/irovee/starter-base/errors"
)

// ParseRequiredPatchFieldsQuery parses a required comma-separated patch field
// query parameter using the provided metadata resolver.
func ParseRequiredPatchFieldsQuery[K comparable](req *http.Request, key string, resolver func(string) (K, bool)) ([]K, error) {
	raw := req.URL.Query()[key]
	if len(raw) == 0 || strings.TrimSpace(raw[0]) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, key+" is required", nil)
	}
	parts := strings.Split(strings.Join(raw, ","), ",")
	fields := make([]K, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		field, ok := resolver(part)
		if !ok {
			return nil, baseerrors.New(baseerrors.KindValidation, key+" contains invalid field", nil)
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		return nil, baseerrors.New(baseerrors.KindValidation, key+" is required", nil)
	}
	return fields, nil
}
