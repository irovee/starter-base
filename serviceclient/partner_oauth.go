package serviceclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PartnerOAuthClient struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// PartnerClientCredentialsTokenSource selects an Auth workload client only
// from trusted server-side partner context. Each selected source retains Base's
// exact audience/scope cache and refresh behavior.
type PartnerClientCredentialsTokenSource struct {
	sources map[string]*ClientCredentialsTokenSource
}

func NewPartnerClientCredentialsTokenSource(tokenURL, raw string, httpClient *http.Client) (*PartnerClientCredentialsTokenSource, error) {
	return newPartnerClientCredentialsTokenSource(tokenURL, raw, httpClient, "client_credentials", false)
}

// NewPartnerDelegatingClientCredentialsTokenSource creates partner-bound
// sources that request a token for the exact target tenant in request metadata.
func NewPartnerDelegatingClientCredentialsTokenSource(tokenURL, raw, grantType string, httpClient *http.Client) (*PartnerClientCredentialsTokenSource, error) {
	if strings.TrimSpace(grantType) == "" || strings.EqualFold(strings.TrimSpace(grantType), "client_credentials") {
		return nil, errors.New("partner delegation grant type is required")
	}
	return newPartnerClientCredentialsTokenSource(tokenURL, raw, httpClient, grantType, true)
}

func newPartnerClientCredentialsTokenSource(tokenURL, raw string, httpClient *http.Client, grantType string, requirePartnerMetadata bool) (*PartnerClientCredentialsTokenSource, error) {
	clients := map[string]PartnerOAuthClient{}
	if err := json.Unmarshal([]byte(raw), &clients); err != nil {
		return nil, errors.New("partner OAuth client JSON is invalid")
	}
	if len(clients) == 0 {
		return nil, errors.New("at least one partner OAuth client is required")
	}
	source := &PartnerClientCredentialsTokenSource{sources: make(map[string]*ClientCredentialsTokenSource, len(clients))}
	for partner, credentials := range clients {
		partner = strings.TrimSpace(partner)
		if partner == "" {
			return nil, errors.New("partner OAuth client key is required")
		}
		tokenSource, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: tokenURL, ClientID: credentials.ClientID, ClientSecret: credentials.ClientSecret, HTTPClient: httpClient, RefreshSkew: time.Minute, GrantType: grantType, RequirePartnerMetadata: requirePartnerMetadata})
		if err != nil {
			return nil, errors.New("partner OAuth client configuration is invalid")
		}
		source.sources[partner] = tokenSource
	}
	return source, nil
}

func (source *PartnerClientCredentialsTokenSource) TokenForPartner(ctx context.Context, partner string, request TokenRequest) (string, error) {
	if source == nil {
		return "", errors.New("partner OAuth source is unavailable")
	}
	tokenSource := source.sources[strings.TrimSpace(partner)]
	if tokenSource == nil {
		return "", errors.New("partner OAuth client is unavailable")
	}
	request.PartnerID = strings.TrimSpace(partner)
	if metadata, ok := RequestMetadataFromContext(ctx); ok && strings.TrimSpace(metadata.CorrelationID) == "" {
		for _, part := range strings.FieldsFunc(metadata.IdempotencyKey, func(r rune) bool { return r == ':' || r == '/' }) {
			candidate, err := uuid.Parse(part)
			if err == nil && candidate.Version() == 7 {
				metadata.CorrelationID = candidate.String()
				ctx = WithRequestMetadata(ctx, metadata)
				break
			}
		}
	}
	return tokenSource.TokenFor(ctx, request)
}
