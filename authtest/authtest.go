// Package authtest mints real tokens against a running Auth service for
// tests and local certification runs. It performs the exact hosted-login
// flow a browser client uses (CSRF fetch, password login, context entry,
// PKCE authorize, confidential code exchange) so tests never hand-roll
// OAuth plumbing or embed client secrets. Credentials always come from the
// caller (flags, env, or files); this package stores none.
package authtest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// Config identifies the Auth service and confidential BFF client.
type Config struct {
	// BaseURL is the direct loopback address, e.g. http://127.0.0.1:8081.
	BaseURL string
	// Host is the tenant-routed hostname, e.g. auth.local.com.
	Host string
	// ClientID is the confidential web client used for login and exchange.
	ClientID string
	// ClientSecret is never logged or persisted by this package.
	ClientSecret string
	// TenantSlug selects the CSRF scope; defaults to "auth".
	TenantSlug string
	// RedirectURI is the registered callback; defaults to https://<host>/oauth/callback.
	RedirectURI string
	// HTTPClient, when nil, defaults to a 30s client.
	HTTPClient *http.Client
}

// Session is an authenticated hosted session (cookie jar).
type Session struct {
	client *http.Client
	base   string
	host   string
}

// contextItem is the subset of /oauth/contexts entries this helper reads.
type contextItem struct {
	TenantRef      string `json:"tenant_ref"`
	ApplicationRef string `json:"application_ref"`
	ContextType    string `json:"context_type"`
	ContextRef     string `json:"context_ref"`
}

func (c Config) withDefaults() Config {
	if c.TenantSlug == "" {
		c.TenantSlug = "auth"
	}
	if c.RedirectURI == "" {
		c.RedirectURI = "https://" + strings.TrimSuffix(strings.TrimSpace(c.Host), "/") + "/oauth/callback"
	}
	return c
}

func (c Config) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c Config) requestURL(path string) string {
	return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + path
}

// Login performs CSRF fetch plus hosted password login and returns the
// authenticated session. The password never leaves the request body.
func Login(cfg Config, email, password string) (*Session, error) {
	cfg = cfg.withDefaults()
	if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Host) == "" {
		return nil, fmt.Errorf("authtest: base URL and host are required")
	}
	if strings.TrimSpace(email) == "" || strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("authtest: email and password are required")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, fmt.Errorf("authtest: client ID is required")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("authtest: cookie jar: %w", err)
	}
	client := cfg.client()
	client.Jar = jar
	csrfURL, err := url.Parse(cfg.requestURL("/csrf"))
	if err != nil {
		return nil, fmt.Errorf("authtest: csrf url: %w", err)
	}
	query := csrfURL.Query()
	query.Set("tenant_slug", cfg.TenantSlug)
	csrfURL.RawQuery = query.Encode()
	csrfReq, err := http.NewRequest(http.MethodGet, csrfURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("authtest: csrf request: %w", err)
	}
	csrfReq.Host = cfg.Host
	csrfResp, err := client.Do(csrfReq)
	if err != nil {
		return nil, fmt.Errorf("authtest: csrf fetch: %w", err)
	}
	defer csrfResp.Body.Close()
	var csrfDoc struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.NewDecoder(csrfResp.Body).Decode(&csrfDoc); err != nil {
		return nil, fmt.Errorf("authtest: csrf decode: %w", err)
	}
	if strings.TrimSpace(csrfDoc.CSRFToken) == "" {
		return nil, fmt.Errorf("authtest: csrf response carried no token (status %d)", csrfResp.StatusCode)
	}
	payload, err := json.Marshal(map[string]string{"email": email, "password": password, "client_id": cfg.ClientID})
	if err != nil {
		return nil, fmt.Errorf("authtest: login payload: %w", err)
	}
	loginReq, err := http.NewRequest(http.MethodPost, cfg.requestURL("/login"), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("authtest: login request: %w", err)
	}
	loginReq.Host = cfg.Host
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-CSRF-Token", csrfDoc.CSRFToken)
	loginResp, err := client.Do(loginReq)
	if err != nil {
		return nil, fmt.Errorf("authtest: login: %w", err)
	}
	defer loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("authtest: login returned HTTP %d", loginResp.StatusCode)
	}
	return &Session{client: client, base: cfg.BaseURL, host: cfg.Host}, nil
}

// TenantContextRef returns the session-bound context_ref for a tenant.
// Refs are single-use and bound to this session; fetch a fresh one per run.
func (s *Session) TenantContextRef(tenantID string) (string, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return "", fmt.Errorf("authtest: tenant ID is required")
	}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(s.base, "/")+"/oauth/contexts", nil)
	if err != nil {
		return "", fmt.Errorf("authtest: contexts request: %w", err)
	}
	req.Host = s.host
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("authtest: contexts: %w", err)
	}
	defer resp.Body.Close()
	var doc struct {
		Items []contextItem `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", fmt.Errorf("authtest: contexts decode: %w", err)
	}
	for _, item := range doc.Items {
		if strings.TrimSpace(item.TenantRef) == tenantID && strings.TrimSpace(item.ContextRef) != "" {
			return item.ContextRef, nil
		}
	}
	return "", fmt.Errorf("authtest: no context_ref for tenant %s", tenantID)
}

// AppContextRef returns the session-bound context_ref for an application.
// App-context tokens are control-plane only: callers must restrict them to
// governed Auth Console operations and never present them to tenant-business
// routes. Refs are single-use and bound to this session.
func (s *Session) AppContextRef(appID string) (string, error) {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return "", fmt.Errorf("authtest: app ID is required")
	}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(s.base, "/")+"/oauth/contexts", nil)
	if err != nil {
		return "", fmt.Errorf("authtest: contexts request: %w", err)
	}
	req.Host = s.host
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("authtest: contexts: %w", err)
	}
	defer resp.Body.Close()
	var doc struct {
		Items []contextItem `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", fmt.Errorf("authtest: contexts decode: %w", err)
	}
	for _, item := range doc.Items {
		if strings.EqualFold(strings.TrimSpace(item.ContextType), "app") && strings.TrimSpace(item.ApplicationRef) == appID && strings.TrimSpace(item.ContextRef) != "" {
			return item.ContextRef, nil
		}
	}
	return "", fmt.Errorf("authtest: no context_ref for app %s", appID)
}

// TenantToken completes PKCE authorize plus confidential code exchange for
// a session-bound context ref and returns the tenant-scoped access token.
func (s *Session) TenantToken(cfg Config, contextRef, audience string) (string, error) {
	cfg = cfg.withDefaults()
	contextRef = strings.TrimSpace(contextRef)
	audience = strings.TrimSpace(audience)
	if contextRef == "" || audience == "" {
		return "", fmt.Errorf("authtest: context ref and audience are required")
	}
	if strings.TrimSpace(cfg.ClientSecret) == "" {
		return "", fmt.Errorf("authtest: client secret is required for code exchange")
	}
	verifier := make([]byte, 48)
	if _, err := rand.Read(verifier); err != nil {
		return "", fmt.Errorf("authtest: verifier: %w", err)
	}
	verifierRaw := base64.RawURLEncoding.EncodeToString(verifier)
	sum := sha256.Sum256([]byte(verifierRaw))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	authURL, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/") + "/oauth/authorize")
	if err != nil {
		return "", fmt.Errorf("authtest: authorize url: %w", err)
	}
	query := authURL.Query()
	query.Set("response_type", "code")
	query.Set("client_id", cfg.ClientID)
	query.Set("redirect_uri", cfg.RedirectURI)
	query.Set("scope", "openid profile email")
	query.Set("state", "authtest")
	query.Set("nonce", "authtest")
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	query.Set("audience", audience)
	query.Set("context_ref", contextRef)
	authURL.RawQuery = query.Encode()
	authReq, err := http.NewRequest(http.MethodGet, authURL.String(), nil)
	if err != nil {
		return "", fmt.Errorf("authtest: authorize request: %w", err)
	}
	authReq.Host = cfg.Host
	// Do not follow the redirect; the code arrives in the Location header.
	noRedirect := *s.client
	noRedirect.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	authResp, err := noRedirect.Do(authReq)
	if err != nil {
		return "", fmt.Errorf("authtest: authorize: %w", err)
	}
	defer authResp.Body.Close()
	location := authResp.Header.Get("Location")
	if authResp.StatusCode != http.StatusFound || location == "" {
		return "", fmt.Errorf("authtest: authorize returned HTTP %d without a redirect", authResp.StatusCode)
	}
	redirectURL, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("authtest: authorize redirect: %w", err)
	}
	code := redirectURL.Query().Get("code")
	if strings.TrimSpace(code) == "" {
		return "", fmt.Errorf("authtest: authorize returned no code")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("redirect_uri", cfg.RedirectURI)
	form.Set("code", code)
	form.Set("code_verifier", verifierRaw)
	tokenReq, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.BaseURL, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("authtest: token request: %w", err)
	}
	tokenReq.Host = cfg.Host
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp, err := s.client.Do(tokenReq)
	if err != nil {
		return "", fmt.Errorf("authtest: token exchange: %w", err)
	}
	defer tokenResp.Body.Close()
	var tokenDoc struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenDoc); err != nil {
		return "", fmt.Errorf("authtest: token decode: %w", err)
	}
	if strings.TrimSpace(tokenDoc.AccessToken) == "" {
		return "", fmt.Errorf("authtest: token exchange returned HTTP %d without an access token", tokenResp.StatusCode)
	}
	return tokenDoc.AccessToken, nil
}

// MintTenantToken performs the full login → context entry → token flow in
// one call. Prefer Session reuse when minting several tokens.
func MintTenantToken(cfg Config, email, password, tenantID, audience string) (string, error) {
	session, err := Login(cfg, email, password)
	if err != nil {
		return "", err
	}
	ref, err := session.TenantContextRef(tenantID)
	if err != nil {
		return "", err
	}
	return session.TenantToken(cfg, ref, audience)
}

// MintAppToken performs the full login → app-context entry → token flow.
// The returned token is control-plane only; see AppContextRef.
func MintAppToken(cfg Config, email, password, appID, audience string) (string, error) {
	session, err := Login(cfg, email, password)
	if err != nil {
		return "", err
	}
	ref, err := session.AppContextRef(appID)
	if err != nil {
		return "", err
	}
	return session.TenantToken(cfg, ref, audience)
}
