package httpx

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// StandardModuleJWTConfigFromEnv builds the common resource-server verifier.
// Runtimes must configure <MODULE>_AUTH_ISSUER or AUTH_ISSUER.
func StandardModuleJWTConfigFromEnv(moduleName string) JWTConfig {
	key := strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(strings.TrimSpace(moduleName)))
	issuer := firstModuleEnv(key+"_AUTH_ISSUER", "AUTH_ISSUER")
	audiences := csvValues(firstModuleEnv(key+"_AUTH_AUDIENCES", key+"_AUTH_AUDIENCE", "AUTH_AUDIENCES", "AUTH_AUDIENCE"))
	if len(audiences) == 0 {
		audiences = []string{strings.ToLower(strings.TrimSpace(moduleName)) + "-api"}
	}
	// Standard module APIs are protected by default. A missing issuer must fail
	// closed at request authentication instead of silently exposing the routes.
	required := envBool(firstModuleEnv(key+"_AUTH_REQUIRED", "AUTH_REQUIRED"), true)
	inlineJWKS := firstModuleEnv(key+"_AUTH_JWKS_JSON", "AUTH_JWKS_JSON")
	internalJWKSBase := firstModuleEnv(key+"_AUTH_JWKS_BASE_URL", "AUTH_JWKS_BASE_URL")
	fetchTimeout, timeoutErr := moduleJWKSFetchTimeout(firstModuleEnv(key+"_AUTH_JWKS_TIMEOUT", "AUTH_JWKS_TIMEOUT"))
	resolver := newDynamicModuleJWKSResolver(strings.TrimRight(issuer, "/"), internalJWKSBase, inlineJWKS, fetchTimeout, 5*time.Minute)
	if timeoutErr != nil {
		resolver.configErr = timeoutErr
	}
	return JWTConfig{
		KeyFunc:            resolver.KeyFunc,
		SigningMethods:     []string{"RS256", "RS384", "RS512"},
		Required:           required,
		Audiences:          audiences,
		ExpirationRequired: required,
		RequiredTokenType:  "at+jwt",
		Leeway:             30 * time.Second,
		ClaimsValidator:    resolver.ValidateClaims,
		AuthFailureLogger: func(_ string, err error) {
			log.Printf("module authentication failed module=%s reason=%s", strings.ToLower(strings.TrimSpace(moduleName)), moduleAuthFailureReason(err))
		},
	}
}

func moduleAuthFailureReason(err error) string {
	if err == nil {
		return "unknown"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "missing bearer"), strings.Contains(message, "missing token"):
		return "missing_token"
	case strings.Contains(message, "unexpected issuer"):
		return "issuer_mismatch"
	case strings.Contains(message, "audience"):
		return "audience_mismatch"
	case strings.Contains(message, "jwks"), strings.Contains(message, "kid"), strings.Contains(message, "signing"), strings.Contains(message, "signature"):
		return "signing_key"
	case strings.Contains(message, "permission catalog"), strings.Contains(message, "permission_catalog"):
		return "permission_catalog"
	case strings.Contains(message, "expired"), strings.Contains(message, "expiration"):
		return "expired"
	default:
		return "invalid_token"
	}
}

func firstModuleEnv(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

func csvValues(raw string) []string {
	values := []string{}
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = appendUnique(values, value)
		}
	}
	return values
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func envBool(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

type dynamicModuleJWKSResolver struct {
	baseIssuer      string
	internalJWKSURL *url.URL
	client          *http.Client
	ttl             time.Duration
	inlineKeys      map[string]moduleJWK
	inlineErr       error
	configErr       error
	mu              sync.Mutex
	caches          map[string]*moduleJWKSCache
}

type moduleJWKSCache struct {
	url       string
	client    *http.Client
	ttl       time.Duration
	mu        sync.Mutex
	expiresAt time.Time
	keys      map[string]moduleJWK
}

type moduleJWK struct {
	key any
	alg string
}

func newDynamicModuleJWKSResolver(issuer, internalJWKSBase, inlineJWKS string, fetchTimeout, ttl time.Duration) *dynamicModuleJWKSResolver {
	if fetchTimeout <= 0 {
		fetchTimeout = 5 * time.Second
	}
	resolver := &dynamicModuleJWKSResolver{
		baseIssuer: strings.TrimRight(strings.TrimSpace(issuer), "/"),
		client:     &http.Client{Timeout: fetchTimeout}, ttl: ttl,
		caches: map[string]*moduleJWKSCache{},
	}
	if strings.TrimSpace(internalJWKSBase) != "" {
		resolver.internalJWKSURL, resolver.configErr = parseInternalJWKSBase(internalJWKSBase)
	}
	if strings.TrimSpace(inlineJWKS) != "" {
		resolver.inlineKeys, resolver.inlineErr = parseModuleJWKS([]byte(inlineJWKS))
	}
	return resolver
}

func (r *dynamicModuleJWKSResolver) KeyFunc(token *jwt.Token) (any, error) {
	issuer, err := tokenIssuer(token)
	if err != nil || !r.allowsIssuer(issuer) {
		return nil, fmt.Errorf("unexpected issuer")
	}
	if r.inlineErr != nil {
		return nil, fmt.Errorf("invalid inline jwks: %w", r.inlineErr)
	}
	if r.configErr != nil {
		return nil, fmt.Errorf("invalid internal jwks configuration: %w", r.configErr)
	}
	if r.inlineKeys != nil {
		return moduleJWKKey(r.inlineKeys, token)
	}
	jwksURL, err := r.jwksURLForIssuer(issuer)
	if err != nil {
		return nil, err
	}
	return r.cacheFor(jwksURL).KeyFunc(token)
}

func (r *dynamicModuleJWKSResolver) ValidateClaims(claims *Claims) error {
	if claims == nil || !r.allowsIssuer(claims.Issuer) {
		return fmt.Errorf("unexpected issuer")
	}
	return DefaultScopeResolver.ValidateAccessTokenProfile(claims)
}

func (r *dynamicModuleJWKSResolver) allowsIssuer(issuer string) bool {
	_, err := r.issuerJWKSPath(issuer)
	return err == nil
}

func moduleJWKSFetchTimeout(raw string) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return 5 * time.Second, nil
	}
	value, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || value < 100*time.Millisecond || value > 30*time.Second {
		return 5 * time.Second, fmt.Errorf("JWKS timeout must be between 100ms and 30s")
	}
	return value, nil
}

func parseInternalJWKSBase(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("internal JWKS base must be an origin-only HTTP(S) URL")
	}
	parsed.Path, parsed.RawPath = "", ""
	return parsed, nil
}

func (r *dynamicModuleJWKSResolver) issuerJWKSPath(rawIssuer string) (string, error) {
	issuer := strings.TrimRight(strings.TrimSpace(rawIssuer), "/")
	if r.baseIssuer == "" || issuer == "" {
		return "", fmt.Errorf("unexpected issuer")
	}
	if issuer == r.baseIssuer {
		return "/oauth/jwks", nil
	}
	for _, family := range []string{"tenants", "realms"} {
		prefix := r.baseIssuer + "/" + family + "/"
		if strings.HasPrefix(issuer, prefix) {
			slug := strings.TrimPrefix(issuer, prefix)
			if !validIssuerSlug(slug) {
				return "", fmt.Errorf("unexpected issuer")
			}
			return "/" + family + "/" + slug + "/oauth/jwks", nil
		}
	}
	return "", fmt.Errorf("unexpected issuer")
}

func validIssuerSlug(slug string) bool {
	if len(slug) < 1 || len(slug) > 160 || slug[0] == '-' || slug[len(slug)-1] == '-' {
		return false
	}
	for _, value := range slug {
		if (value < 'a' || value > 'z') && (value < '0' || value > '9') && value != '-' {
			return false
		}
	}
	return true
}

func (r *dynamicModuleJWKSResolver) jwksURLForIssuer(issuer string) (string, error) {
	path, err := r.issuerJWKSPath(issuer)
	if err != nil {
		return "", err
	}
	if r.internalJWKSURL == nil {
		return strings.TrimRight(strings.TrimSpace(issuer), "/") + "/oauth/jwks", nil
	}
	target := *r.internalJWKSURL
	target.Path = path
	return target.String(), nil
}

func (r *dynamicModuleJWKSResolver) cacheFor(url string) *moduleJWKSCache {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cache := r.caches[url]; cache != nil {
		return cache
	}
	cache := &moduleJWKSCache{url: url, client: r.client, ttl: r.ttl}
	r.caches[url] = cache
	return cache
}

func tokenIssuer(token *jwt.Token) (string, error) {
	if token == nil {
		return "", fmt.Errorf("missing token")
	}
	claims, ok := token.Claims.(interface{ GetIssuer() (string, error) })
	if !ok {
		return "", fmt.Errorf("unsupported claims")
	}
	issuer, err := claims.GetIssuer()
	if err != nil || strings.TrimSpace(issuer) == "" {
		return "", fmt.Errorf("missing issuer")
	}
	return strings.TrimRight(strings.TrimSpace(issuer), "/"), nil
}

func (c *moduleJWKSCache) KeyFunc(token *jwt.Token) (any, error) {
	keys, err := c.get()
	if err != nil {
		return nil, err
	}
	return moduleJWKKey(keys, token)
}

func moduleJWKKey(keys map[string]moduleJWK, token *jwt.Token) (any, error) {
	kid, _ := token.Header["kid"].(string)
	if strings.TrimSpace(kid) == "" {
		return nil, fmt.Errorf("missing kid")
	}
	key, ok := keys[kid]
	if !ok {
		return nil, fmt.Errorf("unknown kid")
	}
	if key.alg != "" && key.alg != token.Method.Alg() {
		return nil, fmt.Errorf("unexpected signing method")
	}
	return key.key, nil
}

func (c *moduleJWKSCache) get() (map[string]moduleJWK, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.keys) > 0 && time.Now().Before(c.expiresAt) {
		return c.keys, nil
	}
	request, err := http.NewRequest(http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks fetch failed: status=%d", response.StatusCode)
	}
	keys, err := parseModuleJWKS(body)
	if err != nil {
		return nil, err
	}
	c.keys, c.expiresAt = keys, time.Now().Add(c.ttl)
	return keys, nil
}

func parseModuleJWKS(body []byte) (map[string]moduleJWK, error) {
	var payload struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	keys := map[string]moduleJWK{}
	for _, item := range payload.Keys {
		if item["kty"] != "RSA" {
			continue
		}
		kid, _ := item["kid"].(string)
		n, _ := item["n"].(string)
		e, _ := item["e"].(string)
		if kid == "" {
			continue
		}
		key, err := rsaKey(n, e)
		if err == nil {
			alg, _ := item["alg"].(string)
			keys[kid] = moduleJWK{key: key, alg: alg}
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("jwks contains no usable signing keys")
	}
	return keys, nil
}

func rsaKey(n, e string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(n)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(e)
	if err != nil {
		return nil, err
	}
	exponent := 0
	for _, value := range eBytes {
		exponent = exponent<<8 + int(value)
	}
	if exponent == 0 {
		return nil, fmt.Errorf("invalid exponent")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: exponent}, nil
}
