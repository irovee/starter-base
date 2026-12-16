package serviceclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDoJSONUsesConfiguredClientAndTrustedMetadata(t *testing.T) {
	tenantID := StringTenant("01890f8e-7b6d-7cc0-88c4-dc0c0c073990")
	client := testJSONClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content type=%q", got)
		}
		if got := r.Header.Get("X-Tenant-ID"); got != tenantID.String() {
			t.Fatalf("tenant=%q", got)
		}
		body, _ := io.ReadAll(r.Body)
		if strings.TrimSpace(string(body)) != `{"value":"ok"}` {
			t.Fatalf("body=%s", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	ctx := WithRequestMetadata(context.Background(), RequestMetadata{TenantID: tenantID, CorrelationID: "correlation"})
	response, err := client.DoJSON(ctx, http.MethodPost, "/command", map[string]string{"value": "ok"})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
}

func TestDoJSONStrictAcceptsOneExactBoundedDocument(t *testing.T) {
	tenantID := StringTenant("01890f8e-7b6d-7cc0-88c4-dc0c0c073990")
	client := testJSONClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant-ID") != tenantID.String() {
			t.Fatal("trusted tenant metadata was not propagated")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"receipt_id":"ok"}`)
	}))
	ctx := WithRequestMetadata(context.Background(), RequestMetadata{TenantID: tenantID})
	var response struct {
		ReceiptID string `json:"receipt_id"`
	}
	status, err := client.DoJSONStrict(ctx, http.MethodPost, "/command", map[string]string{"value": "ok"}, &response, JSONResponseContract{SuccessStatuses: []int{http.StatusCreated}, MaxBodyBytes: 128})
	if err != nil || status != http.StatusCreated || response.ReceiptID != "ok" {
		t.Fatalf("status=%d response=%+v err=%v", status, response, err)
	}
}

func TestDoJSONStrictRejectsResponseContractDrift(t *testing.T) {
	tests := []struct {
		name, contentType, body, wantKind string
		status                            int
		maxBytes                          int64
	}{
		{name: "unknown field", contentType: "application/json", body: `{"receipt_id":"ok","other":true}`, status: 200, wantKind: "invalid_json"},
		{name: "trailing document", contentType: "application/json", body: `{"receipt_id":"ok"}{}`, status: 200, wantKind: "trailing_json"},
		{name: "wrong media type", contentType: "text/plain", body: `{"receipt_id":"ok"}`, status: 200, wantKind: "unsupported_media_type"},
		{name: "wrong status", contentType: "application/json", body: `{"error":"no"}`, status: 409, wantKind: "unexpected_status"},
		{name: "oversized", contentType: "application/json", body: `{"receipt_id":"too-long"}`, status: 200, maxBytes: 8, wantKind: "body_too_large"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := testJSONClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			var response struct {
				ReceiptID string `json:"receipt_id"`
			}
			_, err := client.DoJSONStrict(context.Background(), http.MethodPost, "/command", struct{}{}, &response, JSONResponseContract{SuccessStatuses: []int{200}, MaxBodyBytes: test.maxBytes})
			var contractErr *RemoteContractError
			if !errors.As(err, &contractErr) || contractErr.Kind != test.wantKind || contractErr.BodySHA256 == "" {
				t.Fatalf("err=%#v, want kind %q", err, test.wantKind)
			}
		})
	}
}

func TestDoJSONStrictAllowsExplicitEmptyResponse(t *testing.T) {
	client := testJSONClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	status, err := client.DoJSONStrict(context.Background(), http.MethodDelete, "/resource", struct{}{}, nil, JSONResponseContract{SuccessStatuses: []int{http.StatusNoContent}, AllowEmpty: true})
	if err != nil || status != http.StatusNoContent {
		t.Fatalf("status=%d err=%v", status, err)
	}
}

func testJSONClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: handler}}
	factory, err := NewFactory(Config{HTTPClient: httpClient, Targets: []Target{{Name: "target", BaseURL: "https://target.internal"}}})
	if err != nil {
		t.Fatal(err)
	}
	client, err := factory.Client("target")
	if err != nil {
		t.Fatal(err)
	}
	return client
}

type handlerRoundTripper struct{ handler http.Handler }

func (transport handlerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := newResponseRecorder()
	transport.handler.ServeHTTP(recorder, request)
	return recorder.response(request), nil
}

type responseRecorder struct {
	header http.Header
	body   strings.Builder
	status int
}

func newResponseRecorder() *responseRecorder              { return &responseRecorder{header: make(http.Header)} }
func (recorder *responseRecorder) Header() http.Header    { return recorder.header }
func (recorder *responseRecorder) WriteHeader(status int) { recorder.status = status }
func (recorder *responseRecorder) Write(body []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.body.Write(body)
}
func (recorder *responseRecorder) response(request *http.Request) *http.Response {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return &http.Response{StatusCode: recorder.status, Header: recorder.header.Clone(), Body: io.NopCloser(strings.NewReader(recorder.body.String())), Request: request}
}
