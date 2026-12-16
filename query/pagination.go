package query

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// Page describes offset pagination after query parsing.
//
// API contract:
//   - Limit and Offset are normalized values, not raw query strings.
//   - Query limits must be validated before repositories apply pagination.
type Page struct {
	Limit  int
	Offset int
}

// DefaultPage returns the default production list pagination window.
func DefaultPage() Page {
	return Page{Limit: 50, Offset: 0}
}

// PageFromQuery returns the response envelope pagination values for either
// offset or cursor-backed list requests.
func PageFromQuery[K comparable](q Query[K]) Page {
	page := DefaultPage()
	if q.Page != nil {
		return *q.Page
	}
	if q.Cursor != nil && q.Cursor.Limit > 0 {
		page.Limit = q.Cursor.Limit
	}
	return page
}

// CursorPage describes cursor pagination for one ordered field.
//
// After and Before hold decoded cursor values. The public API receives opaque
// tokens, which are decoded by ParseQuery before reaching repository code.
//
// Extension:
//   - Cursor pagination should use stable, indexed columns.
//   - The cursor field should also participate in deterministic default sorting
//     to avoid skipped or duplicated rows.
type CursorPage[K comparable] struct {
	Field  K
	Column string
	Desc   bool
	After  string
	Before string
	Limit  int
	Next   string
}

// DefaultCursorPage returns the default cursor pagination window for a field.
func DefaultCursorPage[K comparable](field K, column string, desc bool) CursorPage[K] {
	return CursorPage[K]{Field: field, Column: column, Desc: desc, Limit: 50}
}

type cursorToken struct {
	Value string `json:"v"`
}

// EncodeCursor converts a stable field value into the opaque token returned to
// API clients.
func EncodeCursor(value any) string {
	text := fmt.Sprint(value)
	if text == "" {
		return ""
	}
	raw, err := json.Marshal(cursorToken{Value: text})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeCursor validates and decodes an opaque public cursor token.
func DecodeCursor(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("invalid cursor")
	}
	var token cursorToken
	if err := json.Unmarshal(data, &token); err != nil {
		return "", fmt.Errorf("invalid cursor")
	}
	if token.Value == "" {
		return "", fmt.Errorf("invalid cursor")
	}
	return token.Value, nil
}

// NextCursorFromItems returns the next-page cursor when the current result set
// fills the requested cursor page.
func NextCursorFromItems[T any, K comparable](items []T, q Query[K], value func(T, CursorPage[K]) string) *string {
	if q.Cursor == nil || q.Cursor.Limit <= 0 || len(items) < q.Cursor.Limit || value == nil {
		return nil
	}
	raw := value(items[len(items)-1], *q.Cursor)
	if raw == "" {
		return nil
	}
	next := EncodeCursor(raw)
	if next == "" {
		return nil
	}
	return &next
}
