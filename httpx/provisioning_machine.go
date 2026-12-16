package httpx

import (
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/serviceclient"
)

// RequireProvisioningMachineClaims enforces the shared tenant-provisioning
// workload contract without allowing a header tenant to replace or override the
// signed target tenant.
//
// The accepted workload identity is the canonical provisioning contract
// (mirrored in starter-base-ee/provisioningcontract); see scope.go.
func RequireProvisioningMachineClaims(c *gin.Context, audience, permission string) (*Claims, TenantID, bool) {
	return RequireProvisioningMachineClaimsFrom(c, audience, permission, []ProvisioningMachineIdentity{{ServiceIdentity: defaultProvisioningServiceIdentity, CallerModule: defaultProvisioningCallerModule}})
}

// ProvisioningMachineIdentity is one exact workload identity accepted by a
// provisioning endpoint. Callers must provide a closed allowlist; wildcards
// and empty identity components are never accepted.
type ProvisioningMachineIdentity struct {
	ServiceIdentity string
	CallerModule    string
}

// RequireProvisioningMachineClaimsFrom applies the standard provisioning
// boundary while allowing an endpoint to name more than one governed issuer.
func RequireProvisioningMachineClaimsFrom(c *gin.Context, audience, permission string, allowed []ProvisioningMachineIdentity) (*Claims, TenantID, bool) {
	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return nil, TenantID{}, false
	}
	tenantID, hasTenant := TenantIDFromContext(c.Request.Context())
	claimTenant, err := ParseTenantID(strings.TrimSpace(claims.TenantID))
	if err != nil || !hasTenant || tenantID.IsZero() || claimTenant != tenantID {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindUnauthorized, "provisioning.tenant_mismatch", "signed tenant must match X-Tenant-ID", err), nil)
		return nil, TenantID{}, false
	}
	runID := strings.TrimSpace(claims.ProvisioningRunID)
	correlationID := strings.TrimSpace(c.GetHeader(serviceclient.HeaderCorrelationID))
	if _, err := parseUUIDv7(runID); err != nil || correlationID != runID {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "provisioning.run_mismatch", "signed provisioning run must match X-Correlation-ID", err), nil)
		return nil, TenantID{}, false
	}
	identityAllowed := false
	for _, identity := range allowed {
		serviceIdentity, callerModule := strings.TrimSpace(identity.ServiceIdentity), strings.TrimSpace(identity.CallerModule)
		if serviceIdentity != "" && callerModule != "" && !strings.Contains(serviceIdentity, "*") && !strings.Contains(callerModule, "*") &&
			strings.TrimSpace(claims.ServiceIdentity) == serviceIdentity && strings.TrimSpace(claims.CallerModule) == callerModule {
			identityAllowed = true
			break
		}
	}
	if !strings.EqualFold(strings.TrimSpace(claims.ScopeType), "service") || !identityAllowed ||
		strings.TrimSpace(claims.ClientID) == "" || strings.TrimSpace(claims.Azp) == "" {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "provisioning.service_identity_required", "trusted provisioning service identity is required", nil), nil)
		return nil, TenantID{}, false
	}
	if len(claims.Audience) != 1 || strings.TrimSpace(claims.Audience[0]) != strings.TrimSpace(audience) {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindUnauthorized, "provisioning.audience_mismatch", "exact provisioning audience is required", nil), nil)
		return nil, TenantID{}, false
	}
	permissionFound := false
	for _, granted := range claims.Permissions {
		granted = strings.TrimSpace(granted)
		if strings.Contains(granted, "*") {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "provisioning.wildcard_forbidden", "wildcard provisioning permissions are forbidden", nil), nil)
			return nil, TenantID{}, false
		}
		permissionFound = permissionFound || granted == permission
	}
	for _, granted := range strings.Fields(claims.Scope) {
		if strings.Contains(granted, "*") {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "provisioning.wildcard_forbidden", "wildcard provisioning scopes are forbidden", nil), nil)
			return nil, TenantID{}, false
		}
	}
	if !permissionFound {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "provisioning.permission_required", "exact provisioning permission is required", nil), nil)
		return nil, TenantID{}, false
	}
	return claims, tenantID, true
}

func ProvisioningRunMatchesClaims(claims *Claims, runID string) bool {
	return claims != nil && strings.TrimSpace(runID) != "" && strings.TrimSpace(runID) == strings.TrimSpace(claims.ProvisioningRunID)
}
