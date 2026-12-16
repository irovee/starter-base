package httpx

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AuthorizationDenialEvidence is the immutable, data-minimized decision passed
// to an optional owner Audit adapter. It deliberately excludes tokens, tenant,
// actor, query, body, and raw path values.
type AuthorizationDenialEvidence struct {
	OccurredAt         time.Time
	Reason             string
	Method             string
	Route              string
	RequestID          string
	RequiredAudience   []string
	RequiredPermission string
}

// AuthorizationDenialHook accepts immutable authorization decision evidence.
// Middleware does not require persistence; owners may adapt this contract to an
// atomic or append-only Audit writer.
type AuthorizationDenialHook interface {
	RecordAuthorizationDenial(context.Context, AuthorizationDenialEvidence) error
}

type AuthorizationDenialHookFunc func(context.Context, AuthorizationDenialEvidence) error

func (f AuthorizationDenialHookFunc) RecordAuthorizationDenial(ctx context.Context, evidence AuthorizationDenialEvidence) error {
	return f(ctx, evidence)
}

type authorizationDenialHookContextKey struct{}

// WithAuthorizationDenialHook binds an optional Audit adapter to one request.
// Composition layers can inject evidence handling without replacing or
// bypassing the module's authentication middleware.
func WithAuthorizationDenialHook(ctx context.Context, hook AuthorizationDenialHook) context.Context {
	if ctx == nil || hook == nil {
		return ctx
	}
	return context.WithValue(ctx, authorizationDenialHookContextKey{}, hook)
}

func authorizationDenialHookFromContext(ctx context.Context) AuthorizationDenialHook {
	if ctx == nil {
		return nil
	}
	hook, _ := ctx.Value(authorizationDenialHookContextKey{}).(AuthorizationDenialHook)
	return hook
}

func recordAuthorizationDenial(c *gin.Context, hook AuthorizationDenialHook, reason string, audiences []string, permission string) {
	if c == nil || c.Request == nil {
		return
	}
	if hook == nil {
		hook = authorizationDenialHookFromContext(c.Request.Context())
	}
	if hook == nil {
		return
	}
	route := c.FullPath()
	if strings.TrimSpace(route) == "" {
		route = "unmatched"
	}
	_ = hook.RecordAuthorizationDenial(c.Request.Context(), AuthorizationDenialEvidence{
		OccurredAt: time.Now().UTC(), Reason: strings.TrimSpace(reason), Method: c.Request.Method,
		Route: route, RequestID: GetRequestID(c.Request.Context()), RequiredAudience: append([]string(nil), audiences...),
		RequiredPermission: strings.TrimSpace(permission),
	})
}
