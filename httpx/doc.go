// Package httpx contains HTTP building blocks for Gin and net/http services.
//
// The package owns the reusable HTTP contract for generated CRUD resources:
// strict JSON binding, request IDs, tenant extraction, metadata endpoints,
// route documentation, response projection validation, and middleware. Public
// handlers should write responses through response/httpx helpers so error
// shapes remain stable across services.
package httpx
