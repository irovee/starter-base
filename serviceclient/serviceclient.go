package serviceclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// TenantIdentity is the minimal tenant scope contract for outbound request
// metadata. The canonical EE implementation is tenant.ID; OSS callers may
// use StringTenant for explicit unscoped values. It is an interface (rather
// than a string) so existing tenant.ID callers keep compiling without OSS
// importing the tenant package.
type TenantIdentity interface {
	String() string
	IsZero() bool
}

// stringTenantID is the OSS unscoped tenant scope value.
type stringTenantID string

func (s stringTenantID) String() string { return string(s) }

func (s stringTenantID) IsZero() bool { return strings.TrimSpace(string(s)) == "" }

// StringTenant wraps an explicit scope value as a TenantIdentity without
// pulling in the tenant package.
func StringTenant(id string) TenantIdentity { return stringTenantID(strings.TrimSpace(id)) }

func tenantIDString(id TenantIdentity) string {
	if id == nil {
		return ""
	}
	return strings.TrimSpace(id.String())
}

func tenantIDIsZero(id TenantIdentity) bool {
	if id == nil {
		return true
	}
	return id.IsZero()
}

const (
	HeaderRequestID      = "X-Request-ID"
	HeaderTraceParent    = "Traceparent"
	HeaderIdempotencyKey = "Idempotency-Key"
	HeaderActorUserID    = "X-Actor-User-ID"
	HeaderCorrelationID  = "X-Correlation-ID"
	HeaderCausationID    = "X-Causation-ID"
	HeaderPurpose        = "X-Purpose"
	HeaderApplicationID  = "X-Application-ID"
	defaultTenantHeader  = "X-Tenant-ID"
)

type metadataContextKey struct{}

// RequestMetadata is the allowlist of trusted values propagated between services.
type RequestMetadata struct {
	TenantID       TenantIdentity
	ApplicationID  string
	RequestID      string
	TraceParent    string
	IdempotencyKey string
	ActorUserID    string
	CorrelationID  string
	CausationID    string
	Purpose        string
}

// WithRequestMetadata stores trusted request metadata for an outbound call.
func WithRequestMetadata(ctx context.Context, metadata RequestMetadata) context.Context {
	return context.WithValue(ctx, metadataContextKey{}, metadata)
}

// RequestMetadataFromContext returns trusted outbound metadata when present.
func RequestMetadataFromContext(ctx context.Context) (RequestMetadata, bool) {
	metadata, ok := ctx.Value(metadataContextKey{}).(RequestMetadata)
	return metadata, ok
}

// TokenSource returns a service credential for one configured audience.
type TokenSource interface {
	Token(context.Context, string) (string, error)
}

// ScopedTokenSource acquires a credential for one exact audience and scope set.
// Implementations must treat scopes as an allowlist, not as advisory metadata.
type ScopedTokenSource interface {
	TokenFor(context.Context, TokenRequest) (string, error)
}

// InvalidatingTokenSource allows a client to discard a rejected cached token.
// The failed business request is never replayed automatically.
type InvalidatingTokenSource interface {
	Invalidate(TokenRequest)
}

// ContextInvalidatingTokenSource invalidates credentials whose cache boundary
// also includes trusted request metadata such as tenant and correlation IDs.
type ContextInvalidatingTokenSource interface {
	InvalidateFor(context.Context, TokenRequest)
}

// TokenRequest is the normalized credential request for one service target.
type TokenRequest struct {
	Audience string
	Scopes   []string
	// PartnerID is sent only by token sources configured for a partner-bound
	// delegation grant. The issuer remains responsible for validating ownership.
	PartnerID string
}

// TokenSourceFunc adapts a function to TokenSource.
type TokenSourceFunc func(context.Context, string) (string, error)

func (f TokenSourceFunc) Token(ctx context.Context, audience string) (string, error) {
	return f(ctx, audience)
}

// Target is a configured logical service destination.
type Target struct {
	Name         string
	BaseURL      string
	Audience     string
	Scopes       []string
	TenantHeader string
}

// Config builds a target client factory.
type Config struct {
	HTTPClient  *http.Client
	Targets     []Target
	TokenSource TokenSource
}

// Factory resolves clients by configured target name only.
type Factory struct {
	httpClient  *http.Client
	targets     map[string]resolvedTarget
	tokenSource TokenSource
}

type resolvedTarget struct {
	Target
	baseURL *url.URL
}

// Client sends requests to one immutable configured target.
type Client struct {
	httpClient  *http.Client
	target      resolvedTarget
	tokenSource TokenSource
}

// NewFactory validates and indexes configured service targets.
func NewFactory(config Config) (*Factory, error) {
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	targets := make(map[string]resolvedTarget, len(config.Targets))
	for _, target := range config.Targets {
		name := strings.TrimSpace(target.Name)
		if name == "" {
			return nil, errors.New("service target name is required")
		}
		if _, exists := targets[name]; exists {
			return nil, fmt.Errorf("duplicate service target %q", name)
		}
		parsed, err := url.Parse(strings.TrimSpace(target.BaseURL))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf("service target %q requires an absolute base URL", name)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return nil, fmt.Errorf("service target %q uses unsupported scheme %q", name, parsed.Scheme)
		}
		if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, fmt.Errorf("service target %q base URL must not contain credentials, query, or fragment", name)
		}
		target.Name = name
		if strings.TrimSpace(target.TenantHeader) == "" {
			target.TenantHeader = defaultTenantHeader
		}
		if err := validateTenantHeader(target.TenantHeader); err != nil {
			return nil, fmt.Errorf("service target %q: %w", name, err)
		}
		targets[name] = resolvedTarget{Target: target, baseURL: parsed}
	}
	return &Factory{httpClient: httpClient, targets: targets, tokenSource: config.TokenSource}, nil
}

// Client returns an outbound client for a configured logical target.
func (f *Factory) Client(name string) (*Client, error) {
	target, ok := f.targets[strings.TrimSpace(name)]
	if !ok {
		return nil, fmt.Errorf("service target %q is not configured", name)
	}
	return &Client{httpClient: f.httpClient, target: target, tokenSource: f.tokenSource}, nil
}

// NewRequest creates an authenticated request without copying inbound headers.
func (c *Client) NewRequest(ctx context.Context, method, relativePath string, body io.Reader) (*http.Request, error) {
	endpoint, err := c.resolve(relativePath)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil {
		return nil, err
	}
	if c.target.Audience != "" {
		if c.tokenSource == nil {
			return nil, fmt.Errorf("service target %q requires a token source", c.target.Name)
		}
		tokenRequest := TokenRequest{Audience: c.target.Audience, Scopes: append([]string(nil), c.target.Scopes...)}
		var token string
		var err error
		if scoped, ok := c.tokenSource.(ScopedTokenSource); ok {
			token, err = scoped.TokenFor(ctx, tokenRequest)
		} else {
			token, err = c.tokenSource.Token(ctx, c.target.Audience)
		}
		if err != nil {
			return nil, fmt.Errorf("acquire service token for %q: %w", c.target.Name, err)
		}
		if strings.TrimSpace(token) == "" {
			return nil, fmt.Errorf("acquire service token for %q: empty token", c.target.Name)
		}
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if metadata, ok := RequestMetadataFromContext(ctx); ok {
		for header, value := range map[string]string{
			c.target.TenantHeader: tenantIDString(metadata.TenantID),
			HeaderApplicationID:   metadata.ApplicationID,
			HeaderRequestID:       metadata.RequestID,
			HeaderTraceParent:     metadata.TraceParent,
			HeaderIdempotencyKey:  metadata.IdempotencyKey,
			HeaderActorUserID:     metadata.ActorUserID,
			HeaderCorrelationID:   metadata.CorrelationID,
			HeaderCausationID:     metadata.CausationID,
			HeaderPurpose:         metadata.Purpose,
		} {
			if err := setTrustedHeader(request.Header, header, value); err != nil {
				return nil, err
			}
		}
	}
	return request, nil
}

// Do creates and sends one request through the configured HTTP client.
func (c *Client) Do(ctx context.Context, method, relativePath string, body io.Reader) (*http.Response, error) {
	request, err := c.NewRequest(ctx, method, relativePath, body)
	if err != nil {
		return nil, err
	}
	response, err := c.httpClient.Do(request)
	c.invalidateRejectedToken(ctx, response)
	return response, err
}

func (c *Client) invalidateRejectedToken(ctx context.Context, response *http.Response) {
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		return
	}
	if source, ok := c.tokenSource.(ContextInvalidatingTokenSource); ok {
		source.InvalidateFor(ctx, TokenRequest{Audience: c.target.Audience, Scopes: append([]string(nil), c.target.Scopes...)})
	} else if source, ok := c.tokenSource.(InvalidatingTokenSource); ok {
		source.Invalidate(TokenRequest{Audience: c.target.Audience, Scopes: append([]string(nil), c.target.Scopes...)})
	}
}

func (c *Client) resolve(relativePath string) (*url.URL, error) {
	if strings.TrimSpace(relativePath) == "" {
		return nil, errors.New("service request path is required")
	}
	reference, err := url.Parse(relativePath)
	if err != nil {
		return nil, fmt.Errorf("invalid service request path: %w", err)
	}
	if reference.IsAbs() || reference.Host != "" || strings.HasPrefix(relativePath, "//") {
		return nil, errors.New("service request path must be relative")
	}
	cleanedPath := path.Clean("/" + strings.TrimLeft(reference.Path, "/"))
	if strings.Contains("/"+strings.TrimLeft(reference.Path, "/")+"/", "/../") {
		return nil, errors.New("service request path must not contain parent traversal")
	}
	endpoint := *c.target.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + cleanedPath
	endpoint.RawPath = ""
	endpoint.RawQuery = reference.RawQuery
	endpoint.Fragment = ""
	return &endpoint, nil
}

func validateTenantHeader(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "()<>@,;:\\\"/[]?={} \t\r\n") {
		return errors.New("tenant header name is invalid")
	}
	switch strings.ToLower(name) {
	case "authorization", "cookie", "set-cookie", "host":
		return fmt.Errorf("tenant header %q is reserved", name)
	}
	return nil
}

func setTrustedHeader(headers http.Header, name, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if strings.ContainsAny(name, "\r\n") || strings.ContainsAny(value, "\r\n") {
		return errors.New("trusted request metadata contains a newline")
	}
	headers.Set(name, value)
	return nil
}
