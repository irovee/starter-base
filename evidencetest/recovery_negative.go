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

const commerceRecoveryAcknowledgement = "I_UNDERSTAND_THIS_ENABLES_GOVERNED_COMMERCE_RECOVERY_COMMANDS"

// RecoveryNegativeConfig binds the reusable negative-evidence assertions to an
// owner's production activation gate and production router factory.
type RecoveryNegativeConfig struct {
	Module, GateAudience, JWTAudience string
	Permissions                       []string
	RoutePermission                   string
	Method, Path                      string
	Catalog                           []httpx.PermissionDefinition
	Factory                           func() (http.Handler, error)
	MutationSnapshot                  func() string
	MalformedStatus                   int
}

// TestRecoveryProductionRouterNegativeEvidence proves that recovery activation
// failures and authenticated boundary denials are deterministic and cannot
// reach the owner transaction boundary. It never calls a certification router.
func TestRecoveryProductionRouterNegativeEvidence(t *testing.T, config RecoveryNegativeConfig) {
	t.Helper()
	validateRecoveryNegativeConfig(t, config)
	issuer, key := recoveryIssuer(t)
	setModuleAuth(t, config.Module, issuer, config.JWTAudience)
	tenantID, otherTenantID := httpx.MustParseTenantID(uuid.Must(uuid.NewV7()).String()), httpx.MustParseTenantID(uuid.Must(uuid.NewV7()).String())
	actorID := uuid.Must(uuid.NewV7()).String()
	exactToken := recoveryToken(t, key, issuer, tenantID, actorID, config.JWTAudience, config.Permissions)
	wrongAudienceToken := recoveryToken(t, key, issuer, tenantID, actorID, "wrong-"+config.JWTAudience, config.Permissions)

	t.Run("disabled_activation_is_replayed_without_owner_mutation", func(t *testing.T) {
		setRecoveryGate(t, false, config, "")
		first := buildRecoveryFactory(t, config)
		second := buildRecoveryFactory(t, config)
		assertDeterministicRequest(t, config, first, exactToken, tenantID.String(), "{}", config.Method, config.Path, http.StatusNotFound)
		assertDeterministicRequest(t, config, second, exactToken, tenantID.String(), "{}", config.Method, config.Path, http.StatusNotFound)
	})

	t.Run("enabled_wrong_acknowledgement_is_replayed_without_router", func(t *testing.T) {
		setRecoveryGate(t, true, config, "WRONG_ACKNOWLEDGEMENT")
		before := config.MutationSnapshot()
		var first string
		for attempt := 0; attempt < 2; attempt++ {
			handler, err := config.Factory()
			if err == nil || handler != nil || !strings.Contains(err.Error(), "acknowledgement is required") {
				t.Fatalf("attempt %d wrong acknowledgement factory=(%v,%v)", attempt+1, handler, err)
			}
			if attempt == 0 {
				first = err.Error()
			} else if err.Error() != first {
				t.Fatalf("wrong acknowledgement denial changed: first=%q second=%q", first, err.Error())
			}
		}
		assertSnapshot(t, config, before)
	})

	t.Run("authenticated_route_boundaries_fail_closed", func(t *testing.T) {
		setRecoveryGate(t, true, config, commerceRecoveryAcknowledgement)
		handler := buildRecoveryFactory(t, config)
		wildcard := recoveryToken(t, key, issuer, tenantID, actorID, config.JWTAudience, []string{config.Module + ".*"})
		assertDeterministicRequest(t, config, handler, wrongAudienceToken, tenantID.String(), "{}", config.Method, config.Path, http.StatusUnauthorized)
		assertDeterministicRequest(t, config, handler, wildcard, tenantID.String(), "{}", config.Method, config.Path, http.StatusForbidden)
		assertDeterministicRequest(t, config, handler, exactToken, otherTenantID.String(), "{}", config.Method, config.Path, http.StatusForbidden)
		assertDeterministicRequest(t, config, handler, exactToken, tenantID.String(), "{}", config.Method, config.Path, config.MalformedStatus)
		assertDeterministicRequest(t, config, handler, exactToken, tenantID.String(), "{}", config.Method, config.Path+"?tenant_id="+tenantID.String(), http.StatusBadRequest)
		assertDeterministicRequest(t, config, handler, exactToken, tenantID.String(), `{"tenant_id":"`+tenantID.String()+`"}`, config.Method, config.Path, http.StatusBadRequest)
		assertDeterministicFormRequest(t, config, handler, exactToken, tenantID.String())
	})
}

func validateRecoveryNegativeConfig(t *testing.T, config RecoveryNegativeConfig) {
	t.Helper()
	if config.Module == "" || config.GateAudience == "" || config.JWTAudience == "" || config.RoutePermission == "" || config.Method == "" || config.Path == "" || config.Factory == nil || config.MutationSnapshot == nil || config.MalformedStatus == 0 {
		t.Fatalf("incomplete recovery negative configuration: %#v", config)
	}
	if strings.Contains(strings.ToLower(config.Path), "tenant") {
		t.Fatalf("recovery route must not carry tenant in its path: %s", config.Path)
	}
	want := map[string]bool{}
	for _, permission := range config.Permissions {
		if strings.Contains(permission, "*") {
			t.Fatalf("wildcard permission in exact recovery contract: %q", permission)
		}
		want[permission] = true
	}
	if !want[config.RoutePermission] {
		t.Fatalf("route permission %q is absent from activation permissions", config.RoutePermission)
	}
	for _, definition := range config.Catalog {
		delete(want, string(definition.Code))
	}
	if len(want) != 0 {
		t.Fatalf("owner Auth catalog is missing exact recovery permissions: %v", want)
	}
}

func buildRecoveryFactory(t *testing.T, config RecoveryNegativeConfig) http.Handler {
	t.Helper()
	before := config.MutationSnapshot()
	handler, err := config.Factory()
	if err != nil || handler == nil {
		t.Fatalf("production recovery factory=(%v,%v)", handler, err)
	}
	assertSnapshot(t, config, before)
	return handler
}

func assertDeterministicRequest(t *testing.T, config RecoveryNegativeConfig, handler http.Handler, token, tenantHeader, body, method, path string, wantStatus int) {
	t.Helper()
	before := config.MutationSnapshot()
	var firstStatus int
	var firstBody string
	for attempt := 0; attempt < 2; attempt++ {
		request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-Tenant-ID", tenantHeader)
		request.Header.Set("X-Request-ID", "f1b10000000000000000000000000001")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != wantStatus {
			t.Fatalf("attempt %d status=%d want=%d body=%s", attempt+1, response.Code, wantStatus, response.Body.String())
		}
		if attempt == 0 {
			firstStatus, firstBody = response.Code, response.Body.String()
		} else if response.Code != firstStatus || response.Body.String() != firstBody {
			t.Fatalf("denial replay changed: first=(%d,%q) second=(%d,%q)", firstStatus, firstBody, response.Code, response.Body.String())
		}
	}
	assertSnapshot(t, config, before)
}

func assertDeterministicFormRequest(t *testing.T, config RecoveryNegativeConfig, handler http.Handler, token, tenantHeader string) {
	t.Helper()
	before := config.MutationSnapshot()
	var firstStatus int
	var firstBody string
	for attempt := 0; attempt < 2; attempt++ {
		request := httptest.NewRequest(config.Method, config.Path, strings.NewReader("tenant_id="+tenantHeader))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-Tenant-ID", tenantHeader)
		request.Header.Set("X-Request-ID", "f1b10000000000000000000000000002")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code < 400 || response.Code >= 500 {
			t.Fatalf("form tenant attempt %d status=%d body=%s", attempt+1, response.Code, response.Body.String())
		}
		if attempt == 0 {
			firstStatus, firstBody = response.Code, response.Body.String()
		} else if response.Code != firstStatus || response.Body.String() != firstBody {
			t.Fatalf("form tenant denial replay changed: first=(%d,%q) second=(%d,%q)", firstStatus, firstBody, response.Code, response.Body.String())
		}
	}
	assertSnapshot(t, config, before)
}

func assertSnapshot(t *testing.T, config RecoveryNegativeConfig, before string) {
	t.Helper()
	if after := config.MutationSnapshot(); after != before {
		t.Fatalf("owner transaction/persistence/outbox/Audit mutation: before=%s after=%s", before, after)
	}
}

func setRecoveryGate(t *testing.T, enabled bool, config RecoveryNegativeConfig, acknowledgement string) {
	t.Helper()
	if enabled {
		t.Setenv("COMMERCE_RECOVERY_API_ENABLED", "true")
	} else {
		t.Setenv("COMMERCE_RECOVERY_API_ENABLED", "false")
	}
	t.Setenv("COMMERCE_RECOVERY_API_ACK", acknowledgement)
	t.Setenv("COMMERCE_RECOVERY_API_AUDIENCE", config.GateAudience)
	t.Setenv("COMMERCE_RECOVERY_API_PERMISSIONS", strings.Join(config.Permissions, ","))
}

func setModuleAuth(t *testing.T, module, issuer, audience string) {
	t.Helper()
	key := strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(module))
	t.Setenv(key+"_AUTH_REQUIRED", "true")
	t.Setenv(key+"_AUTH_ISSUER", issuer)
	t.Setenv(key+"_AUTH_AUDIENCES", audience)
}

func recoveryIssuer(t *testing.T) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks, err := json.Marshal(map[string]any{"keys": []map[string]any{{"kty": "RSA", "kid": "phase1b-recovery", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_JWKS_JSON", string(jwks))
	return "https://recovery-evidence.invalid", key
}

func recoveryToken(t *testing.T, key *rsa.PrivateKey, issuer string, tenantID httpx.TenantID, actorID, audience string, granted []string) string {
	t.Helper()
	claims := httpx.Claims{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: issuer, Subject: actorID, Audience: jwt.ClaimStrings{audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now())},
		TenantID:         tenantID.String(),
		MembershipID:     uuid.Must(uuid.NewV7()).String(),
		AppID:            uuid.Must(uuid.NewV7()).String(),
		RealmID:          uuid.Must(uuid.NewV7()).String(),
		ScopeType:        "tenant",
		ClientID:         "phase1b-recovery-negative-evidence",
		Azp:              "phase1b-recovery-negative-evidence",
		Permissions:      granted,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "phase1b-recovery"
	token.Header["typ"] = "at+jwt"
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// OwnerMutationProbe is touched only by the owner store boundary. A stable
// snapshot therefore proves denied requests reached neither persistence nor
// the atomic outbox/Audit portion of the owner command transaction.
type OwnerMutationProbe struct{ OwnerTransactions int }

func (probe *OwnerMutationProbe) Touch() { probe.OwnerTransactions++ }
func (probe *OwnerMutationProbe) Snapshot() string {
	return fmt.Sprintf("owner_transactions=%d", probe.OwnerTransactions)
}
