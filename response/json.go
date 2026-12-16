package response

import (
	"encoding/json"
	"net/http"
)

// WriteJSON writes v as a JSON response with HTML escaping enabled.
//
// It returns the encoder error so callers that own observability can log failed
// response serialization. Headers are written before encoding, so callers cannot
// reliably change the status after a non-nil return.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	return enc.Encode(v)
}

// JSON writes v as a JSON response with HTML escaping enabled.
func JSON(w http.ResponseWriter, status int, v any) {
	_ = WriteJSON(w, status, v)
}
