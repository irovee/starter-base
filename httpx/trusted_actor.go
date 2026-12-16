package httpx

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	HeaderActorID      = "X-Actor-ID"
	HeaderActorType    = "X-Actor-Type"
	HeaderCallerModule = "X-Caller-Module"
	HeaderPermissions  = "X-Permissions"
)

type trustedActorContextKey struct{}

// TrustedActorContext is the normalized authenticated caller context derived
// from verified claims and trusted request headers.
type TrustedActorContext struct {
	TenantID     TenantID
	ActorID      string
	ActorType    string
	CallerModule string
	Permissions  []string
	RequestID    string
}

// WithTrustedActorContext stores a trusted actor context in request context.
func WithTrustedActorContext(ctx context.Context, trusted TrustedActorContext) context.Context {
	return context.WithValue(ctx, trustedActorContextKey{}, trusted)
}

// TrustedActorContextFromContext returns a trusted actor context from request
// context.
func TrustedActorContextFromContext(ctx context.Context) (TrustedActorContext, bool) {
	value := ctx.Value(trustedActorContextKey{})
	if value == nil {
		return TrustedActorContext{}, false
	}
	trusted, ok := value.(TrustedActorContext)
	return trusted, ok
}

// ResolveTrustedActorContext derives a normalized trusted actor context from
// request headers and authenticated claims.
func ResolveTrustedActorContext(c *gin.Context) TrustedActorContext {
	ctx := c.Request.Context()
	rawTenantID := strings.TrimSpace(c.GetHeader(DefaultTenantHeader))
	if rawTenantID == "" {
		if claims, ok := ClaimsFromContext(ctx); ok && claims != nil {
			if id, err := ParseTenantID(strings.TrimSpace(claims.TenantID)); err == nil {
				rawTenantID = id.String()
			}
		}
	}
	tenantID, _ := ParseTenantID(rawTenantID)
	trusted := TrustedActorContext{
		TenantID:     tenantID,
		ActorID:      strings.TrimSpace(c.GetHeader(HeaderActorID)),
		ActorType:    strings.TrimSpace(c.GetHeader(HeaderActorType)),
		CallerModule: strings.TrimSpace(c.GetHeader(HeaderCallerModule)),
		Permissions:  SplitHeaderList(c.GetHeader(HeaderPermissions)),
		RequestID:    GetRequestID(ctx),
	}
	if trusted.ActorID == "" {
		trusted.ActorID = SubjectFromContext(ctx)
	}
	if trusted.ActorType == "" {
		if ClientIDFromContext(ctx) != "" {
			trusted.ActorType = "service"
		} else {
			trusted.ActorType = "user"
		}
	}
	if trusted.CallerModule == "" {
		trusted.CallerModule = AuthorizedPartyFromContext(ctx)
	}
	if len(trusted.Permissions) == 0 {
		trusted.Permissions = PermissionsFromContext(ctx)
	}
	return trusted
}

// SplitHeaderList parses comma- or space-delimited header values into a clean
// string slice.
func SplitHeaderList(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' '
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
