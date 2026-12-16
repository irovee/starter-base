package httpx

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/irovee/starter-base/serviceclient"
)

const testProvisioningRunID = "019f21a9-90c3-7eb5-9fb4-e5274ee25c41"

func TestRequireProvisioningMachineClaims(t *testing.T) {
	tenantID := MustParseTenantID("019f21a9-90c3-7eb5-9fb4-e5274ee25c3f")
	valid := Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "service:" + defaultProvisioningServiceIdentity, Audience: jwt.ClaimStrings{"masterdata-api"}},
		TenantID:         tenantID.String(), ScopeType: "service", ClientID: "physical-client", Azp: "physical-client",
		ServiceIdentity: defaultProvisioningServiceIdentity, CallerModule: defaultProvisioningCallerModule,
		ProvisioningRunID: testProvisioningRunID, Scope: "masterdata.tenant_provisioning.execute",
		Permissions: []string{"masterdata.tenant_provisioning.execute"},
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Claims, *gin.Context)
		ok     bool
	}{
		{name: "valid", ok: true},
		{name: "cross tenant", mutate: func(claims *Claims, _ *gin.Context) {
			claims.TenantID = "019f21a9-90c3-7eb5-9fb4-e5274ee25c40"
		}},
		{name: "legacy identity", mutate: func(claims *Claims, _ *gin.Context) { claims.ServiceIdentity = "auth-onboarding" }},
		{name: "wildcard", mutate: func(claims *Claims, _ *gin.Context) {
			claims.Permissions = append(claims.Permissions, "masterdata.*")
		}},
		{name: "run mismatch", mutate: func(_ *Claims, c *gin.Context) {
			c.Request.Header.Set(serviceclient.HeaderCorrelationID, "019f21a9-90c3-7eb5-9fb4-e5274ee25c42")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := valid
			claims.Permissions = append([]string(nil), valid.Permissions...)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest("POST", "/", nil)
			c.Request.Header.Set(serviceclient.HeaderCorrelationID, testProvisioningRunID)
			if tc.mutate != nil {
				tc.mutate(&claims, c)
			}
			c.Request = c.Request.WithContext(mirrorTenantID(mirrorLocalClaims(c.Request.Context(), &claims), tenantID.String()))
			_, _, got := RequireProvisioningMachineClaims(c, "masterdata-api", "masterdata.tenant_provisioning.execute")
			if got != tc.ok {
				t.Fatalf("ok=%v status=%d body=%s", got, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestRequireProvisioningMachineClaimsFromUsesExactIdentityAllowlist(t *testing.T) {
	tenantID := MustParseTenantID("019f21a9-90c3-7eb5-9fb4-e5274ee25c3f")
	claims := Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "service:billing-partner-customer-provisioner", Audience: jwt.ClaimStrings{"notification-api"}}, TenantID: tenantID.String(), ScopeType: "service", ClientID: "client", Azp: "client", ServiceIdentity: "billing-partner-customer-provisioner", CallerModule: "billing", ProvisioningRunID: testProvisioningRunID, Scope: "notification.tenant_provisioning.execute", Permissions: []string{"notification.tenant_provisioning.execute"}}
	request := func(allowed []ProvisioningMachineIdentity) bool {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("POST", "/", nil)
		c.Request.Header.Set(serviceclient.HeaderCorrelationID, testProvisioningRunID)
		c.Request = c.Request.WithContext(mirrorTenantID(mirrorLocalClaims(c.Request.Context(), &claims), tenantID.String()))
		_, _, ok := RequireProvisioningMachineClaimsFrom(c, "notification-api", "notification.tenant_provisioning.execute", allowed)
		return ok
	}
	if !request([]ProvisioningMachineIdentity{{ServiceIdentity: claims.ServiceIdentity, CallerModule: claims.CallerModule}}) {
		t.Fatal("exact governed identity was rejected")
	}
	if request([]ProvisioningMachineIdentity{{ServiceIdentity: "*", CallerModule: claims.CallerModule}}) {
		t.Fatal("wildcard provisioning identity was accepted")
	}
}
