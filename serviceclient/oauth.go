package serviceclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const oauthTokenResponseLimit = 32 << 10

// ClientCredentialsConfig configures a reusable OAuth 2.0 client-credentials source.
type ClientCredentialsConfig struct {
	TokenURL                     string
	ClientID                     string
	ClientSecret                 string
	HTTPClient                   *http.Client
	RefreshSkew                  time.Duration
	GrantType                    string
	RequireProvisioningMetadata  bool
	RequirePartnerMetadata       bool
	RequirePartnerTenantMetadata bool
	RequireTenantBindingMetadata bool
}

type cachedToken struct {
	value     string
	expiresAt time.Time
	refreshAt time.Time
}

type tokenFlight struct {
	done  chan struct{}
	token string
	err   error
}

// ClientCredentialsTokenSource caches short-lived tokens in process memory.
// Secrets and access tokens are never persisted by this type.
type ClientCredentialsTokenSource struct {
	tokenURL, clientID, clientSecret string
	httpClient                       *http.Client
	refreshSkew                      time.Duration
	grantType                        string
	requireProvisioningMetadata      bool
	requirePartnerMetadata           bool
	requirePartnerTenantMetadata     bool
	requireTenantBindingMetadata     bool
	mu                               sync.Mutex
	cache                            map[string]cachedToken
	flights                          map[string]*tokenFlight
	now                              func() time.Time
}

func NewClientCredentialsTokenSource(config ClientCredentialsConfig) (*ClientCredentialsTokenSource, error) {
	parsed, err := url.Parse(strings.TrimSpace(config.TokenURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.Fragment != "" {
		return nil, errors.New("OAuth token URL must be an absolute HTTP(S) URL without credentials or fragment")
	}
	if strings.TrimSpace(config.ClientID) == "" || strings.TrimSpace(config.ClientSecret) == "" {
		return nil, errors.New("OAuth client ID and client secret are required")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	grantType := strings.TrimSpace(config.GrantType)
	if grantType == "" {
		grantType = "client_credentials"
	}
	if strings.ContainsAny(grantType, "\r\n") {
		return nil, errors.New("OAuth grant type is invalid")
	}
	metadataModes := 0
	for _, required := range []bool{config.RequireProvisioningMetadata, config.RequirePartnerMetadata, config.RequirePartnerTenantMetadata, config.RequireTenantBindingMetadata} {
		if required {
			metadataModes++
		}
	}
	if metadataModes > 1 {
		return nil, errors.New("OAuth token source cannot require multiple delegation metadata modes")
	}
	return &ClientCredentialsTokenSource{tokenURL: parsed.String(), clientID: strings.TrimSpace(config.ClientID), clientSecret: config.ClientSecret, httpClient: client, refreshSkew: config.RefreshSkew, grantType: grantType, requireProvisioningMetadata: config.RequireProvisioningMetadata, requirePartnerMetadata: config.RequirePartnerMetadata, requirePartnerTenantMetadata: config.RequirePartnerTenantMetadata, requireTenantBindingMetadata: config.RequireTenantBindingMetadata, cache: map[string]cachedToken{}, flights: map[string]*tokenFlight{}, now: time.Now}, nil
}

func (s *ClientCredentialsTokenSource) Token(ctx context.Context, audience string) (string, error) {
	return s.TokenFor(ctx, TokenRequest{Audience: audience})
}

func (s *ClientCredentialsTokenSource) TokenFor(ctx context.Context, request TokenRequest) (string, error) {
	audience, scopes, key, err := normalizeTokenRequest(request)
	if err != nil {
		return "", err
	}
	metadata, err := s.delegationMetadata(ctx, request)
	if err != nil {
		return "", err
	}
	key += metadata.cacheSuffix()
	now := s.now().UTC()
	s.mu.Lock()
	if token, ok := s.cache[key]; ok && now.Before(token.refreshAt) && now.Before(token.expiresAt) {
		s.mu.Unlock()
		return token.value, nil
	}
	if flight, ok := s.flights[key]; ok {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-flight.done:
			return flight.token, flight.err
		}
	}
	flight := &tokenFlight{done: make(chan struct{})}
	s.flights[key] = flight
	s.mu.Unlock()

	token, expiresIn, err := s.acquire(ctx, audience, scopes, metadata)
	if err == nil {
		expiresAt := s.now().UTC().Add(expiresIn)
		skew := s.refreshSkew
		if skew <= 0 {
			skew = expiresIn / 10
			if skew < 30*time.Second {
				skew = 30 * time.Second
			}
		}
		if skew >= expiresIn {
			skew = expiresIn / 2
		}
		s.mu.Lock()
		s.cache[key] = cachedToken{value: token, expiresAt: expiresAt, refreshAt: expiresAt.Add(-skew)}
		s.mu.Unlock()
	}
	s.mu.Lock()
	delete(s.flights, key)
	flight.token, flight.err = token, err
	close(flight.done)
	s.mu.Unlock()
	return token, err
}

func (s *ClientCredentialsTokenSource) Invalidate(request TokenRequest) {
	_, _, key, err := normalizeTokenRequest(request)
	if err != nil {
		return
	}
	s.mu.Lock()
	delete(s.cache, key)
	s.mu.Unlock()
}

func (s *ClientCredentialsTokenSource) InvalidateFor(ctx context.Context, request TokenRequest) {
	_, _, key, err := normalizeTokenRequest(request)
	if err != nil {
		return
	}
	metadata, err := s.delegationMetadata(ctx, request)
	if err != nil {
		return
	}
	s.mu.Lock()
	delete(s.cache, key+metadata.cacheSuffix())
	s.mu.Unlock()
}

type provisioningDelegationMetadata struct {
	tenantID, applicationID, correlationID, partnerID string
}

func (m provisioningDelegationMetadata) cacheSuffix() string {
	if m.tenantID == "" && m.applicationID == "" && m.correlationID == "" && m.partnerID == "" {
		return ""
	}
	return "\x00" + m.tenantID + "\x00" + m.applicationID + "\x00" + m.partnerID + "\x00" + m.correlationID
}

func (s *ClientCredentialsTokenSource) delegationMetadata(ctx context.Context, tokenRequest TokenRequest) (provisioningDelegationMetadata, error) {
	if !s.requireProvisioningMetadata && !s.requirePartnerMetadata && !s.requirePartnerTenantMetadata && !s.requireTenantBindingMetadata {
		return provisioningDelegationMetadata{}, nil
	}
	metadata, ok := RequestMetadataFromContext(ctx)
	if s.requireTenantBindingMetadata {
		if !ok || tenantIDIsZero(metadata.TenantID) {
			return provisioningDelegationMetadata{}, errors.New("tenant-bound service token requires trusted tenant metadata")
		}
		return provisioningDelegationMetadata{tenantID: tenantIDString(metadata.TenantID), correlationID: strings.TrimSpace(metadata.CorrelationID)}, nil
	}
	if !ok || strings.TrimSpace(metadata.CorrelationID) == "" || (s.requirePartnerTenantMetadata && (tenantIDIsZero(metadata.TenantID) || strings.TrimSpace(metadata.ApplicationID) == "")) || (s.requirePartnerMetadata && strings.TrimSpace(metadata.ApplicationID) == "") || (s.requireProvisioningMetadata && tenantIDIsZero(metadata.TenantID) && strings.TrimSpace(metadata.ApplicationID) == "") {
		if s.requirePartnerTenantMetadata {
			return provisioningDelegationMetadata{}, errors.New("partner OAuth requires trusted Application, tenant, partner, and UUIDv7 correlation metadata")
		}
		if s.requirePartnerMetadata {
			return provisioningDelegationMetadata{}, errors.New("partner OAuth requires trusted application, partner, and UUIDv7 correlation metadata")
		}
		return provisioningDelegationMetadata{}, errors.New("provisioning OAuth requires trusted tenant and correlation metadata")
	}
	correlationID := strings.TrimSpace(metadata.CorrelationID)
	if s.requirePartnerTenantMetadata || s.requirePartnerMetadata {
		correlationUUID, parseErr := uuid.Parse(correlationID)
		applicationUUID, applicationErr := uuid.Parse(strings.TrimSpace(metadata.ApplicationID))
		partnerID := strings.TrimSpace(tokenRequest.PartnerID)
		if parseErr != nil || correlationUUID.Version() != 7 || applicationErr != nil || applicationUUID.Version() != 7 || partnerID == "" || strings.ContainsAny(partnerID, "\r\n") {
			return provisioningDelegationMetadata{}, errors.New("partner OAuth requires UUIDv7 application, partner, and correlation metadata")
		}
		delegation := provisioningDelegationMetadata{applicationID: applicationUUID.String(), correlationID: correlationUUID.String(), partnerID: partnerID}
		if s.requirePartnerTenantMetadata {
			if tenantIDIsZero(metadata.TenantID) {
				return provisioningDelegationMetadata{}, errors.New("partner OAuth requires a trusted seller-workspace tenant")
			}
			delegation.tenantID = tenantIDString(metadata.TenantID)
		}
		return delegation, nil
	}
	return provisioningDelegationMetadata{tenantID: tenantIDString(metadata.TenantID), applicationID: strings.TrimSpace(metadata.ApplicationID), correlationID: correlationID}, nil
}

func (s *ClientCredentialsTokenSource) acquire(ctx context.Context, audience string, scopes []string, metadata provisioningDelegationMetadata) (string, time.Duration, error) {
	form := url.Values{"grant_type": {s.grantType}, "client_id": {s.clientID}, "client_secret": {s.clientSecret}, "audience": {audience}}
	if len(scopes) > 0 {
		form.Set("scope", strings.Join(scopes, " "))
	}
	if metadata.partnerID != "" {
		form.Set("partner_id", metadata.partnerID)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, fmt.Errorf("create OAuth token request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	if metadata.tenantID != "" {
		request.Header.Set(defaultTenantHeader, metadata.tenantID)
	}
	if metadata.applicationID != "" {
		request.Header.Set(HeaderApplicationID, metadata.applicationID)
	}
	if metadata.correlationID != "" {
		request.Header.Set(HeaderCorrelationID, metadata.correlationID)
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", 0, fmt.Errorf("request OAuth service token: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, oauthTokenResponseLimit+1))
	if err != nil {
		return "", 0, fmt.Errorf("read OAuth token response: %w", err)
	}
	if len(body) > oauthTokenResponseLimit {
		return "", 0, errors.New("OAuth token response exceeds limit")
	}
	if response.StatusCode != http.StatusOK {
		preview := strings.TrimSpace(string(body))
		if len(preview) > 500 {
			preview = preview[:500]
		}
		if preview != "" {
			return "", 0, fmt.Errorf("OAuth token endpoint returned HTTP %d: %s", response.StatusCode, preview)
		}
		return "", 0, fmt.Errorf("OAuth token endpoint returned HTTP %d", response.StatusCode)
	}
	var result struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
		Scope       string `json:"scope,omitempty"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return "", 0, fmt.Errorf("decode OAuth token response: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return "", 0, errors.New("OAuth token response contains trailing JSON")
	}
	if strings.TrimSpace(result.AccessToken) == "" || !strings.EqualFold(strings.TrimSpace(result.TokenType), "Bearer") || result.ExpiresIn <= 0 {
		return "", 0, errors.New("OAuth token response is incomplete")
	}
	return result.AccessToken, time.Duration(result.ExpiresIn) * time.Second, nil
}

func normalizeTokenRequest(request TokenRequest) (string, []string, string, error) {
	audience := strings.TrimSpace(request.Audience)
	if audience == "" || strings.Contains(audience, "*") || strings.ContainsAny(audience, "\r\n") {
		return "", nil, "", errors.New("exact OAuth audience is required")
	}
	seen := map[string]struct{}{}
	scopes := make([]string, 0, len(request.Scopes))
	for _, raw := range request.Scopes {
		for _, scope := range strings.Fields(raw) {
			if strings.Contains(scope, "*") || strings.ContainsAny(scope, "\r\n") {
				return "", nil, "", errors.New("OAuth scopes must be exact")
			}
			if _, ok := seen[scope]; !ok {
				seen[scope] = struct{}{}
				scopes = append(scopes, scope)
			}
		}
	}
	sort.Strings(scopes)
	return audience, scopes, audience + "\x00" + strings.Join(scopes, " "), nil
}
