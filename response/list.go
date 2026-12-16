package response

import "github.com/irovee/starter-base/query"

// ListEnvelope is the default stable response shape for list endpoints.
//
// API contract:
//   - items contains the current page of response DTOs.
//   - limit and offset describe the effective page window.
//   - total is present only when count=true is requested.
//   - next_cursor is present only for cursor pagination when another page can
//     be requested.
type ListEnvelope[T any] struct {
	Items      []T     `json:"items"`
	Limit      int     `json:"limit"`
	Offset     int     `json:"offset"`
	Total      *int64  `json:"total,omitempty"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// NewListEnvelope builds the default list envelope from response items and the
// normalized query state.
func NewListEnvelope[T any, K comparable](items []T, q query.Query[K]) ListEnvelope[T] {
	page := query.PageFromQuery(q)
	var nextCursor *string
	if q.Cursor != nil && q.Cursor.Next != "" {
		nextCursor = &q.Cursor.Next
	}
	return ListEnvelope[T]{
		Items:      items,
		Limit:      page.Limit,
		Offset:     page.Offset,
		Total:      q.Total,
		NextCursor: nextCursor,
	}
}
