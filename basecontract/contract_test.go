package basecontract

import (
	"io/fs"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
)

func TestModuleContractAcceptsValidModule(t *testing.T) {
	TestModuleContract(t, contractModule{
		name:       "contract",
		resources:  []basemetadata.ResourceDefinition{contractResource()},
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
}

func TestModuleContractAcceptsCustomModuleWithoutResources(t *testing.T) {
	TestModuleContract(t, contractModule{
		name:       "custom",
		migrations: fstest.MapFS{"000001_custom.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
}

func TestModuleContractAcceptsOperationalDescriptor(t *testing.T) {
	module := operationalContractModule{
		contractModule: contractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_contract.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		descriptor: moduleops.Descriptor{Module: "contract", Capabilities: []moduleops.Capability{moduleops.CapabilityEvents}},
	}
	if err := ValidateModuleContract(module); err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
}

func TestModuleContractRejectsInvalidOperationalDescriptor(t *testing.T) {
	module := operationalContractModule{
		contractModule: contractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_contract.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		descriptor: moduleops.Descriptor{Module: "other"},
	}
	if err := ValidateModuleContract(module); err == nil {
		t.Fatal("expected operational descriptor validation failure")
	}
}

func TestRequiredOperationalDescriptorRejectsModuleWithoutProvider(t *testing.T) {
	module := contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_contract.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}
	if err := ValidateRequiredOperationalDescriptorContract(module); err == nil {
		t.Fatal("expected missing operational descriptor provider failure")
	}
}

func TestAppHTTPContractUsesBaseHealthFallback(t *testing.T) {
	TestAppHTTPContract(t, contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
}

func TestRegisteredHTTPHandlerUsesModuleRegistration(t *testing.T) {
	handler := RegisteredHTTPHandler(t, contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
	if handler == nil {
		t.Fatal("registered HTTP handler is nil")
	}
}

func TestStandardModuleContractsRunsCommonSuite(t *testing.T) {
	var routeValidated bool
	var repositoryValidated bool
	TestStandardModuleContracts(t, StandardModuleContract{
		Module: contractModule{
			name:       "contract",
			resources:  []basemetadata.ResourceDefinition{contractResource()},
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		SwaggerArtifactPath: "docs/swagger.json",
		SwaggerArtifact:     `{"paths":{}}`,
		RouteSetNames:       []string{"contract-routes"},
		RouteValidators: []ContractValidator{
			func(testing.TB) {
				routeValidated = true
			},
		},
		RepositoryValidators: []RepositorySpecValidator{
			func() error {
				repositoryValidated = true
				return nil
			},
		},
	})
	if !routeValidated {
		t.Fatalf("route validator was not called")
	}
	if !repositoryValidated {
		t.Fatalf("repository validator was not called")
	}
}

func TestStandardMetadataModuleContractWithDocsSwagger(t *testing.T) {
	cfg := StandardMetadataModuleContractWithDocsSwagger(
		contractModule{
			name:       "contract",
			resources:  []basemetadata.ResourceDefinition{contractResource()},
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
		WithSwaggerArtifact(`{"paths":{}}`),
		WithRepositoryValidators(func() error { return nil }),
	)
	if cfg.Module == nil || cfg.SwaggerArtifactPath != "docs/swagger.json" || cfg.SwaggerArtifact == nil {
		t.Fatalf("unexpected standard metadata module contract: %#v", cfg)
	}
	if len(cfg.RouteContract.RouteSetNames) != 2 || len(cfg.RepositoryValidators) != 1 {
		t.Fatalf("unexpected route/repository contract shape: %#v", cfg)
	}
}

func TestStandardRuntimeModuleContractWithDocsSwagger(t *testing.T) {
	cfg := StandardRuntimeModuleContractWithDocsSwagger(
		contractModule{
			name:       "contract",
			resources:  []basemetadata.ResourceDefinition{contractResource()},
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		"runtime",
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
		WithHTTPHandler(http.NewServeMux()),
	)
	if cfg.HTTPHandler == nil {
		t.Fatalf("expected HTTP handler to be recorded")
	}
	if got := cfg.RouteContract.RouteSetNames; len(got) != 2 || got[0] != "runtime" || got[1] != "swagger-route-metadata" {
		t.Fatalf("unexpected route contract set names: %#v", got)
	}
}

func TestWithRegisteredHTTPHandler(t *testing.T) {
	cfg := StandardResourceModuleContract(contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, WithRegisteredHTTPHandler(t, contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}))
	if cfg.HTTPHandler == nil {
		t.Fatal("expected registered HTTP handler to be recorded")
	}
}

func TestWithGeneratedModuleContracts(t *testing.T) {
	cfg := StandardResourceModuleContract(contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, WithGeneratedModuleContracts(`{"paths":{}}`, func() error { return nil }))
	if cfg.SwaggerArtifactPath != "docs/swagger.json" || cfg.SwaggerArtifact == nil {
		t.Fatalf("expected generated swagger artifact to be recorded: %#v", cfg)
	}
	if len(cfg.RepositoryValidators) != 1 {
		t.Fatalf("expected generated repository validators to be recorded: %#v", cfg)
	}
}

func TestWithGeneratedRegisteredHTTPModuleContracts(t *testing.T) {
	module := runtimeContractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}
	cfg := StandardResourceModuleContract(module, WithGeneratedRegisteredHTTPModuleContracts(t, module, `{"paths":{}}`, func() error { return nil }))
	if cfg.HTTPHandler == nil || cfg.SwaggerArtifact == nil || len(cfg.RepositoryValidators) != 1 {
		t.Fatalf("expected generated registered HTTP module contracts to be recorded: %#v", cfg)
	}
}

func TestWithPermissionAndErrorCodeCatalogs(t *testing.T) {
	permissionCatalog := contractPermissionCatalog("contract", "document")
	errorCatalog := []baseerrors.CodeDefinition{{
		Code:        "contract.invalid_state",
		Category:    "contract",
		Description: "contract state does not allow the requested action",
	}}
	cfg := StandardResourceModuleContract(contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, WithPermissionCatalog(permissionCatalog), WithErrorCodeCatalog(errorCatalog))
	if len(cfg.PermissionCatalog) != len(permissionCatalog) {
		t.Fatalf("permission catalog was not recorded: %#v", cfg.PermissionCatalog)
	}
	if len(cfg.ErrorCodeCatalog) != len(errorCatalog) {
		t.Fatalf("error code catalog was not recorded: %#v", cfg.ErrorCodeCatalog)
	}
	TestStandardModuleContracts(t, cfg)
}

func TestStandardMetadataModuleContractsWithDocsSwaggerRunsSuite(t *testing.T) {
	TestStandardMetadataModuleContractsWithDocsSwagger(t,
		metadataContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		contractSwaggerRoutes,
		WithSwaggerArtifact(`{"paths":{}}`),
	)
}

func TestStandardResourceModuleContractsRunsSuite(t *testing.T) {
	TestStandardResourceModuleContracts(t, contractModule{
		name:       "contract",
		resources:  []basemetadata.ResourceDefinition{contractResource()},
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, WithSwaggerArtifact(`{"paths":{}}`))
}

func TestGeneratedResourceModuleContractsRunsSuite(t *testing.T) {
	TestGeneratedResourceModuleContracts(t, contractModule{
		name:       "contract",
		resources:  []basemetadata.ResourceDefinition{contractResource()},
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, `{"paths":{}}`, func() error { return nil })
}

func TestStandardPublishedRouteContractWithDocsSwagger(t *testing.T) {
	contract := StandardPublishedRouteContractWithDocsSwagger(t,
		metadataContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		contractSwaggerRoutes,
	)
	if got := contract.RouteSetNames; len(got) != 2 || got[0] != "route-metadata" || got[1] != "swagger-route-metadata" {
		t.Fatalf("unexpected inferred published route contract set names: %#v", got)
	}
}

func TestStandardPublishedModuleContractsWithDocsSwaggerRunsSuite(t *testing.T) {
	TestStandardPublishedModuleContractsWithDocsSwagger(t,
		metadataContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		contractSwaggerRoutes,
		WithSwaggerArtifact(`{"paths":{}}`),
	)
}

func TestStandardPublishedModuleContractsRunsRuntimeSuite(t *testing.T) {
	TestStandardPublishedModuleContracts(t,
		runtimeContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		WithRegisteredHTTPHandler(t, runtimeContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		}),
	)
}

func TestGeneratedPublishedModuleContractsWithDocsSwaggerRunsSuite(t *testing.T) {
	TestGeneratedPublishedModuleContractsWithDocsSwagger(t,
		metadataContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		contractSwaggerRoutes,
		`{"paths":{}}`,
		func() error { return nil },
	)
}

func TestGeneratedPublishedRegisteredHTTPModuleContractsRunsSuite(t *testing.T) {
	TestGeneratedPublishedRegisteredHTTPModuleContracts(t,
		runtimeContractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		contractRoutes(),
		`{"paths":{}}`,
		func() error { return nil },
	)
}

func TestStandardModuleContractsRejectsNilRouteValidator(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected TestStandardModuleContracts to fail")
		}
	}()
	TestStandardModuleContracts(fatalAsPanic{TB: t}, StandardModuleContract{
		Module: contractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		RouteValidators: []ContractValidator{nil},
	})
}

func TestRouteMetadataValidatorRunsRouteContract(t *testing.T) {
	RouteMetadataValidator([]httpx.RouteDef[struct{}]{
		httpx.HealthRoute[struct{}](),
	})(t)
}

func TestSwaggerRouteMetadataValidatorRunsRouteContract(t *testing.T) {
	SwaggerRouteMetadataValidator([]swaggerparams.RouteConfig{{
		Name:        "ContractList",
		Method:      "GET",
		Path:        "/v1/contracts",
		PackageName: "handlers",
		OutputPath:  "routes.swagger.gen.go",
		Doc: swaggerparams.RouteDoc{
			Tag:          "contracts",
			Summary:      "List contracts",
			ResponseType: "ContractListResponse",
			Params: []swaggerparams.RouteParam{
				{Name: "q", In: "query", Type: "string"},
				{Name: "filter", In: "query", Type: "string"},
				{Name: "fields", In: "query", Type: "string"},
				{Name: "limit", In: "query", Type: "integer"},
				{Name: "offset", In: "query", Type: "integer"},
			},
		},
	}})(t)
}

func TestSwaggerRouteMetadataValidatorWithDocsRunsRouteContract(t *testing.T) {
	SwaggerRouteMetadataValidatorWithDocs(func(doc string) []swaggerparams.RouteConfig {
		if doc != "docs" {
			t.Fatalf("swagger doc name = %q, want docs", doc)
		}
		return []swaggerparams.RouteConfig{{
			Name:        "ContractList",
			Method:      "GET",
			Path:        "/v1/contracts",
			PackageName: "handlers",
			OutputPath:  "routes.swagger.gen.go",
			Doc: swaggerparams.RouteDoc{
				Tag:          "contracts",
				Summary:      "List contracts",
				ResponseType: "ContractListResponse",
			},
		}}
	})(t)
}

func TestStandardRouteSetNames(t *testing.T) {
	if got := StandardRouteSetNames(false); len(got) != 1 || got[0] != "route-metadata" {
		t.Fatalf("standard route set names without swagger = %#v", got)
	}
	if got := StandardRouteSetNames(true); len(got) != 2 || got[0] != "route-metadata" || got[1] != "swagger-route-metadata" {
		t.Fatalf("standard route set names with swagger = %#v", got)
	}
}

func TestStandardRouteMetadataSetNames(t *testing.T) {
	if got := StandardRouteMetadataSetNames(false); len(got) != 1 || got[0] != "route-metadata" {
		t.Fatalf("standard route metadata set names without swagger = %#v", got)
	}
	if got := StandardRouteMetadataSetNames(true); len(got) != 2 || got[0] != "route-metadata" || got[1] != "swagger-route-metadata" {
		t.Fatalf("standard route metadata set names with swagger = %#v", got)
	}
}

func TestSwaggerRouteSetNames(t *testing.T) {
	if got := SwaggerRouteSetNames(); len(got) != 1 || got[0] != "swagger-route-metadata" {
		t.Fatalf("swagger route set names = %#v", got)
	}
}

func TestStandardRouteRuntimeSetNames(t *testing.T) {
	if got := StandardRouteRuntimeSetNames("runtime", false); len(got) != 1 || got[0] != "runtime" {
		t.Fatalf("standard route runtime set names without swagger = %#v", got)
	}
	if got := StandardRouteRuntimeSetNames("runtime", true); len(got) != 2 || got[0] != "runtime" || got[1] != "swagger-route-metadata" {
		t.Fatalf("standard route runtime set names with swagger = %#v", got)
	}
	if got := StandardRouteRuntimeSetNames(" ", true); len(got) != 1 || got[0] != "swagger-route-metadata" {
		t.Fatalf("standard route runtime set names with blank runtime = %#v", got)
	}
}

func TestStandardRouteValidators(t *testing.T) {
	validators := StandardRouteValidators([]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()}, []swaggerparams.RouteConfig{{
		Name:        "ContractList",
		Method:      "GET",
		Path:        "/v1/contracts",
		PackageName: "handlers",
		OutputPath:  "routes.swagger.gen.go",
		Doc: swaggerparams.RouteDoc{
			Tag:          "contracts",
			Summary:      "List contracts",
			ResponseType: "ContractListResponse",
			Params: []swaggerparams.RouteParam{
				{Name: "q", In: "query", Type: "string"},
				{Name: "filter", In: "query", Type: "string"},
				{Name: "fields", In: "query", Type: "string"},
				{Name: "limit", In: "query", Type: "integer"},
				{Name: "offset", In: "query", Type: "integer"},
			},
		},
	}})
	if len(validators) != 2 {
		t.Fatalf("standard route validators length = %d, want 2", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteMetadataValidators(t *testing.T) {
	validators := StandardRouteMetadataValidators([]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()})
	if len(validators) != 1 {
		t.Fatalf("standard route metadata validators length = %d, want 1", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteMetadataContract(t *testing.T) {
	contract := StandardRouteMetadataContract([]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()})
	if got := contract.RouteSetNames; len(got) != 1 || got[0] != "route-metadata" {
		t.Fatalf("standard route metadata contract set names = %#v", got)
	}
	if len(contract.RouteValidators) != 1 {
		t.Fatalf("standard route metadata contract validators length = %d, want 1", len(contract.RouteValidators))
	}
}

func TestStandardRouteValidatorsWithDocsSwagger(t *testing.T) {
	validators := StandardRouteValidatorsWithDocsSwagger(
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
	)
	if len(validators) != 2 {
		t.Fatalf("standard docs swagger route validators length = %d, want 2", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteMetadataContractWithDocsSwagger(t *testing.T) {
	contract := StandardRouteMetadataContractWithDocsSwagger(
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
	)
	if got := contract.RouteSetNames; len(got) != 2 || got[0] != "route-metadata" || got[1] != "swagger-route-metadata" {
		t.Fatalf("standard route metadata docs swagger contract set names = %#v", got)
	}
	if len(contract.RouteValidators) != 2 {
		t.Fatalf("standard route metadata docs swagger contract validators length = %d, want 2", len(contract.RouteValidators))
	}
}

func TestStandardRouteMetadataValidatorsWithDocsSwagger(t *testing.T) {
	validators := StandardRouteMetadataValidatorsWithDocsSwagger(
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
	)
	if len(validators) != 2 {
		t.Fatalf("standard route metadata docs swagger validators length = %d, want 2", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteRuntimeValidators(t *testing.T) {
	validators := StandardRouteRuntimeValidators([]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()})
	if len(validators) != 1 {
		t.Fatalf("standard route runtime validators length = %d, want 1", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteRuntimeContract(t *testing.T) {
	contract := StandardRouteRuntimeContract("runtime", []httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()})
	if got := contract.RouteSetNames; len(got) != 1 || got[0] != "runtime" {
		t.Fatalf("standard route runtime contract set names = %#v", got)
	}
	if len(contract.RouteValidators) != 1 {
		t.Fatalf("standard route runtime contract validators length = %d, want 1", len(contract.RouteValidators))
	}
}

func TestStandardRouteRuntimeValidatorsWithDocsSwagger(t *testing.T) {
	validators := StandardRouteRuntimeValidatorsWithDocsSwagger(
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
	)
	if len(validators) != 2 {
		t.Fatalf("standard route runtime docs swagger validators length = %d, want 2", len(validators))
	}
	for i, validate := range validators {
		if validate == nil {
			t.Fatalf("validator %d is nil", i)
		}
		validate(t)
	}
}

func TestStandardRouteRuntimeContractWithDocsSwagger(t *testing.T) {
	contract := StandardRouteRuntimeContractWithDocsSwagger(
		"runtime",
		[]httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()},
		func(doc string) []swaggerparams.RouteConfig {
			if doc != "docs" {
				t.Fatalf("swagger doc name = %q, want docs", doc)
			}
			return []swaggerparams.RouteConfig{{
				Name:        "ContractList",
				Method:      "GET",
				Path:        "/v1/contracts",
				PackageName: "handlers",
				OutputPath:  "routes.swagger.gen.go",
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "List contracts",
					ResponseType: "ContractListResponse",
				},
			}}
		},
	)
	if got := contract.RouteSetNames; len(got) != 2 || got[0] != "runtime" || got[1] != "swagger-route-metadata" {
		t.Fatalf("standard route runtime docs swagger contract set names = %#v", got)
	}
	if len(contract.RouteValidators) != 2 {
		t.Fatalf("standard route runtime docs swagger contract validators length = %d, want 2", len(contract.RouteValidators))
	}
}

func TestRouteSetRegistrationRequiresRegisteredNames(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected TestRouteSetRegistration to fail")
		}
	}()
	TestRouteSetRegistration(fatalAsPanic{TB: t}, contractModule{
		name:       "contract",
		migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, "missing")
}

func TestStandardModuleContractsRejectsNilRepositoryValidator(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected TestStandardModuleContracts to fail")
		}
	}()
	TestStandardModuleContracts(fatalAsPanic{TB: t}, StandardModuleContract{
		Module: contractModule{
			name:       "contract",
			migrations: fstest.MapFS{"000001_create_contracts.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		RepositoryValidators: []RepositorySpecValidator{nil},
	})
}

func TestResourceContractsRejectTenantFieldInput(t *testing.T) {
	resource := contractResource()
	field := resource.Fields["tenant_id"]
	field.Requestable = true
	resource.Fields["tenant_id"] = field

	if err := ValidateResourceContracts([]basemetadata.ResourceDefinition{resource}); err == nil {
		t.Fatalf("expected tenant field requestability failure")
	}
}

func TestRepositoryContractRunsValidators(t *testing.T) {
	TestRepositoryContract(t, func() error { return nil })
}

func TestHTTPContractRequiresBaseHealthRoute(t *testing.T) {
	router, err := httpx.NewHTTPMux(httpx.RouterConfig{Health: true})
	if err != nil {
		t.Fatalf("new HTTP mux: %v", err)
	}
	TestHTTPContract(t, router)

	missingHealth := http.NewServeMux()
	t.Run("missing health route", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected TestHTTPContract to fail")
			}
		}()
		TestHTTPContract(fatalAsPanic{TB: t}, missingHealth)
	})
}

func TestRouteMetadataContractAcceptsBaseRoutes(t *testing.T) {
	TestRouteMetadataContract(t, []httpx.RouteDef[struct{}]{
		httpx.HealthRoute[struct{}](),
		{
			Name:    "ContractCreate",
			Method:  "POST",
			Path:    "/v1/contracts",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc: swaggerparams.RouteDoc{
				Tag:          "contracts",
				Summary:      "Create contract",
				ResponseType: "ContractResponse",
				Params: []swaggerparams.RouteParam{
					{Name: "payload", In: "body", Type: "ContractCreateRequest", Required: true},
				},
			},
		},
	})
}

func TestRoutePermissionContractAcceptsDeclaredPermissionEnum(t *testing.T) {
	catalog := contractPermissionCatalog("contract", "document")
	TestRoutePermissionContract(t, []httpx.RouteDef[struct{}]{
		httpx.HealthRoute[struct{}](),
		{
			Name:    "DocumentList",
			Method:  "GET",
			Path:    "/v1/documents",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc: swaggerparams.RouteDoc{
				Tag:          "documents",
				Summary:      "List documents",
				ResponseType: "DocumentListResponse",
			},
			Security: httpx.RouteSecurity{Permission: "contract.document.read"},
		},
	}, catalog)
}

func TestRoutePermissionContractRejectsUndeclaredPermissionEnum(t *testing.T) {
	t.Run("undeclared permission", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected TestRoutePermissionContract to fail")
			}
		}()
		TestRoutePermissionContract(fatalAsPanic{TB: t}, []httpx.RouteDef[struct{}]{
			{
				Name:    "DocumentList",
				Method:  "GET",
				Path:    "/v1/documents",
				Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
				Doc: swaggerparams.RouteDoc{
					Tag:          "documents",
					Summary:      "List documents",
					ResponseType: "DocumentListResponse",
				},
				Security: httpx.RouteSecurity{Permission: "contract.document.read"},
			},
		}, contractPermissionCatalog("contract", "folder"))
	})
}

func TestErrorCodeCatalogContractRejectsInvalidCodeEnum(t *testing.T) {
	t.Run("invalid code", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected TestErrorCodeCatalogContract to fail")
			}
		}()
		TestErrorCodeCatalogContract(fatalAsPanic{TB: t}, []baseerrors.CodeDefinition{{
			Code:        "invalid",
			Category:    "contract",
			Description: "invalid code",
		}})
	})
}

func TestRouteMetadataContractRejectsInvalidWildcardSegment(t *testing.T) {
	t.Run("invalid wildcard segment", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected TestRouteMetadataContract to fail")
			}
		}()
		TestRouteMetadataContract(fatalAsPanic{TB: t}, []httpx.RouteDef[struct{}]{
			{
				Name:    "ContractAction",
				Method:  "POST",
				Path:    "/v1/contracts/:id:archive",
				Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
				Doc: swaggerparams.RouteDoc{
					Tag:          "contracts",
					Summary:      "Archive contract",
					ResponseType: "ContractResponse",
				},
			},
		})
	})
}

func TestSwaggerRouteMetadataContractRejectsSearchParameter(t *testing.T) {
	t.Run("search forbidden", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected TestSwaggerRouteMetadataContract to fail")
			}
		}()
		TestSwaggerRouteMetadataContract(fatalAsPanic{TB: t}, []swaggerparams.RouteConfig{{
			Name:        "ContractList",
			Method:      "GET",
			Path:        "/v1/contracts",
			PackageName: "handlers",
			OutputPath:  "routes.swagger.gen.go",
			Doc: swaggerparams.RouteDoc{
				Tag:          "contracts",
				Summary:      "List contracts",
				ResponseType: "ContractListResponse",
				Params: []swaggerparams.RouteParam{
					{Name: "search", In: "query", Type: "string"},
				},
			},
		}})
	})
}

func TestSwaggerContractAcceptsValidArtifact(t *testing.T) {
	TestSwaggerContract(t, "docs/swagger.json", `{"paths":{}}`)
}

func TestSwaggerContractRejectsRemovedSearchParameter(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected TestSwaggerContract to fail")
		}
	}()
	TestSwaggerContract(fatalAsPanic{TB: t}, "docs/swagger.json", `{
		"paths": {
			"/v1/contracts": {
				"get": {
					"parameters": [
						{"name": "search", "in": "query"}
					]
				}
			}
		}
	}`)
}

type fatalAsPanic struct {
	testing.TB
}

func (f fatalAsPanic) Fatalf(format string, args ...any) {
	panic("fatal")
}

type contractModule struct {
	name       string
	resources  []basemetadata.ResourceDefinition
	migrations fs.FS
}

type metadataContractModule struct {
	name       string
	migrations fs.FS
}

type runtimeContractModule struct {
	name       string
	migrations fs.FS
}

type operationalContractModule struct {
	contractModule
	descriptor moduleops.Descriptor
}

func (module operationalContractModule) OperationalDescriptor() moduleops.Descriptor {
	return module.descriptor
}

func (m contractModule) Name() string {
	return m.name
}

func (m contractModule) Resources() []basemetadata.ResourceDefinition {
	return m.resources
}

func (m contractModule) Register(app *base.App) error {
	if err := app.RegisterRouteSet("contract-routes", []string{"/v1/contracts"}); err != nil {
		return err
	}
	return nil
}

func (m contractModule) Migrations() fs.FS {
	return m.migrations
}

func (m metadataContractModule) Name() string {
	return m.name
}

func (metadataContractModule) Resources() []basemetadata.ResourceDefinition {
	return nil
}

func (metadataContractModule) Register(app *base.App) error {
	return app.RegisterStandardRouteMetadataWithDocsSwagger(contractRoutes(), contractSwaggerRoutes)
}

func (m metadataContractModule) Migrations() fs.FS {
	return m.migrations
}

func (m runtimeContractModule) Name() string {
	return m.name
}

func (runtimeContractModule) Resources() []basemetadata.ResourceDefinition {
	return nil
}

func (runtimeContractModule) Register(app *base.App) error {
	return app.RegisterStandardRouteRuntimeWithDefaultReadiness("runtime", contractRoutes())
}

func (m runtimeContractModule) Migrations() fs.FS {
	return m.migrations
}

func contractRoutes() []httpx.RouteDef[struct{}] {
	return []httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}]()}
}

func contractSwaggerRoutes(string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{
		Name:        "ContractList",
		Method:      "GET",
		Path:        "/v1/contracts",
		PackageName: "handlers",
		OutputPath:  "routes.swagger.gen.go",
		Doc: swaggerparams.RouteDoc{
			Tag:          "contracts",
			Summary:      "List contracts",
			ResponseType: "ContractListResponse",
		},
	}}
}

// contractPermissionCatalog returns the standard read/write/delete permission
// enum values for a test resource. It mirrors the permissions owner contract
// without importing the dual-homed permissions package.
func contractPermissionCatalog(namespace string, resource string) []httpx.PermissionDefinition {
	return []httpx.PermissionDefinition{
		httpx.ResourceAction(namespace, resource, httpx.ActionRead, "read "+resource),
		httpx.ResourceAction(namespace, resource, httpx.ActionWrite, "write "+resource),
		httpx.ResourceAction(namespace, resource, httpx.ActionDelete, "delete "+resource),
	}
}

func contractResource() basemetadata.ResourceDefinition {
	return basemetadata.ResourceDefinition{
		Name:       "contract",
		TableName:  "contracts",
		PrimaryKey: "id",
		Tenant: &basemetadata.TenantDefinition{
			Enabled:   true,
			Required:  true,
			FieldName: "tenant_id",
			Column:    "tenant_id",
			Header:    "X-TENANT-ID",
		},
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				Name:         "id",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     basemetadata.STRING,
				Responseable: true,
				Selectable:   true,
			},
			"tenant_id": {
				Name:         "tenant_id",
				JSONName:     "tenant_id",
				DBColumn:     "tenant_id",
				DataType:     basemetadata.UUID,
				GoType:       "tenant.ID",
				Responseable: true,
				Filterable:   true,
				Sortable:     true,
				Selectable:   true,
			},
			"name": {
				Name:         "name",
				JSONName:     "name",
				DBColumn:     "name",
				DataType:     basemetadata.STRING,
				Requestable:  true,
				Responseable: true,
				Creatable:    true,
				Updatable:    true,
				Patchable:    true,
				Filterable:   true,
				Sortable:     true,
				Selectable:   true,
				Required:     true,
			},
		},
	}
}
