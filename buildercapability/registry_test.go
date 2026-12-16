package buildercapability

import (
	"strings"
	"testing"
)

func validManifest(key string) Manifest {
	return Manifest{
		Key: key, Version: "1.0.0", DisplayName: key, Exportable: true,
		Resources:   []Resource{{Key: key + ".record", Table: strings.ReplaceAll(key, ".", "_") + "_records"}},
		Routes:      []Route{{Key: key + ".home", Path: "/", Surface: key, Template: key + "Home"}},
		Permissions: []Permission{{Key: strings.Split(key, ".")[0] + ".record.read"}},
		Export:      &PortableProjection{Version: "1.0.0", BackendProfile: "go_postgres_v1", WebProfile: "nextjs_v1"},
	}
}

func TestValidateManifestRequiresPortableProjection(t *testing.T) {
	manifest := validManifest("shopping.catalog")
	manifest.Export = nil
	if err := ValidateManifest(manifest); err == nil || !strings.Contains(err.Error(), "portable projection") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateManifestAcceptsFlutterMobileProfile(t *testing.T) {
	manifest := Manifest{
		Key: "crm.accounts", Version: "1.0.0", DisplayName: "Accounts", Exportable: true,
		Permissions: []Permission{{Key: "crm.account.read"}},
		Workflows:   []Workflow{{Key: "crm.account.review", Version: "1.0.0"}},
		Export: &PortableProjection{
			Version: "1.0.0", BackendProfile: "go_postgres_v1", WebProfile: "nextjs_v1",
			MobileProfile: &MobileProfile{
				Profile: "flutter_v1", MinimumRuntime: "1.0.0",
				Screens:     []MobileScreen{{Key: "accounts", Route: "/accounts", Template: "resource_list", Permission: "crm.account.read", OfflinePolicy: "cached_read"}},
				Workflows:   []string{"crm.account.review"},
				APIBindings: []MobileAPIBinding{{Key: "accounts.list", Method: "GET", Path: "/v1/accounts", Permission: "crm.account.read"}},
				DeepLinks:   []MobileDeepLink{{Pattern: "/accounts/:id", Route: "/accounts"}},
			},
		},
	}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("ValidateManifest() error = %v", err)
	}
}

func TestValidateManifestAcceptsFlutterV2MobileProfile(t *testing.T) {
	manifest := validManifest("crm.accounts")
	manifest.Permissions = []Permission{{Key: "crm.account.read"}}
	manifest.Export.MobileProfile = &MobileProfile{
		Profile: "flutter_v2", MinimumRuntime: "2.0.0",
		Screens: []MobileScreen{{Key: "accounts", Route: "/accounts", Template: "resource_list", Permission: "crm.account.read", OfflinePolicy: "cached_read"}},
	}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("ValidateManifest() error = %v", err)
	}
}

func TestValidateManifestRejectsUndeclaredMobilePermission(t *testing.T) {
	manifest := Manifest{
		Key: "crm.accounts", Version: "1.0.0", DisplayName: "Accounts", Exportable: true,
		Export: &PortableProjection{
			Version: "1.0.0", BackendProfile: "go_postgres_v1", WebProfile: "nextjs_v1",
			MobileProfile: &MobileProfile{Profile: "flutter_v1", MinimumRuntime: "1.0.0", Screens: []MobileScreen{{Key: "accounts", Route: "/accounts", Template: "resource_list", Permission: "crm.account.read"}}},
		},
	}
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("ValidateManifest() expected undeclared permission error")
	}
}

func TestValidateManifestAcceptsExactResourceOperationContracts(t *testing.T) {
	manifest := validManifest("crm.accounts")
	manifest.Resources[0].OperationContracts = []ResourceOperation{{
		Operation: "create", Method: "POST", Path: "/v1/accounts", Permission: "crm.record.read",
		RequestSchemaDigest: strings.Repeat("a", 64), ResponseSchemaDigest: strings.Repeat("b", 64), IdempotencyRequired: true, Exportable: true,
	}}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("ValidateManifest() error = %v", err)
	}
}

func TestValidateManifestRejectsUnsafeResourceOperationContract(t *testing.T) {
	manifest := validManifest("crm.accounts")
	manifest.Resources[0].OperationContracts = []ResourceOperation{{Operation: "list", Method: "GET", Path: "/v1/../secrets"}}
	if err := ValidateManifest(manifest); err == nil || !strings.Contains(err.Error(), "invalid path") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateManifestRejectsUndeclaredResourceOperationPermission(t *testing.T) {
	manifest := validManifest("crm.accounts")
	manifest.Resources[0].OperationContracts = []ResourceOperation{{Operation: "list", Method: "GET", Path: "/v1/accounts", Permission: "crm.account.admin"}}
	if err := ValidateManifest(manifest); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("error = %v", err)
	}
}

func TestRegistryResolvesDependencies(t *testing.T) {
	registry := NewRegistry()
	catalog := validManifest("shopping.catalog")
	cart := validManifest("shopping.cart")
	cart.Dependencies = []Dependency{{Key: catalog.Key, Version: catalog.Version}}
	if err := registry.Register(catalog); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(cart); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Resolve([]Selection{{Key: cart.Key, Version: cart.Version}}, true); err == nil {
		t.Fatal("missing dependency accepted")
	}
	resolved, err := registry.Resolve([]Selection{{Key: cart.Key, Version: cart.Version}, {Key: catalog.Key, Version: catalog.Version}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Capabilities) != 2 || !resolved.Exportable {
		t.Fatalf("resolved = %#v", resolved)
	}
}

func TestRegistryLookupRequiresExactVersion(t *testing.T) {
	registry := NewRegistry()
	manifest := validManifest("shopping.catalog")
	if err := registry.Register(manifest); err != nil {
		t.Fatal(err)
	}
	if got, ok := registry.Lookup(manifest.Key, manifest.Version); !ok || got.Key != manifest.Key {
		t.Fatalf("Lookup() = %#v, %v", got, ok)
	}
	if _, ok := registry.Lookup(manifest.Key, "2.0.0"); ok {
		t.Fatal("Lookup accepted an unregistered version")
	}
}

func TestRegistryRejectsRouteCollisionAndHostedOnlyExport(t *testing.T) {
	registry := NewRegistry()
	first := validManifest("shopping.catalog")
	second := validManifest("shopping.cart")
	second.Routes[0].Surface = first.Routes[0].Surface
	if err := registry.Register(first); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(second); err != nil {
		t.Fatal(err)
	}
	_, err := registry.Resolve([]Selection{{Key: first.Key, Version: first.Version}, {Key: second.Key, Version: second.Version}}, false)
	if err == nil || !strings.Contains(err.Error(), "collide on route") {
		t.Fatalf("error = %v", err)
	}

	hosted := validManifest("payment.hosted")
	hosted.Exportable, hosted.Export = false, nil
	if err := registry.Register(hosted); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Resolve([]Selection{{Key: hosted.Key, Version: hosted.Version}}, true); err == nil || !strings.Contains(err.Error(), "not exportable") {
		t.Fatalf("error = %v", err)
	}
}
