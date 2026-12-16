package authtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// mockAuth emulates exactly the hosted-login surface authtest drives:
// CSRF scoped by tenant_slug, password login with CSRF + client_id,
// session-bound contexts, PKCE authorize redirect, confidential exchange.
func mockAuth(t *testing.T, tenantID string) *httptest.Server {
	t.Helper()
	var lastAuthorize url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/csrf", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tenant_slug") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sess", Value: "s1", Path: "/"})
		_, _ = w.Write([]byte(`{"csrf_token":"csrf-1"}`))
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-CSRF-Token") != "csrf-1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, err := r.Cookie("sess"); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/oauth/contexts", func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("sess"); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"context_type":"tenant","tenant_ref":"` + tenantID + `","context_ref":"ref-1"}]}`))
	})
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		lastAuthorize = query
		if _, err := r.Cookie("sess"); err != nil ||
			query.Get("response_type") != "code" ||
			query.Get("code_challenge") == "" ||
			query.Get("context_ref") != "ref-1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Location", "https://app.test/oauth/callback?code=mock-code-1&state="+query.Get("state"))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "mock-code-1" || r.Form.Get("code_verifier") == "" || r.Form.Get("client_secret") != "shh" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = lastAuthorize
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"access_token":"tok-abc","token_type":"Bearer","expires_in":600,"scope":"openid profile email"}`))
	})
	return httptest.NewServer(mux)
}

func testConfig(server *httptest.Server) Config {
	return Config{
		BaseURL:      server.URL,
		Host:         "auth.local.com",
		ClientID:     "web-1",
		ClientSecret: "shh",
		TenantSlug:   "auth",
		RedirectURI:  "https://auth.local.com/oauth/callback",
	}
}

func TestMintTenantTokenRoundTrip(t *testing.T) {
	server := mockAuth(t, "tenant-1")
	defer server.Close()
	token, err := MintTenantToken(testConfig(server), "admin@example.test", "pw", "tenant-1", "billing-api")
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-abc" {
		t.Fatalf("token = %q, want tok-abc", token)
	}
}

func TestLoginRejectsMissingCredentials(t *testing.T) {
	server := mockAuth(t, "tenant-1")
	defer server.Close()
	if _, err := Login(testConfig(server), "", "pw"); err == nil {
		t.Fatal("expected missing email error")
	}
	if _, err := Login(testConfig(server), "a@b.c", ""); err == nil {
		t.Fatal("expected missing password error")
	}
}

func TestTenantContextRefMissing(t *testing.T) {
	server := mockAuth(t, "tenant-1")
	defer server.Close()
	session, err := Login(testConfig(server), "a@b.c", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.TenantContextRef("tenant-unknown"); err == nil {
		t.Fatal("expected unknown tenant error")
	}
}

func TestTenantTokenRequiresSecret(t *testing.T) {
	server := mockAuth(t, "tenant-1")
	defer server.Close()
	cfg := testConfig(server)
	cfg.ClientSecret = ""
	session, err := Login(cfg, "a@b.c", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.TenantToken(cfg, "ref-1", "billing-api"); err == nil {
		t.Fatal("expected missing secret error")
	}
}
