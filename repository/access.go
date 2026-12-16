package repository

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"gorm.io/gorm"
)

type accessContextKey struct{}
type authorizedPermissionContextKey struct{}

type AccessGrant struct {
	RoleID             string   `json:"role_id"`
	PermissionPatterns []string `json:"permission_patterns"`
	Effect             string   `json:"effect"`
	ScopeType          string   `json:"scope_type"`
	ScopeID            string   `json:"scope_id"`
	IncludeDescendants bool     `json:"include_descendants"`
}

// EffectiveAccess is the verified organizational scope available to a
// repository operation. Allowed maps canonical scope types to immutable IDs.
type EffectiveAccess struct {
	TenantID             string
	SubjectID            string
	AppID                string
	AuthorizationVersion int64
	HierarchyVersion     int64
	Allowed              map[string][]string
	Grants               []AccessGrant
}

func WithEffectiveAccess(ctx context.Context, access EffectiveAccess) context.Context {
	return context.WithValue(ctx, accessContextKey{}, access)
}

func EffectiveAccessFromContext(ctx context.Context) (EffectiveAccess, bool) {
	value, ok := ctx.Value(accessContextKey{}).(EffectiveAccess)
	return value, ok
}

func WithAuthorizedPermission(ctx context.Context, permission string) context.Context {
	return context.WithValue(ctx, authorizedPermissionContextKey{}, strings.TrimSpace(permission))
}

func AuthorizedPermissionFromContext(ctx context.Context) string {
	value, _ := ctx.Value(authorizedPermissionContextKey{}).(string)
	return strings.TrimSpace(value)
}

type AccessConfig struct {
	Enabled     bool
	Mode        basemetadata.ScopeMode
	ScopeType   string
	TypeColumn  string
	IDColumn    string
	Sensitivity basemetadata.AccessSensitivity
}

func AccessConfigFromDefinition(def *basemetadata.AccessDefinition) AccessConfig {
	if def == nil {
		return AccessConfig{}
	}
	return AccessConfig{Enabled: true, Mode: def.Scope.Mode, ScopeType: strings.TrimSpace(def.Scope.Type), TypeColumn: strings.TrimSpace(def.Scope.TypeField), IDColumn: strings.TrimSpace(def.Scope.IDField), Sensitivity: def.Sensitivity}
}

func (r *BaseRepository[T, ID, K]) applyAccessFilter(ctx context.Context, tx *gorm.DB) (*gorm.DB, error) {
	if !r.access.Enabled || r.access.Mode == basemetadata.ScopeTenant {
		return tx, nil
	}
	access, ok := EffectiveAccessFromContext(ctx)
	if !ok || strings.TrimSpace(access.SubjectID) == "" || access.AuthorizationVersion <= 0 || access.HierarchyVersion <= 0 {
		return nil, baseerrors.New(baseerrors.KindForbidden, "verified organizational access is required", nil)
	}
	permission := AuthorizedPermissionFromContext(ctx)
	if permission == "" {
		return nil, baseerrors.New(baseerrors.KindForbidden, "authorized permission context is required", nil)
	}
	column := func(value string) string {
		if value != "" && !strings.Contains(value, ".") && r.table != "" {
			return r.table + "." + value
		}
		return value
	}
	switch r.access.Mode {
	case basemetadata.ScopeFixed:
		allow, deny := accessGrantIDs(access.Grants, permission, r.access.ScopeType)
		if deny.tenantWide {
			return nil, baseerrors.New(baseerrors.KindForbidden, "resource scope is explicitly denied", nil)
		}
		if allow.tenantWide {
			if len(deny.ids) == 0 {
				return tx, nil
			}
			return tx.Where(column(r.access.IDColumn)+" NOT IN ?", deny.ids), nil
		}
		if len(allow.ids) == 0 {
			return nil, baseerrors.New(baseerrors.KindForbidden, "resource scope is not authorized", nil)
		}
		query := tx.Where(column(r.access.IDColumn)+" IN ?", allow.ids)
		if len(deny.ids) > 0 {
			query = query.Where(column(r.access.IDColumn)+" NOT IN ?", deny.ids)
		}
		return query, nil
	case basemetadata.ScopePolymorphic:
		query := tx.Where("1 = 0")
		for _, scopeType := range accessGrantScopeTypes(access.Grants, permission) {
			allow, deny := accessGrantIDs(access.Grants, permission, scopeType)
			if deny.tenantWide {
				return nil, baseerrors.New(baseerrors.KindForbidden, "resource scope is explicitly denied", nil)
			}
			if allow.tenantWide {
				return tx, nil
			}
			if len(allow.ids) == 0 {
				continue
			}
			condition := tx.Session(&gorm.Session{NewDB: true}).Where(column(r.access.TypeColumn)+" = ? AND "+column(r.access.IDColumn)+" IN ?", scopeType, allow.ids)
			if len(deny.ids) > 0 {
				condition = condition.Where(column(r.access.IDColumn)+" NOT IN ?", deny.ids)
			}
			query = query.Or(condition)
		}
		return query, nil
	default:
		return nil, baseerrors.New(baseerrors.KindForbidden, "resource scope requires an explicit resolver", nil)
	}
}

func (r *BaseRepository[T, ID, K]) validateAccessOnCreate(ctx context.Context, entity *T) error {
	if !r.access.Enabled || r.access.Mode == basemetadata.ScopeTenant {
		return nil
	}
	access, ok := EffectiveAccessFromContext(ctx)
	if !ok || access.AuthorizationVersion <= 0 || access.HierarchyVersion <= 0 {
		return baseerrors.New(baseerrors.KindForbidden, "verified organizational access is required", nil)
	}
	permission := AuthorizedPermissionFromContext(ctx)
	if permission == "" {
		return baseerrors.New(baseerrors.KindForbidden, "authorized permission context is required", nil)
	}
	stmt := &gorm.Statement{DB: r.db}
	if err := stmt.Parse(entity); err != nil {
		return baseerrors.New(baseerrors.KindInternal, "scope validation failed", err)
	}
	read := func(dbColumn string) (string, bool) {
		field := stmt.Schema.LookUpField(dbColumn)
		if field == nil {
			for _, candidate := range stmt.Schema.Fields {
				if candidate.DBName == dbColumn {
					field = candidate
					break
				}
			}
		}
		if field == nil {
			return "", false
		}
		value, zero := field.ValueOf(ctx, reflect.ValueOf(entity))
		if zero {
			return "", false
		}
		return strings.TrimSpace(fmt.Sprint(value)), true
	}
	scopeType := r.access.ScopeType
	if r.access.Mode == basemetadata.ScopePolymorphic {
		var found bool
		scopeType, found = read(r.access.TypeColumn)
		if !found {
			return baseerrors.New(baseerrors.KindValidation, "scope_type is required", nil)
		}
	}
	scopeID, found := read(r.access.IDColumn)
	if !found {
		return baseerrors.New(baseerrors.KindValidation, "scope_id is required", nil)
	}
	allow, deny := accessGrantIDs(access.Grants, permission, scopeType)
	if deny.tenantWide || containsString(deny.ids, scopeID) {
		return baseerrors.New(baseerrors.KindForbidden, "resource scope is explicitly denied", nil)
	}
	if allow.tenantWide {
		return nil
	}
	if containsString(allow.ids, scopeID) {
		return nil
	}
	return baseerrors.New(baseerrors.KindForbidden, "resource scope is not authorized", nil)
}

type accessGrantSet struct {
	tenantWide bool
	ids        []string
}

func accessGrantIDs(grants []AccessGrant, permission, scopeType string) (allow accessGrantSet, deny accessGrantSet) {
	for _, grant := range grants {
		if !grantMatchesPermission(grant, permission) {
			continue
		}
		target := &allow
		if strings.EqualFold(strings.TrimSpace(grant.Effect), "deny") {
			target = &deny
		}
		if grant.ScopeType == "tenant" && grant.IncludeDescendants {
			target.tenantWide = true
			continue
		}
		if strings.EqualFold(strings.TrimSpace(grant.ScopeType), scopeType) && strings.TrimSpace(grant.ScopeID) != "" {
			target.ids = append(target.ids, strings.TrimSpace(grant.ScopeID))
		}
	}
	return allow, deny
}

func accessGrantScopeTypes(grants []AccessGrant, permission string) []string {
	seen := map[string]struct{}{}
	var result []string
	for _, grant := range grants {
		scopeType := strings.TrimSpace(grant.ScopeType)
		if scopeType == "" || !grantMatchesPermission(grant, permission) {
			continue
		}
		if _, ok := seen[scopeType]; ok {
			continue
		}
		seen[scopeType] = struct{}{}
		result = append(result, scopeType)
	}
	return result
}

func grantMatchesPermission(grant AccessGrant, permission string) bool {
	for _, pattern := range grant.PermissionPatterns {
		if scopeGrantMatches(pattern, permission) {
			return true
		}
	}
	return false
}

// scopeGrantPatterns mirrors the canonical permission grant grammar owned by
// the permissions package (exact <namespace>.<resource>.<action>,
// <namespace>.<resource>.*, or <namespace>.*) without importing it. OSS keeps
// this local copy so tenant/auth-adjacent packages stay out of the
// repository dependency graph; EE owns authoritative grant evaluation.
var (
	scopePermissionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	scopeNamespacePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*\.\*$`)
	scopeResourcePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.\*$`)
)

func normalizeScopeGrant(value string) (string, error) {
	grant := strings.TrimSpace(value)
	if scopePermissionPattern.MatchString(grant) || scopeNamespacePattern.MatchString(grant) || scopeResourcePattern.MatchString(grant) {
		return grant, nil
	}
	return "", fmt.Errorf("permission grant %q must be <namespace>.<resource>.<action>, <namespace>.<resource>.*, or <namespace>.*", value)
}

// scopeGrantMatches reports whether grant authorizes the exact required
// permission. The required value must always use the canonical three-segment
// format.
func scopeGrantMatches(grant, required string) bool {
	grant = strings.TrimSpace(grant)
	required = strings.TrimSpace(required)
	if grant == required {
		return true
	}
	var err error
	grant, err = normalizeScopeGrant(grant)
	if err != nil || !scopePermissionPattern.MatchString(required) {
		return false
	}
	parts := strings.Split(required, ".")
	return grant == parts[0]+".*" || grant == parts[0]+"."+parts[1]+".*"
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
