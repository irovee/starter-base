package evidencetest

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/irovee/starter-base/httpx"
)

// AuthenticatedMutationConfig binds reusable positive and negative evidence
// assertions to an owner's real production runtime. This package creates
// requests only: owner mutation, Audit, and outbox evidence must originate in
// the supplied production handler and persistence snapshot.
type AuthenticatedMutationConfig struct {
	Module, Audience, Issuer, KeyID string
	SigningKey                      *rsa.PrivateKey
	Permission                      httpx.Permission
	Catalog                         []httpx.PermissionDefinition
	Handler                         http.Handler
	Method, Path                    string
	Body, ChangedBody               []byte
	OversizedBody                   []byte
	TenantID, OtherTenantID         httpx.TenantID
	ActorID, CommandID              string
	SuccessStatus, ConflictStatus   int
	CrossTenantStatus               int
	MutationSnapshot                func() string
	AssertPositiveEvidence          func(testing.TB)
	ValidateSuccessReplay           func(testing.TB, []byte, []byte)
	ValidateDeniedResponse          func(testing.TB, string, []byte)
	ValidateStreamedOversized       bool
}

// TestAuthenticatedMutationProductionEvidence exercises the exact owner route
// through its configured JWT and tenant middleware. Every denied request is
// replayed and must preserve the owner/Audit/outbox snapshot exactly.
func TestAuthenticatedMutationProductionEvidence(t *testing.T, config AuthenticatedMutationConfig) {
	t.Helper()
	validateAuthenticatedMutationConfig(t, config)
	permissionParts := strings.Split(string(config.Permission), ".")
	if len(permissionParts) != 3 {
		t.Fatalf("permission %q is not module.resource.action", config.Permission)
	}
	exact := mutationToken(t, config, config.TenantID, config.Audience, []string{string(config.Permission)})
	wrongAudience := mutationToken(t, config, config.TenantID, "wrong-"+config.Audience, []string{string(config.Permission)})
	namespaceWildcard := mutationToken(t, config, config.TenantID, config.Audience, []string{config.Module + ".*"})
	resourceWildcard := mutationToken(t, config, config.TenantID, config.Audience, []string{permissionParts[0] + "." + permissionParts[1] + ".*"})
	missing := mutationToken(t, config, config.TenantID, config.Audience, []string{config.Module + ".unrelated.read"})
	otherTenant := mutationToken(t, config, config.OtherTenantID, config.Audience, []string{string(config.Permission)})

	before := config.MutationSnapshot()
	first := mutationRequest(t, config, mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", commandID: config.CommandID, requestID: uuid.Must(uuid.NewV7()).String(), wantStatus: config.SuccessStatus})
	if after := config.MutationSnapshot(); after == before {
		t.Fatal("successful production request did not mutate the owner transaction snapshot")
	}
	config.AssertPositiveEvidence(t)
	positive := config.MutationSnapshot()
	replay := mutationRequest(t, config, mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", commandID: config.CommandID, requestID: uuid.Must(uuid.NewV7()).String(), wantStatus: config.SuccessStatus})
	assertMutationSnapshot(t, config, positive)
	config.ValidateSuccessReplay(t, first, replay)

	assertDeniedMutation(t, config, "changed_command", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: config.ChangedBody, contentType: "application/json", commandID: config.CommandID, requestID: uuid.Must(uuid.NewV7()).String(), wantStatus: config.ConflictStatus})
	assertDeniedMutation(t, config, "wrong_audience", mutationRequestSpec{token: wrongAudience, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusUnauthorized})
	assertDeniedMutation(t, config, "namespace_wildcard", mutationRequestSpec{token: namespaceWildcard, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusForbidden})
	assertDeniedMutation(t, config, "resource_wildcard", mutationRequestSpec{token: resourceWildcard, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusForbidden})
	assertDeniedMutation(t, config, "missing_permission", mutationRequestSpec{token: missing, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusForbidden})
	assertDeniedMutation(t, config, "tenant_header_mismatch", mutationRequestSpec{token: exact, tenantHeader: config.OtherTenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusForbidden})
	assertDeniedMutation(t, config, "cross_tenant", mutationRequestSpec{token: otherTenant, tenantHeader: config.OtherTenantID.String(), body: config.Body, contentType: "application/json", wantStatus: config.CrossTenantStatus})
	assertDeniedMutation(t, config, "tenant_query", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), path: config.Path + "?tenant_id=" + config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusBadRequest})
	assertDeniedMutation(t, config, "tenant_path", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), path: config.Path + "/tenant_id/" + config.TenantID.String(), body: config.Body, contentType: "application/json", wantStatus: http.StatusNotFound})
	assertDeniedMutation(t, config, "tenant_body", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: injectMutationField(t, config.Body, "tenant_id", config.TenantID.String()), contentType: "application/json", wantStatus: http.StatusBadRequest})
	assertDeniedMutation(t, config, "unknown_field", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: injectMutationField(t, config.Body, "unexpected", true), contentType: "application/json", wantStatus: http.StatusBadRequest})
	assertDeniedMutation(t, config, "malformed_json", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: []byte(`{"broken":`), contentType: "application/json", wantStatus: http.StatusBadRequest})
	assertDeniedMutation(t, config, "wrong_media_type", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: config.Body, contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType})
	assertDeniedMutation(t, config, "tenant_form", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: []byte("tenant_id=" + config.TenantID.String()), contentType: "application/x-www-form-urlencoded", wantStatus: http.StatusBadRequest})
	oversized := injectMutationField(t, config.Body, "padding", strings.Repeat("x", 64*1024))
	if len(config.OversizedBody) != 0 {
		oversized = config.OversizedBody
	}
	assertDeniedMutation(t, config, "oversized_body", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: oversized, contentType: "application/json", wantStatus: http.StatusBadRequest})
	if config.ValidateStreamedOversized {
		assertDeniedMutation(t, config, "streamed_oversized_body", mutationRequestSpec{token: exact, tenantHeader: config.TenantID.String(), body: oversized, contentType: "application/json", wantStatus: http.StatusBadRequest, unknownContentLength: true})
	}
}

type mutationRequestSpec struct {
	token, tenantHeader, contentType, commandID, requestID, path string
	body                                                         []byte
	wantStatus                                                   int
	unknownContentLength                                         bool
}

func mutationRequest(t testing.TB, config AuthenticatedMutationConfig, spec mutationRequestSpec) []byte {
	t.Helper()
	path := spec.path
	if path == "" {
		path = config.Path
	}
	commandID := spec.commandID
	if commandID == "" {
		commandID = uuid.Must(uuid.NewV7()).String()
	}
	requestID := spec.requestID
	if requestID == "" {
		requestID = uuid.Must(uuid.NewV7()).String()
	}
	request := httptest.NewRequest(config.Method, path, bytes.NewReader(spec.body))
	if spec.unknownContentLength {
		request.ContentLength = -1
	}
	request.Header.Set("Content-Type", spec.contentType)
	request.Header.Set("Authorization", "Bearer "+spec.token)
	request.Header.Set("X-Tenant-ID", spec.tenantHeader)
	request.Header.Set("Idempotency-Key", commandID)
	request.Header.Set("X-Request-ID", requestID)
	response := httptest.NewRecorder()
	config.Handler.ServeHTTP(response, request)
	if response.Code != spec.wantStatus {
		t.Fatalf("%s %s status=%d want=%d body=%s", config.Method, path, response.Code, spec.wantStatus, response.Body.String())
	}
	return append([]byte(nil), response.Body.Bytes()...)
}

func assertDeniedMutation(t *testing.T, config AuthenticatedMutationConfig, caseName string, spec mutationRequestSpec) {
	t.Helper()
	before := config.MutationSnapshot()
	first := mutationRequest(t, config, spec)
	assertMutationSnapshot(t, config, before)
	if config.ValidateDeniedResponse != nil {
		config.ValidateDeniedResponse(t, caseName, first)
	}
	spec.requestID = uuid.Must(uuid.NewV7()).String()
	second := mutationRequest(t, config, spec)
	assertMutationSnapshot(t, config, before)
	if canonicalResponseBody(t, first) != canonicalResponseBody(t, second) {
		t.Fatalf("denial replay changed: first=%s second=%s", first, second)
	}
}

func canonicalResponseBody(t testing.TB, body []byte) string {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		return string(body)
	}
	delete(value, "request_id")
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("canonical response body: %v", err)
	}
	return string(canonical)
}

func validateAuthenticatedMutationConfig(t testing.TB, config AuthenticatedMutationConfig) {
	t.Helper()
	if config.Module == "" || config.Audience == "" || config.Issuer == "" || config.KeyID == "" || config.SigningKey == nil || config.Permission == "" || config.Handler == nil || config.Method == "" || config.Path == "" || len(config.Body) == 0 || len(config.ChangedBody) == 0 || config.TenantID.IsZero() || config.OtherTenantID.IsZero() || config.ActorID == "" || config.CommandID == "" || config.SuccessStatus == 0 || config.ConflictStatus == 0 || config.CrossTenantStatus == 0 || config.MutationSnapshot == nil || config.AssertPositiveEvidence == nil || config.ValidateSuccessReplay == nil {
		t.Fatalf("incomplete authenticated mutation evidence config: %#v", config)
	}
	if strings.Contains(config.Path, "tenant") {
		t.Fatalf("production mutation path accepts a tenant component: %s", config.Path)
	}
	found := 0
	for _, definition := range config.Catalog {
		if definition.Code == config.Permission {
			found++
		}
		if strings.Contains(string(definition.Code), "*") {
			t.Fatalf("wildcard permission published in owner catalog: %q", definition.Code)
		}
	}
	if found != 1 {
		t.Fatalf("exact permission %q appears %d times in owner catalog", config.Permission, found)
	}
}

func mutationToken(t testing.TB, config AuthenticatedMutationConfig, tenantID httpx.TenantID, audience string, granted []string) string {
	t.Helper()
	claims := httpx.Claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: config.Issuer, Subject: config.ActorID, Audience: jwt.ClaimStrings{audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now())}, TenantID: tenantID.String(), ClientID: "phase1b-authenticated-mutation-evidence", Permissions: granted}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = config.KeyID
	raw, err := token.SignedString(config.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// RSAJWTIssuer is a disposable standards-shaped JWKS issuer for local evidence
// execution. It supplies no credentials outside the current test process.
type RSAJWTIssuer struct {
	URL, KeyID, JWKSJSON string
	PrivateKey           *rsa.PrivateKey
}

func NewRSAJWTIssuer(t testing.TB) RSAJWTIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "phase1b-authenticated-mutation"
	jwks, err := json.Marshal(map[string]any{"keys": []map[string]any{{"kty": "RSA", "kid": keyID, "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_JWKS_JSON", string(jwks))
	return RSAJWTIssuer{URL: "https://authenticated-mutation-evidence.invalid", KeyID: keyID, JWKSJSON: string(jwks), PrivateKey: key}
}

func injectMutationField(t testing.TB, body []byte, field string, value any) []byte {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	payload[field] = value
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertMutationSnapshot(t testing.TB, config AuthenticatedMutationConfig, before string) {
	t.Helper()
	if after := config.MutationSnapshot(); after != before {
		t.Fatalf("owner/Audit/outbox mutation: before=%s after=%s", before, after)
	}
}

func JSONReplayFlag(t testing.TB, first, replay []byte, idFields ...string) {
	t.Helper()
	var left, right map[string]any
	if err := json.Unmarshal(first, &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(replay, &right); err != nil {
		t.Fatal(err)
	}
	for _, field := range idFields {
		if fmt.Sprint(left[field]) == "" || left[field] != right[field] {
			t.Fatalf("replay field %s changed: first=%v replay=%v", field, left[field], right[field])
		}
	}
	if left["replayed"] != false || right["replayed"] != true {
		t.Fatalf("replay flags first=%v replay=%v", left["replayed"], right["replayed"])
	}
}
