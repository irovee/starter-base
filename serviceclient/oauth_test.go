package serviceclient

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientCredentialsTokenSourceCachesAndSeparatesScopes(t *testing.T) {
	var calls atomic.Int64
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "client" || r.Form.Get("client_secret") != "secret" || r.Form.Get("audience") != "document-api" {
			t.Fatalf("unexpected token request: %v err=%v", r.Form, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "token-" + r.Form.Get("scope"), "token_type": "Bearer", "expires_in": 300, "scope": r.Form.Get("scope")})
	})}}
	source, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "secret", HTTPClient: httpClient})
	if err != nil {
		t.Fatal(err)
	}
	request := TokenRequest{Audience: "document-api", Scopes: []string{"document.verify"}}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if token, err := source.TokenFor(context.Background(), request); err != nil || token == "" {
				t.Errorf("token=%q err=%v", token, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("token calls=%d, want 1", calls.Load())
	}
	source.Invalidate(request)
	if _, err := source.TokenFor(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("token calls after invalidation=%d, want 2", calls.Load())
	}
}

func TestClientCredentialsTokenSourceRejectsUnsafeContracts(t *testing.T) {
	for _, config := range []ClientCredentialsConfig{{TokenURL: "/oauth/token", ClientID: "c", ClientSecret: "s"}, {TokenURL: "https://auth.example/oauth/token", ClientSecret: "s"}, {TokenURL: "https://auth.example/oauth/token", ClientID: "c"}} {
		if _, err := NewClientCredentialsTokenSource(config); err == nil {
			t.Fatalf("config %+v unexpectedly succeeded", config)
		}
	}
	source := &ClientCredentialsTokenSource{cache: map[string]cachedToken{}, flights: map[string]*tokenFlight{}, now: time.Now}
	if _, err := source.TokenFor(context.Background(), TokenRequest{Audience: "*"}); err == nil {
		t.Fatal("wildcard audience accepted")
	}
}

func TestProvisioningDelegationTokenSourceBindsHeadersAndCache(t *testing.T) {
	var calls atomic.Int64
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:pebblemonk:params:oauth:grant-type:tenant-provisioning" || r.Header.Get(defaultTenantHeader) == "" || r.Header.Get(HeaderCorrelationID) == "" {
			t.Fatalf("unbound delegation request form=%v headers=%v", r.Form, r.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "delegated", "token_type": "Bearer", "expires_in": 120})
	})}}
	source, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "secret", HTTPClient: httpClient, GrantType: "urn:pebblemonk:params:oauth:grant-type:tenant-provisioning", RequireProvisioningMetadata: true})
	if err != nil {
		t.Fatal(err)
	}
	request := TokenRequest{Audience: "masterdata-api", Scopes: []string{"masterdata.tenant_provisioning.execute"}}
	if _, err := source.TokenFor(context.Background(), request); err == nil {
		t.Fatal("missing provisioning metadata accepted")
	}
	metadata := RequestMetadata{TenantID: StringTenant("019f21a9-90c3-7eb5-9fb4-e5274ee25c3f"), CorrelationID: "019f21a9-90c3-7eb5-9fb4-e5274ee25c41"}
	ctx := WithRequestMetadata(context.Background(), metadata)
	if _, err := source.TokenFor(ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, err := source.TokenFor(ctx, request); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
	metadata.CorrelationID = "019f21a9-90c3-7eb5-9fb4-e5274ee25c42"
	if _, err := source.TokenFor(WithRequestMetadata(context.Background(), metadata), request); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("cross-run token reused; calls=%d", calls.Load())
	}
}

func TestPartnerDelegationTokenSourceBindsPartnerApplicationTenantAndUUIDv7Correlation(t *testing.T) {
	var calls atomic.Int64
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:pebblemonk:params:oauth:grant-type:partner-portfolio" || r.Form.Get("partner_id") != "partner-1" || r.Header.Get(HeaderApplicationID) == "" || r.Header.Get(defaultTenantHeader) == "" || r.Header.Get(defaultTenantHeader) == r.Header.Get(HeaderApplicationID) || r.Header.Get(HeaderCorrelationID) == "" {
			t.Fatalf("unbound partner delegation request form=%v headers=%v", r.Form, r.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "partner-delegated", "token_type": "Bearer", "expires_in": 120})
	})}}
	source, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "secret", HTTPClient: httpClient, GrantType: "urn:pebblemonk:params:oauth:grant-type:partner-portfolio", RequirePartnerTenantMetadata: true})
	if err != nil {
		t.Fatal(err)
	}
	request := TokenRequest{Audience: "billing-api", Scopes: []string{"billing.partner_signup.offers.read"}, PartnerID: "partner-1"}
	if _, err := source.TokenFor(context.Background(), request); err == nil {
		t.Fatal("missing partner metadata accepted")
	}
	invalid := WithRequestMetadata(context.Background(), RequestMetadata{ApplicationID: "019f21a9-90c3-7eb5-9fb4-e5274ee25c3f", TenantID: StringTenant("019f21a9-90c3-7eb5-9fb4-e5274ee25c3e"), CorrelationID: "not-uuidv7"})
	if _, err := source.TokenFor(invalid, request); err == nil {
		t.Fatal("non-UUIDv7 correlation accepted")
	}
	ctx := WithRequestMetadata(context.Background(), RequestMetadata{ApplicationID: "019f21a9-90c3-7eb5-9fb4-e5274ee25c3f", TenantID: StringTenant("019f21a9-90c3-7eb5-9fb4-e5274ee25c3e"), CorrelationID: "019f21a9-90c3-7eb5-9fb4-e5274ee25c41"})
	if token, err := source.TokenFor(ctx, request); err != nil || token != "partner-delegated" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestTenantBindingTokenSourceRequiresAndPartitionsByTenant(t *testing.T) {
	var calls atomic.Int64
	seen := map[string]int{}
	var mu sync.Mutex
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		tenantID := r.Header.Get(defaultTenantHeader)
		if r.Form.Get("grant_type") != "client_credentials" || tenantID == "" {
			t.Fatalf("tenant binding request form=%v headers=%v", r.Form, r.Header)
		}
		mu.Lock()
		seen[tenantID]++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "bound-" + tenantID, "token_type": "Bearer", "expires_in": 120})
	})}}
	source, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "secret", HTTPClient: httpClient, RequireTenantBindingMetadata: true})
	if err != nil {
		t.Fatal(err)
	}
	request := TokenRequest{Audience: "workflow-api", Scopes: []string{"workflow.workflow_instance.create"}}
	if _, err := source.TokenFor(context.Background(), request); err == nil {
		t.Fatal("missing trusted tenant metadata accepted")
	}
	tenantA := StringTenant("019f21a9-90c3-7eb5-9fb4-e5274ee25c3f")
	tenantB := StringTenant("019f21a9-90c3-7eb5-9fb4-e5274ee25c40")
	for _, target := range []TenantIdentity{tenantA, tenantA, tenantB} {
		ctx := WithRequestMetadata(context.Background(), RequestMetadata{TenantID: target})
		if token, err := source.TokenFor(ctx, request); err != nil || token != "bound-"+target.String() {
			t.Fatalf("tenant=%s token=%q err=%v", target, token, err)
		}
	}
	if calls.Load() != 2 || seen[tenantA.String()] != 1 || seen[tenantB.String()] != 1 {
		t.Fatalf("token cache was not partitioned by tenant: calls=%d seen=%v", calls.Load(), seen)
	}
}
