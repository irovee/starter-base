// Package response contains JSON response helpers and safe error mapping for
// base HTTP handlers.
//
// The canonical error response is ErrorBody: code, message, optional
// request_id, and optional details. Do not introduce endpoint-specific error
// envelopes in base handlers.
package response
