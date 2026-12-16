package httpx

import (
	"testing"
	"time"
)

func TestStandardModuleJWTConfigUsesNativeModuleAuthority(t *testing.T) {
	t.Setenv("CRM_AUTH_ISSUER", "https://auth.api-sit.example.com")
	cfg := StandardModuleJWTConfigFromEnv("crm")
	if !cfg.Required {
		t.Fatal("module auth is not required")
	}
	if len(cfg.Audiences) != 1 || cfg.Audiences[0] != "crm-api" {
		t.Fatalf("audiences = %#v", cfg.Audiences)
	}
	if cfg.KeyFunc == nil || cfg.ClaimsValidator == nil || cfg.AuthFailureLogger == nil {
		t.Fatal("native verifier is incomplete")
	}
}

func TestModuleAuthFailureReasonDoesNotExposeErrorDetails(t *testing.T) {
	tests := map[string]string{
		"unexpected issuer":                          "issuer_mismatch",
		"token has invalid audience":                 "audience_mismatch",
		"jwks fetch failed: status=503":              "signing_key",
		"resolve permission catalog: status=404":     "permission_catalog",
		"token is expired":                           "expired",
		"parse failed containing sensitive material": "invalid_token",
	}
	for input, want := range tests {
		if got := moduleAuthFailureReason(assertionError(input)); got != want {
			t.Fatalf("moduleAuthFailureReason(%q) = %q, want %q", input, got, want)
		}
	}
}

type assertionError string

func (e assertionError) Error() string { return string(e) }

func TestStandardModuleJWTConfigHonorsExplicitNativeAudience(t *testing.T) {
	t.Setenv("CRM_AUTH_ISSUER", "https://auth.api.example.com")
	t.Setenv("CRM_AUTH_AUDIENCE", "customer-crm-api")
	cfg := StandardModuleJWTConfigFromEnv("crm")
	if len(cfg.Audiences) != 1 || cfg.Audiences[0] != "customer-crm-api" {
		t.Fatalf("audiences = %#v", cfg.Audiences)
	}
}

func TestDynamicModuleJWKSResolverUsesTrustedInternalBaseForValidatedIssuer(t *testing.T) {
	resolver := newDynamicModuleJWKSResolver("https://auth.example.com", "http://pebblemonk-go-auth", "", time.Second, time.Minute)
	for issuer, want := range map[string]string{
		"https://auth.example.com":                "http://pebblemonk-go-auth/oauth/jwks",
		"https://auth.example.com/tenants/irovee": "http://pebblemonk-go-auth/tenants/irovee/oauth/jwks",
		"https://auth.example.com/realms/irovee":  "http://pebblemonk-go-auth/realms/irovee/oauth/jwks",
	} {
		got, err := resolver.jwksURLForIssuer(issuer)
		if err != nil || got != want {
			t.Fatalf("jwksURLForIssuer(%q) = %q, %v; want %q", issuer, got, err, want)
		}
	}
}

func TestDynamicModuleJWKSResolverRejectsArbitraryIssuerPaths(t *testing.T) {
	resolver := newDynamicModuleJWKSResolver("https://auth.example.com", "http://pebblemonk-go-auth", "", time.Second, time.Minute)
	for _, issuer := range []string{
		"https://attacker.example/tenants/irovee",
		"https://auth.example.com/tenants/irovee/extra",
		"https://auth.example.com/tenants/Irovee",
		"https://auth.example.com/tenants/../oauth",
		"https://auth.example.com/realms/irovee/extra",
		"https://auth.example.com/realms/Irovee",
	} {
		if _, err := resolver.jwksURLForIssuer(issuer); err == nil {
			t.Fatalf("issuer %q was accepted", issuer)
		}
	}
}

func TestDynamicModuleJWKSResolverRejectsUnsafeInternalBaseAndTimeout(t *testing.T) {
	for _, value := range []string{"https://user:pass@auth.internal", "https://auth.internal/base", "https://auth.internal?target=other"} {
		if _, err := parseInternalJWKSBase(value); err == nil {
			t.Fatalf("internal base %q was accepted", value)
		}
	}
	for _, value := range []string{"invalid", "50ms", "31s"} {
		if _, err := moduleJWKSFetchTimeout(value); err == nil {
			t.Fatalf("timeout %q was accepted", value)
		}
	}
}

func containsValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
