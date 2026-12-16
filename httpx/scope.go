package httpx

import (
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// scope.go is the OSS tenant/scope seam for starter-base/httpx.
//
// CONTRACT:
//   - This package must not import starter-base/auth, starter-base/tenant,
//     starter-base/permissions, starter-base/provisioningcontract, or
//     starter-base/identity. Those owner packages (and their EE mirrors) stay
//     behind the minimal local types and interfaces below.
//   - Validation semantics here are ports of the owner contracts (canonical
//     lowercase RFC 9562 UUIDv7, canonical permission grants, access-token
//     profile rules). Error strings are preserved so the OSS default path
//     behaves exactly as before.
//   - The real EE-backed enforcement lives in starter-base-ee/httpx, which
//     implements ScopeResolver/TenantGuard with the EE packages and installs
//     itself via its Register hook. OSS binaries never import that tree.

// ---------------------------------------------------------------------------
// UUIDv7 identity primitive (ported from the identity contract).
// ---------------------------------------------------------------------------

// parseUUIDv7 accepts only canonical RFC 9562 UUIDv7 identifiers.
func parseUUIDv7(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse UUID: %w", err)
	}
	if id.Version() != 7 {
		return uuid.Nil, fmt.Errorf("UUID version %d is not allowed; expected version 7", id.Version())
	}
	if id.Variant() != uuid.RFC4122 {
		return uuid.Nil, fmt.Errorf("UUID variant %v is not RFC 4122", id.Variant())
	}
	if id.String() != value {
		return uuid.Nil, fmt.Errorf("UUID must use canonical lowercase representation")
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Tenant identity (ported from the tenant contract).
// ---------------------------------------------------------------------------

type tenantContextKey struct{}

// TenantID is the canonical platform tenant identity: a UUIDv7 value.
// Arbitrary customer slugs and provider tenant references must use separate,
// explicitly named types.
type TenantID struct {
	value uuid.UUID
}

// ParseTenantID accepts only canonical lowercase RFC 9562 UUIDv7 values.
func ParseTenantID(value string) (TenantID, error) {
	parsed, err := parseUUIDv7(strings.TrimSpace(value))
	if err != nil {
		return TenantID{}, fmt.Errorf("parse tenant ID: %w", err)
	}
	return TenantID{value: parsed}, nil
}

// MustParseTenantID parses a tenant identity and panics on failure. It is
// intended for constants and tests; request and event boundaries must use
// ParseTenantID.
func MustParseTenantID(value string) TenantID {
	id, err := ParseTenantID(value)
	if err != nil {
		panic(err)
	}
	return id
}

func (id TenantID) String() string {
	if id.IsZero() {
		return ""
	}
	return id.value.String()
}

// IsZero reports whether the tenant identity is unset.
func (id TenantID) IsZero() bool { return id.value == uuid.Nil }

// WithTenantID stores a tenant ID in context.
func WithTenantID(ctx context.Context, tenantID TenantID) context.Context {
	if tenantID.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, tenantContextKey{}, tenantID)
}

// TenantIDFromContext returns the tenant ID stored in context.
func TenantIDFromContext(ctx context.Context) (TenantID, bool) {
	value := ctx.Value(tenantContextKey{})
	if value == nil {
		return TenantID{}, false
	}
	tenantID, ok := value.(TenantID)
	if !ok || tenantID.IsZero() {
		return TenantID{}, false
	}
	return tenantID, true
}

// ---------------------------------------------------------------------------
// Scope claims (ported from the auth claims contract).
//
// Claims mirrors the JWT payload fields consumed by HTTP policy. It is a
// transport-local view: EE bridges convert owner claims into this shape.
// ---------------------------------------------------------------------------

type claimsContextKey struct{}

// Claims represents the JWT payload fields used across HTTP policy.
type Claims struct {
	jwt.RegisteredClaims
	TenantID                 string             `json:"tenant_id,omitempty"`
	MembershipID             string             `json:"membership_id,omitempty"`
	ApplicationMembershipID  string             `json:"application_membership_id,omitempty"`
	AppID                    string             `json:"app_id,omitempty"`
	RealmID                  string             `json:"realm_id,omitempty"`
	ScopeType                string             `json:"scope_type,omitempty"`
	PartnerID                string             `json:"partner_id,omitempty"`
	ClientID                 string             `json:"client_id,omitempty"`
	Azp                      string             `json:"azp,omitempty"`
	ServiceIdentity          string             `json:"service_identity,omitempty"`
	CallerModule             string             `json:"caller_module,omitempty"`
	ProvisioningRunID        string             `json:"provisioning_run_id,omitempty"`
	CorrelationID            string             `json:"correlation_id,omitempty"`
	Scope                    string             `json:"scope,omitempty"`
	Permissions              []string           `json:"permissions,omitempty"`
	PermissionFormat         string             `json:"permission_format,omitempty"`
	PermissionCatalogVersion string             `json:"permission_catalog_version,omitempty"`
	PermissionBits           string             `json:"permission_bits,omitempty"`
	Roles                    []string           `json:"roles,omitempty"`
	RoleIDs                  []string           `json:"role_ids,omitempty"`
	PlatformAdmin            bool               `json:"platform_admin,omitempty"`
	PartnerAdmin             bool               `json:"partner_admin,omitempty"`
	AuthorizationVersion     int64              `json:"authz_version,omitempty"`
	HierarchyVersion         int64              `json:"hierarchy_version,omitempty"`
	AuthenticationContext    string             `json:"acr,omitempty"`
	AuthenticationMethods    []string           `json:"amr,omitempty"`
	AuthenticationTime       *jwt.NumericDate   `json:"auth_time,omitempty"`
	Confirmation             *ConfirmationClaim `json:"cnf,omitempty"`
	AccessScopes             []AccessScopeClaim `json:"access_scopes,omitempty"`
	Actor                    *ActorClaim        `json:"act,omitempty"`
	// SupportGrantID is present only on a customer-approved delegated support
	// token. Resource servers must validate the referenced grant on every
	// request; the signed claim is a lookup key, not durable authorization.
	SupportGrantID string `json:"support_grant_id,omitempty"`
}

// ConfirmationClaim binds an access token to proof held by its presenter.
type ConfirmationClaim struct {
	JKT     string `json:"jkt,omitempty"`
	X5TS256 string `json:"x5t#S256,omitempty"`
}

// ActorClaim records the workload acting for a delegated subject.
type ActorClaim struct {
	Subject string `json:"sub"`
}

// AccessScopeClaim carries one scope's permission representation.
type AccessScopeClaim struct {
	RoleID             string   `json:"role_id"`
	PermissionPatterns []string `json:"permission_patterns,omitempty"`
	PermissionBits     string   `json:"permission_bits,omitempty"`
	InheritPermissions bool     `json:"inherit_permissions,omitempty"`
	Effect             string   `json:"effect"`
	Type               string   `json:"type"`
	ID                 string   `json:"id"`
	IncludeDescendants bool     `json:"include_descendants,omitempty"`
}

// WithClaims stores claims in context.
func WithClaims(ctx context.Context, claims *Claims) context.Context {
	if claims == nil {
		return ctx
	}
	return context.WithValue(ctx, claimsContextKey{}, claims)
}

// ClaimsFromContext returns claims from context.
func ClaimsFromContext(ctx context.Context) (*Claims, bool) {
	value := ctx.Value(claimsContextKey{})
	if value == nil {
		return nil, false
	}
	claims, ok := value.(*Claims)
	return claims, ok
}

// SubjectFromContext returns the authenticated subject from context.
func SubjectFromContext(ctx context.Context) string {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return ""
	}
	return strings.TrimSpace(claims.Subject)
}

// ClientIDFromContext returns the authenticated client ID from context.
func ClientIDFromContext(ctx context.Context) string {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return ""
	}
	return strings.TrimSpace(claims.ClientID)
}

// AuthorizedPartyFromContext returns the authenticated authorized-party value
// from context.
func AuthorizedPartyFromContext(ctx context.Context) string {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return ""
	}
	return strings.TrimSpace(claims.Azp)
}

// PermissionsFromContext returns a defensive copy of authenticated permissions.
func PermissionsFromContext(ctx context.Context) []string {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims == nil || len(claims.Permissions) == 0 {
		return nil
	}
	return append([]string(nil), claims.Permissions...)
}

// PermissionInList reports whether a required permission exists in a list.
func PermissionInList(granted []string, required string) bool {
	required = strings.TrimSpace(required)
	if required == "" {
		return true
	}
	for _, candidate := range granted {
		if GrantMatches(candidate, required) {
			return true
		}
	}
	return false
}

// PermissionInHeader reports whether a required permission exists in a
// comma-delimited header value.
func PermissionInHeader(raw string, required string) bool {
	required = strings.TrimSpace(required)
	if required == "" {
		return true
	}
	for _, candidate := range strings.Split(raw, ",") {
		if GrantMatches(candidate, required) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Permission grants (ported from the permissions contract).
// ---------------------------------------------------------------------------

// Permission is the stable enum value referenced from route metadata.
type Permission string

// PermissionAction is the stable enum for the operation suffix in a
// permission code.
type PermissionAction string

const (
	// ActionRead authorizes read operations.
	ActionRead PermissionAction = "read"
	// ActionWrite authorizes write operations.
	ActionWrite PermissionAction = "write"
	// ActionDelete authorizes delete operations.
	ActionDelete PermissionAction = "delete"
)

// PermissionDefinition describes one permission enum value owned by a stable
// namespace.
type PermissionDefinition struct {
	Code        Permission
	Namespace   string
	Resource    string
	Action      PermissionAction
	Description string
}

var (
	permissionPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	namespaceGrantPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.\*$`)
	resourceGrantPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.\*$`)
)

// ResourceAction returns a standard namespace.resource.action permission.
func ResourceAction(namespace string, resource string, action PermissionAction, description string) PermissionDefinition {
	namespace = normalizePermissionSegment(namespace)
	resource = normalizePermissionResource(resource)
	action = PermissionAction(normalizePermissionSegment(string(action)))
	return PermissionDefinition{
		Code:        Permission(namespace + "." + resource + "." + string(action)),
		Namespace:   namespace,
		Resource:    resource,
		Action:      action,
		Description: strings.TrimSpace(description),
	}
}

// PermissionCodeSet returns permission definitions keyed by code.
func PermissionCodeSet(defs []PermissionDefinition) map[Permission]PermissionDefinition {
	out := make(map[Permission]PermissionDefinition, len(defs))
	for _, def := range defs {
		out[def.Code] = def
	}
	return out
}

// NormalizeGrant validates and normalizes an exact permission or supported
// wildcard grant. Wildcards are allowed only at namespace or resource scope.
func NormalizeGrant(value string) (string, error) {
	grant := strings.TrimSpace(value)
	if permissionPattern.MatchString(grant) || namespaceGrantPattern.MatchString(grant) || resourceGrantPattern.MatchString(grant) {
		return grant, nil
	}
	return "", fmt.Errorf("permission grant %q must be <namespace>.<resource>.<action>, <namespace>.<resource>.*, or <namespace>.*", value)
}

// GrantMatches reports whether grant authorizes the exact required permission.
// The required value must always use the canonical three-segment format.
func GrantMatches(grant, required string) bool {
	grant = strings.TrimSpace(grant)
	required = strings.TrimSpace(required)
	if grant == required {
		return true
	}
	var err error
	grant, err = NormalizeGrant(grant)
	if err != nil || !permissionPattern.MatchString(required) {
		return false
	}
	parts := strings.Split(required, ".")
	return grant == parts[0]+".*" || grant == parts[0]+"."+parts[1]+".*"
}

func normalizePermissionSegment(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	return strings.ReplaceAll(value, "-", "_")
}

func normalizePermissionResource(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	runes := []rune(value)
	var out strings.Builder
	underscore := false
	for i, current := range runes {
		if current == '_' || current == '-' || current == ' ' || current == '.' {
			if out.Len() > 0 {
				underscore = true
			}
			continue
		}
		if i > 0 && current >= 'A' && current <= 'Z' {
			previous := runes[i-1]
			nextIsLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			previousIsLower := previous >= 'a' && previous <= 'z'
			previousIsDigit := previous >= '0' && previous <= '9'
			if previousIsLower || previousIsDigit || nextIsLower {
				underscore = true
			}
		}
		if underscore && out.Len() > 0 {
			out.WriteByte('_')
		}
		underscore = false
		out.WriteRune(current)
	}
	return strings.Trim(strings.ToLower(out.String()), "_")
}

// ---------------------------------------------------------------------------
// Permission catalog hydration (ported pure subset of the catalog contract).
//
// String-permission tokens hydrate without a resolver. Bitset tokens require
// an explicit PermissionCatalogResolver and fail closed when scope is
// missing; EE installs an HTTP-backed resolver via its Register hook.
// ---------------------------------------------------------------------------

const (
	// PermissionFormatBitset selects bitset-encoded permissions.
	PermissionFormatBitset      = "bitset"
	maxPermissionCatalogEntries = 10_000
	maxPermissionCodeLength     = 200
)

// PermissionCatalog is a validated exact-permission dictionary version.
type PermissionCatalog struct {
	Version     string   `json:"version"`
	Permissions []string `json:"permissions"`
}

// PermissionCatalogResolver resolves a versioned permission catalog.
type PermissionCatalogResolver interface {
	ResolvePermissionCatalog(context.Context, string, string) (PermissionCatalog, error)
}

// canonicalPermissionCatalog validates, deduplicates, and sorts exact
// permissions, returning the canonical list and its digest version.
func canonicalPermissionCatalog(values []string) ([]string, string, error) {
	if len(values) > maxPermissionCatalogEntries {
		return nil, "", fmt.Errorf("permission catalog supports at most %d entries", maxPermissionCatalogEntries)
	}
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		permission := strings.TrimSpace(value)
		if len(permission) > maxPermissionCodeLength {
			return nil, "", fmt.Errorf("permission catalog entry exceeds %d bytes", maxPermissionCodeLength)
		}
		grant, err := NormalizeGrant(permission)
		if err != nil || strings.HasSuffix(grant, ".*") {
			return nil, "", fmt.Errorf("permission catalog entry %q must be exact namespace.resource.action", value)
		}
		set[grant] = struct{}{}
	}
	canonical := make([]string, 0, len(set))
	for permission := range set {
		canonical = append(canonical, permission)
	}
	sort.Strings(canonical)
	payload, err := json.Marshal(canonical)
	if err != nil {
		return nil, "", fmt.Errorf("marshal permission catalog: %w", err)
	}
	sum := sha256.Sum256(payload)
	return canonical, fmt.Sprintf("%x", sum), nil
}

func decodePermissionBits(encoded string, catalog []string) ([]string, error) {
	bits, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode permission bits: %w", err)
	}
	wantBytes := (len(catalog) + 7) / 8
	if len(bits) != wantBytes {
		return nil, fmt.Errorf("permission bitset length is %d, want %d", len(bits), wantBytes)
	}
	if len(catalog)%8 != 0 && len(bits) > 0 {
		validMask := byte((1 << uint(len(catalog)%8)) - 1)
		if bits[len(bits)-1]&^validMask != 0 {
			return nil, fmt.Errorf("permission bitset contains unknown catalog indexes")
		}
	}
	granted := make([]string, 0)
	for index, permission := range catalog {
		if bits[index/8]&(1<<uint(index%8)) != 0 {
			granted = append(granted, permission)
		}
	}
	return granted, nil
}

// hydratePermissionClaims validates permission representations and expands
// bitsets through the provided resolver. It fails closed when a catalog is
// required but no resolver, issuer, or version is available.
func hydratePermissionClaims(ctx context.Context, claims *Claims, resolver PermissionCatalogResolver) error {
	if claims == nil {
		return nil
	}
	permissionFormat := strings.TrimSpace(claims.PermissionFormat)
	if permissionFormat != "" && permissionFormat != PermissionFormatBitset {
		return fmt.Errorf("unsupported permission format %q", claims.PermissionFormat)
	}
	needsCatalog := permissionFormat == PermissionFormatBitset
	for _, scope := range claims.AccessScopes {
		if strings.TrimSpace(scope.PermissionBits) != "" {
			needsCatalog = true
			break
		}
	}

	var canonical []string
	if needsCatalog {
		if resolver == nil || strings.TrimSpace(claims.Issuer) == "" || strings.TrimSpace(claims.PermissionCatalogVersion) == "" {
			return fmt.Errorf("bitset permission catalog resolver, issuer, and version are required")
		}
		catalog, err := resolver.ResolvePermissionCatalog(ctx, claims.Issuer, claims.PermissionCatalogVersion)
		if err != nil {
			return err
		}
		var version string
		canonical, version, err = canonicalPermissionCatalog(catalog.Permissions)
		if err != nil {
			return err
		}
		if catalog.Version != claims.PermissionCatalogVersion || version != claims.PermissionCatalogVersion {
			return fmt.Errorf("permission catalog version mismatch")
		}
	}
	if permissionFormat == PermissionFormatBitset {
		granted, err := decodePermissionBits(claims.PermissionBits, canonical)
		if err != nil {
			return err
		}
		claims.Permissions = granted
	}

	for index := range claims.AccessScopes {
		scope := &claims.AccessScopes[index]
		representations := 0
		if len(scope.PermissionPatterns) > 0 {
			representations++
		}
		if strings.TrimSpace(scope.PermissionBits) != "" {
			representations++
		}
		if scope.InheritPermissions {
			representations++
		}
		if representations != 1 {
			return fmt.Errorf("access scope %d must contain exactly one permission representation", index)
		}
		switch {
		case scope.InheritPermissions:
			if len(claims.Permissions) == 0 {
				return fmt.Errorf("access scope %d cannot inherit empty token permissions", index)
			}
			scope.PermissionPatterns = append([]string(nil), claims.Permissions...)
			scope.InheritPermissions = false
		case strings.TrimSpace(scope.PermissionBits) != "":
			granted, err := decodePermissionBits(scope.PermissionBits, canonical)
			if err != nil {
				return fmt.Errorf("decode access scope %d permission bits: %w", index, err)
			}
			if len(granted) == 0 {
				return fmt.Errorf("access scope %d permission bits are empty", index)
			}
			scope.PermissionPatterns = granted
			scope.PermissionBits = ""
		default:
			for _, pattern := range scope.PermissionPatterns {
				if _, err := NormalizeGrant(pattern); err != nil {
					return fmt.Errorf("access scope %d contains invalid permission pattern: %w", index, err)
				}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Access-token profile validation (ported from the auth token contract).
// ---------------------------------------------------------------------------

const (
	scopeTypeApp             = "app"
	scopeTypeTenant          = "tenant"
	scopeTypePartner         = "partner"
	scopeTypeDelegated       = "delegated_partner"
	scopeTypePlatform        = "platform"
	scopeTypeService         = "service"
	scopeTypeDelegatedTenant = "delegated_tenant"
	scopeTypeProvisioning    = "provisioning"
	scopeTypeEmergency       = "emergency"
)

// validateAccessTokenProfile validates claim combinations that define the
// authorization boundary. It does not perform signature, issuer, audience,
// time, permission, or online grant validation; those remain separate gates.
func validateAccessTokenProfile(claims *Claims) error {
	if claims == nil {
		return fmt.Errorf("missing access-token claims")
	}
	scopeType := strings.ToLower(strings.TrimSpace(claims.ScopeType))
	if scopeType == "" {
		return fmt.Errorf("missing scope_type")
	}
	require := func(name, value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s context requires %s", scopeType, name)
		}
		return nil
	}
	forbid := func(name, value string) error {
		if strings.TrimSpace(value) != "" {
			return fmt.Errorf("%s context forbids %s", scopeType, name)
		}
		return nil
	}

	if err := require("subject", claims.Subject); err != nil {
		return err
	}
	if err := require("client_id", claims.ClientID); err != nil {
		return err
	}
	if claims.Azp != "" && strings.TrimSpace(claims.Azp) != strings.TrimSpace(claims.ClientID) {
		return fmt.Errorf("azp must equal client_id")
	}
	if claims.Confirmation != nil && claims.Confirmation.JKT != "" && claims.Confirmation.X5TS256 != "" {
		return fmt.Errorf("cnf must contain exactly one sender constraint")
	}

	switch scopeType {
	case scopeTypeApp:
		for _, item := range []struct{ name, value string }{{"realm_id", claims.RealmID}, {"app_id", claims.AppID}, {"application_membership_id", claims.ApplicationMembershipID}} {
			if err := require(item.name, item.value); err != nil {
				return err
			}
		}
		for _, item := range []struct{ name, value string }{{"tenant_id", claims.TenantID}, {"membership_id", claims.MembershipID}} {
			if err := forbid(item.name, item.value); err != nil {
				return err
			}
		}
	case scopeTypeTenant:
		for _, item := range []struct{ name, value string }{{"realm_id", claims.RealmID}, {"app_id", claims.AppID}, {"tenant_id", claims.TenantID}, {"membership_id", claims.MembershipID}} {
			if err := require(item.name, item.value); err != nil {
				return err
			}
		}
		if err := forbid("application_membership_id", claims.ApplicationMembershipID); err != nil {
			return err
		}
	case scopeTypePartner:
		for _, item := range []struct{ name, value string }{{"realm_id", claims.RealmID}, {"app_id", claims.AppID}, {"partner_id", claims.PartnerID}} {
			if err := require(item.name, item.value); err != nil {
				return err
			}
		}
		if err := forbid("tenant_id", claims.TenantID); err != nil {
			return err
		}
	case scopeTypeDelegated:
		if err := require("partner_id", claims.PartnerID); err != nil {
			return err
		}
		if claims.Actor == nil || strings.TrimSpace(claims.Actor.Subject) == "" || strings.TrimSpace(claims.SupportGrantID) == "" {
			return fmt.Errorf("delegated_partner context requires actor and grant")
		}
	case scopeTypeDelegatedTenant:
		for _, item := range []struct{ name, value string }{{"tenant_id", claims.TenantID}, {"membership_id", claims.MembershipID}, {"realm_id", claims.RealmID}, {"app_id", claims.AppID}} {
			if err := require(item.name, item.value); err != nil {
				return err
			}
		}
		if claims.Actor == nil || strings.TrimSpace(claims.Actor.Subject) == "" || strings.TrimSpace(claims.SupportGrantID) == "" {
			return fmt.Errorf("delegated_tenant context requires actor and grant")
		}
	case scopeTypeService:
		if err := require("service_identity", claims.ServiceIdentity); err != nil {
			return err
		}
	case scopeTypeProvisioning:
		for _, item := range []struct{ name, value string }{{"service_identity", claims.ServiceIdentity}, {"provisioning_run_id", claims.ProvisioningRunID}, {"tenant_id", claims.TenantID}} {
			if err := require(item.name, item.value); err != nil {
				return err
			}
		}
	case scopeTypeEmergency:
		if claims.Actor == nil || strings.TrimSpace(claims.Actor.Subject) == "" || strings.TrimSpace(claims.SupportGrantID) == "" {
			return fmt.Errorf("emergency context requires actor and grant")
		}
	case scopeTypePlatform:
		// Platform authority is intentionally not a tenant context.
		if err := forbid("tenant_id", claims.TenantID); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported scope_type %q", scopeType)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Provisioning workload contract values.
//
// The canonical values are owned by the provisioning contract (EE mirror).
// They are repeated here so OSS policy compiles without that import.
// ---------------------------------------------------------------------------

const (
	defaultProvisioningServiceIdentity = "auth-tenant-provisioner"
	defaultProvisioningCallerModule    = "auth"
)

// ---------------------------------------------------------------------------
// Enforcement seams.
// ---------------------------------------------------------------------------

// ScopeResolver verifies request scope (claims hydration and access-token
// profile rules) for HTTP handlers. The OSS default preserves local behavior
// and fails closed where catalog scope is missing; EE installs its
// owner-backed implementation via its Register hook before serving.
type ScopeResolver interface {
	HydrateClaims(ctx context.Context, claims *Claims, resolver PermissionCatalogResolver) error
	ValidateAccessTokenProfile(claims *Claims) error
}

// TenantGuard enforces tenant boundaries for HTTP handlers. It extends the
// module-owned access port with tenant assignment so EE can substitute its
// owner-backed enforcement via its Register hook before serving.
type TenantGuard interface {
	TenantAccessGuard
	AssignTenantID(entity any, tenantID TenantID) error
}

type ossScopeResolver struct{}

func (ossScopeResolver) HydrateClaims(ctx context.Context, claims *Claims, resolver PermissionCatalogResolver) error {
	return hydratePermissionClaims(ctx, claims, resolver)
}

func (ossScopeResolver) ValidateAccessTokenProfile(claims *Claims) error {
	return validateAccessTokenProfile(claims)
}

type ossTenantGuard struct{}

func (ossTenantGuard) EnsureTenantMember(_ context.Context, _, _ string) error {
	return fmt.Errorf("tenant membership guard is not configured")
}

func (ossTenantGuard) ResolveTenantForRecord(_ context.Context, _, _, _ string) (string, error) {
	return "", fmt.Errorf("tenant record guard is not configured")
}

func (ossTenantGuard) AssignTenantID(entity any, tenantID TenantID) error {
	return assignTenantID(entity, tenantID)
}

// assignTenantID writes a validated canonical tenant identity onto a domain
// entity. Fields implementing encoding.TextUnmarshaler (including canonical
// tenant ID types) are preferred; string fields remain supported only as a
// strict compatibility boundary for legacy persistence models.
func assignTenantID(entity any, tenantID TenantID) error {
	if tenantID.IsZero() {
		return fmt.Errorf("tenant ID is required")
	}
	value, err := tenantLifecycleStruct(entity)
	if err != nil {
		return err
	}
	field := value.FieldByName("TenantID")
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("lifecycle entity must expose settable TenantID")
	}
	if field.CanAddr() {
		if unmarshaler, ok := field.Addr().Interface().(encoding.TextUnmarshaler); ok {
			if err := unmarshaler.UnmarshalText([]byte(tenantID.String())); err != nil {
				return fmt.Errorf("tenant identity could not be assigned: %w", err)
			}
			return nil
		}
	}
	if field.Kind() == reflect.String {
		field.SetString(tenantID.String())
		return nil
	}
	return fmt.Errorf("lifecycle entity TenantID must be tenant.ID or legacy string")
}

func tenantLifecycleStruct(entity any) (reflect.Value, error) {
	if entity == nil {
		return reflect.Value{}, fmt.Errorf("lifecycle entity is required")
	}
	value := reflect.ValueOf(entity)
	if value.Kind() != reflect.Ptr || value.IsNil() {
		return reflect.Value{}, fmt.Errorf("lifecycle entity must be a non-nil pointer")
	}
	value = value.Elem()
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("lifecycle entity must be a struct pointer")
	}
	return value, nil
}

// DefaultScopeResolver verifies request scope for HTTP handlers.
var DefaultScopeResolver ScopeResolver = ossScopeResolver{}

// DefaultTenantGuard enforces tenant boundaries for HTTP handlers.
var DefaultTenantGuard TenantGuard = ossTenantGuard{}
