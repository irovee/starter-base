package httpx

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// RouteRule defines an ordered HTTP route rule with arbitrary matching logic
// and arbitrary route metadata.
type RouteRule[T any] struct {
	Match func(method string, path string) (T, bool)
}

// ExactRouteRule defines an exact HTTP method/path rule with arbitrary route
// metadata.
type ExactRouteRule[T any] struct {
	Method string
	Path   string
	Value  T
}

// RoutePermission defines an exact HTTP method/path permission requirement.
type RoutePermission struct {
	Method     string
	Path       string
	Permission string
}

// ReadWriteCRUDRouteOptions controls which standard CRUD routes are emitted by
// the read/write CRUD route helpers.
type ReadWriteCRUDRouteOptions struct {
	IncludePut    bool
	IncludePatch  bool
	IncludeDelete bool
}

// ReadWritePermission returns the read or write permission for the given HTTP
// method. GET/HEAD/OPTIONS use the read permission; every other method uses the
// write permission.
func ReadWritePermission(method string, readPermission string, writePermission string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return readPermission
	default:
		return writePermission
	}
}

// MatchAnyPrefix reports whether path starts with any provided prefix.
func MatchAnyPrefix(path string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// MatchAnySuffix reports whether path ends with any provided suffix.
func MatchAnySuffix(path string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

// PrefixReadWritePermissionRule returns a route rule that maps any matching
// prefix onto a read/write permission pair.
func PrefixReadWritePermissionRule(prefixes []string, readPermission string, writePermission string) RouteRule[string] {
	return RouteRule[string]{
		Match: func(method string, path string) (string, bool) {
			if !MatchAnyPrefix(path, prefixes...) {
				return "", false
			}
			return ReadWritePermission(method, readPermission, writePermission), true
		},
	}
}

// PrefixSuffixPermissionRule returns a route rule that matches any provided
// prefix plus any provided suffix, optionally constrained to one or more HTTP
// methods.
func PrefixSuffixPermissionRule(prefixes []string, suffixes []string, permission string, methods ...string) RouteRule[string] {
	allowedMethods := map[string]struct{}{}
	for _, method := range methods {
		allowedMethods[method] = struct{}{}
	}
	return RouteRule[string]{
		Match: func(method string, path string) (string, bool) {
			if len(allowedMethods) > 0 {
				if _, ok := allowedMethods[method]; !ok {
					return "", false
				}
			}
			if !MatchAnyPrefix(path, prefixes...) || !MatchAnySuffix(path, suffixes...) {
				return "", false
			}
			return permission, true
		},
	}
}

// AppendExactRoutePermission appends one exact method/path permission route.
func AppendExactRoutePermission(dst []RoutePermission, method string, path string, permission string) []RoutePermission {
	return append(dst, RoutePermission{
		Method:     method,
		Path:       path,
		Permission: permission,
	})
}

// AppendExactRouteRule appends one exact method/path rule with arbitrary route
// metadata.
func AppendExactRouteRule[T any](dst []ExactRouteRule[T], method string, path string, value T) []ExactRouteRule[T] {
	return append(dst, ExactRouteRule[T]{
		Method: method,
		Path:   path,
		Value:  value,
	})
}

// ExactRoutePermissionConfig configures exact method/path authorization using
// module-supplied route rules and authorization behavior.
type ExactRoutePermissionConfig struct {
	Rules     []RoutePermission
	Authorize func(*gin.Context, string) bool
}

// ExactRoutePermissionListConfig configures exact method/path authorization
// using permissions resolved from auth claims and an optional header fallback.
type ExactRoutePermissionListConfig struct {
	Rules                   []RoutePermission
	HeaderName              string
	AdminPermissions        []string
	PermissionDeniedCode    string
	PermissionDeniedMessage string
	WhenMissing             func(*gin.Context) bool
}

// RoutePermissionListConfig configures ordered route-rule authorization using
// permissions resolved from auth claims with an optional header fallback, an
// optional admin override, and an optional per-route validator.
type RoutePermissionListConfig struct {
	Rules                   []RouteRule[string]
	HeaderName              string
	AdminPermissions        []string
	PermissionDeniedCode    string
	PermissionDeniedMessage string
	Validate                func(*gin.Context, string) error
	WhenMissing             func(*gin.Context) bool
}

// ExactRoutePermissionClaimsConfig configures exact method/path authorization
// using claims permission checks plus an optional per-route claims
// validator.
type ExactRoutePermissionClaimsConfig[T any] struct {
	Rules       []ExactRouteRule[T]
	Permission  func(T) string
	Validate    func(*gin.Context, *Claims, T) error
	WhenMissing func(*gin.Context) bool
}

// ExactRouteAnyPermissionConfig configures exact method/path authorization for
// route rules that may allow one of several permissions through a caller-owned
// permission check function.
type ExactRouteAnyPermissionConfig[T any] struct {
	Rules         []ExactRouteRule[T]
	Permissions   func(T) []string
	HasPermission func(*gin.Context, string) bool
	OnGranted     func(*gin.Context, string)
	OnDenied      func(*gin.Context, string)
	WhenMissing   func(*gin.Context) bool
}

// RoutePermissionClaimsConfig configures ordered route-rule authorization using
// claims permission checks plus an optional per-route claims validator.
type RoutePermissionClaimsConfig[T any] struct {
	Rules       []RouteRule[T]
	Permission  func(T) string
	Validate    func(*gin.Context, *Claims, T) error
	WhenMissing func(*gin.Context) bool
}

// RouteRuleConfig configures ordered route authorization using module-supplied
// rule matchers and arbitrary route metadata.
type RouteRuleConfig[T any] struct {
	Rules       []RouteRule[T]
	Authorize   func(*gin.Context, T) bool
	WhenMissing func(*gin.Context) bool
}

// ExactRouteRuleConfig configures exact method/path authorization using
// module-supplied route rules and arbitrary route metadata.
type ExactRouteRuleConfig[T any] struct {
	Rules       []ExactRouteRule[T]
	Authorize   func(*gin.Context, T) bool
	WhenMissing func(*gin.Context) bool
}

// MatchRouteRule returns the first matched route metadata from an ordered rule
// list.
func MatchRouteRule[T any](method string, path string, rules []RouteRule[T]) (T, bool) {
	var zero T
	for _, rule := range rules {
		if rule.Match == nil {
			continue
		}
		value, ok := rule.Match(method, path)
		if ok {
			return value, true
		}
	}
	return zero, false
}

// MatchExactRouteRule returns the route metadata for an exact method/path rule
// match.
func MatchExactRouteRule[T any](method string, path string, rules []ExactRouteRule[T]) (T, bool) {
	return MatchRouteRule(method, path, exactRouteRules(rules))
}

// MatchExactRoutePermission returns the permission for an exact method/path
// rule match.
func MatchExactRoutePermission(method string, path string, rules []RoutePermission) (string, bool) {
	value, ok := MatchExactRouteRule(method, path, exactRoutePermissionRules(rules))
	if !ok {
		return "", false
	}
	return value, true
}

// RequireRouteRule enforces ordered route rules using a module-provided
// authorization callback over arbitrary route metadata.
func RequireRouteRule[T any](cfg RouteRuleConfig[T]) gin.HandlerFunc {
	return func(c *gin.Context) {
		required, ok := MatchRouteRule(c.Request.Method, c.FullPath(), cfg.Rules)
		if !ok {
			if cfg.WhenMissing == nil {
				c.Next()
				return
			}
			if !cfg.WhenMissing(c) {
				c.Abort()
				return
			}
			c.Next()
			return
		}
		if cfg.Authorize == nil || !cfg.Authorize(c, required) {
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireExactRouteRule enforces exact method/path rules using a module-
// provided authorization callback over arbitrary route metadata.
func RequireExactRouteRule[T any](cfg ExactRouteRuleConfig[T]) gin.HandlerFunc {
	return RequireRouteRule(RouteRuleConfig[T]{
		Rules:       exactRouteRules(cfg.Rules),
		Authorize:   cfg.Authorize,
		WhenMissing: cfg.WhenMissing,
	})
}

// RequireExactRoutePermission enforces exact method/path permission rules using
// a module-provided authorization callback.
func RequireExactRoutePermission(cfg ExactRoutePermissionConfig) gin.HandlerFunc {
	return RequireExactRouteRule(ExactRouteRuleConfig[string]{
		Rules:     exactRoutePermissionRules(cfg.Rules),
		Authorize: cfg.Authorize,
	})
}

// PermissionsFromContextOrHeader returns permissions from request claims when
// present and falls back to the configured header otherwise.
func PermissionsFromContextOrHeader(c *gin.Context, headerName string) []string {
	if c == nil {
		return nil
	}
	permissions := PermissionsFromContext(c.Request.Context())
	if len(permissions) > 0 {
		return permissions
	}
	if headerName == "" {
		return nil
	}
	return SplitHeaderList(c.GetHeader(headerName))
}

// RequireExactRoutePermissionList enforces exact route permissions using
// permissions resolved from request claims with an optional header fallback and
// optional admin-override permissions.
func RequireExactRoutePermissionList(cfg ExactRoutePermissionListConfig) gin.HandlerFunc {
	return RequireExactRouteRule(ExactRouteRuleConfig[string]{
		Rules:       exactRoutePermissionRules(cfg.Rules),
		WhenMissing: cfg.WhenMissing,
		Authorize: func(c *gin.Context, required string) bool {
			permissions := PermissionsFromContextOrHeader(c, cfg.HeaderName)
			for _, admin := range cfg.AdminPermissions {
				if PermissionInList(permissions, admin) {
					return true
				}
			}
			if PermissionInList(permissions, required) {
				return true
			}
			code := cfg.PermissionDeniedCode
			if code == "" {
				code = baseerrors.CodeAuthForbidden
			}
			message := cfg.PermissionDeniedMessage
			if message == "" {
				message = "missing permission"
			}
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
			return false
		},
	})
}

// RequireRoutePermissionList enforces ordered route-rule permissions using
// permissions resolved from request claims with an optional header fallback
// and optional admin-override permissions.
func RequireRoutePermissionList(cfg RoutePermissionListConfig) gin.HandlerFunc {
	return RequireRouteRule(RouteRuleConfig[string]{
		Rules:       cfg.Rules,
		WhenMissing: cfg.WhenMissing,
		Authorize: func(c *gin.Context, required string) bool {
			if cfg.Validate != nil {
				if err := cfg.Validate(c, required); err != nil {
					WriteError(c, err, nil)
					return false
				}
			}
			permissions := PermissionsFromContextOrHeader(c, cfg.HeaderName)
			for _, admin := range cfg.AdminPermissions {
				if PermissionInList(permissions, admin) {
					return true
				}
			}
			if PermissionInList(permissions, required) {
				return true
			}
			code := cfg.PermissionDeniedCode
			if code == "" {
				code = baseerrors.CodeAuthForbidden
			}
			message := cfg.PermissionDeniedMessage
			if message == "" {
				message = "missing permission"
			}
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
			return false
		},
	})
}

// RequireExactRoutePermissionClaims enforces exact route rules by resolving
// auth claims, checking a rule-derived permission, and then running an
// optional route-specific validator.
func RequireExactRoutePermissionClaims[T any](cfg ExactRoutePermissionClaimsConfig[T]) gin.HandlerFunc {
	return RequireExactRouteRule(ExactRouteRuleConfig[T]{
		Rules:       cfg.Rules,
		WhenMissing: cfg.WhenMissing,
		Authorize: func(c *gin.Context, rule T) bool {
			required := ""
			if cfg.Permission != nil {
				required = cfg.Permission(rule)
			}
			claims, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
				RequiredPermission: required,
			})
			if !ok {
				return false
			}
			if cfg.Validate != nil {
				if err := cfg.Validate(c, claims, rule); err != nil {
					WriteError(c, err, nil)
					return false
				}
			}
			return true
		},
	})
}

// RequireExactRouteAnyPermission enforces exact route rules where a matched
// route may allow one of several permissions checked through a caller-owned
// permission resolver.
func RequireExactRouteAnyPermission[T any](cfg ExactRouteAnyPermissionConfig[T]) gin.HandlerFunc {
	return RequireExactRouteRule(ExactRouteRuleConfig[T]{
		Rules:       cfg.Rules,
		WhenMissing: cfg.WhenMissing,
		Authorize: func(c *gin.Context, rule T) bool {
			var permissions []string
			if cfg.Permissions != nil {
				permissions = cfg.Permissions(rule)
			}
			for _, permission := range permissions {
				if cfg.HasPermission != nil && cfg.HasPermission(c, permission) {
					if cfg.OnGranted != nil {
						cfg.OnGranted(c, permission)
					}
					return true
				}
			}
			if cfg.OnDenied != nil {
				cfg.OnDenied(c, strings.Join(permissions, "|"))
			}
			return false
		},
	})
}

// RequireRoutePermissionClaims enforces ordered route rules by resolving auth
// claims, checking a rule-derived permission, and then running an optional
// route-specific validator.
func RequireRoutePermissionClaims[T any](cfg RoutePermissionClaimsConfig[T]) gin.HandlerFunc {
	return RequireRouteRule(RouteRuleConfig[T]{
		Rules:       cfg.Rules,
		WhenMissing: cfg.WhenMissing,
		Authorize: func(c *gin.Context, rule T) bool {
			required := ""
			if cfg.Permission != nil {
				required = cfg.Permission(rule)
			}
			claims, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
				RequiredPermission: required,
			})
			if !ok {
				return false
			}
			if cfg.Validate != nil {
				if err := cfg.Validate(c, claims, rule); err != nil {
					WriteError(c, err, nil)
					return false
				}
			}
			return true
		},
	})
}

func exactRoutePermissionRules(rules []RoutePermission) []ExactRouteRule[string] {
	out := make([]ExactRouteRule[string], 0, len(rules))
	for _, rule := range rules {
		out = append(out, ExactRouteRule[string]{
			Method: rule.Method,
			Path:   rule.Path,
			Value:  rule.Permission,
		})
	}
	return out
}

// AppendReadWriteCRUDRoutePermissions appends the standard CRUD method/path
// permission routes for a collection using one read permission and one write
// permission.
func AppendReadWriteCRUDRoutePermissions(dst []RoutePermission, collection string, readPermission string, writePermission string, opts ReadWriteCRUDRouteOptions) []RoutePermission {
	rules := AppendExactReadWriteCRUDRouteRules(nil, collection, readPermission, writePermission, opts)
	for _, rule := range rules {
		dst = append(dst, RoutePermission{
			Method:     rule.Method,
			Path:       rule.Path,
			Permission: rule.Value,
		})
	}
	return dst
}

// AppendExactReadWriteCRUDRouteRules appends the standard CRUD method/path
// rules for a collection using one read value and one write value.
func AppendExactReadWriteCRUDRouteRules[T any](dst []ExactRouteRule[T], collection string, readValue T, writeValue T, opts ReadWriteCRUDRouteOptions) []ExactRouteRule[T] {
	dst = append(dst,
		ExactRouteRule[T]{Method: "POST", Path: collection, Value: writeValue},
		ExactRouteRule[T]{Method: "GET", Path: collection, Value: readValue},
		ExactRouteRule[T]{Method: "GET", Path: collection + "/:id", Value: readValue},
	)
	if opts.IncludePut {
		dst = append(dst, ExactRouteRule[T]{Method: "PUT", Path: collection + "/:id", Value: writeValue})
	}
	if opts.IncludePatch {
		dst = append(dst, ExactRouteRule[T]{Method: "PATCH", Path: collection + "/:id", Value: writeValue})
	}
	if opts.IncludeDelete {
		dst = append(dst, ExactRouteRule[T]{Method: "DELETE", Path: collection + "/:id", Value: writeValue})
	}
	return dst
}

func exactRouteRules[T any](rules []ExactRouteRule[T]) []RouteRule[T] {
	out := make([]RouteRule[T], 0, len(rules))
	for _, rule := range rules {
		rule := rule
		out = append(out, RouteRule[T]{
			Match: func(method string, path string) (T, bool) {
				if rule.Method == method && rule.Path == path {
					return rule.Value, true
				}
				var zero T
				return zero, false
			},
		})
	}
	return out
}
