package httpx

import "net/http"

// Middleware adapts a standard net/http handler.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware in the declared order.
func Chain(h http.Handler, m ...Middleware) http.Handler {
	for i := len(m) - 1; i >= 0; i-- {
		h = m[i](h)
	}
	return h
}
