package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
)

func TestWriteResourceDefinitionRegistryIncludesRepositoryValidators(t *testing.T) {
	dir := t.TempDir()
	resources := []resourceDefinitionExport{
		{PackageName: "alpha", Resource: basemetadata.ResourceDefinition{Name: "alpha"}},
		{PackageName: "beta", Resource: basemetadata.ResourceDefinition{Name: "beta"}},
	}

	if err := writeResourceDefinitionRegistry(dir, "example.com/app", resources); err != nil {
		t.Fatalf("write resource definition registry: %v", err)
	}

	body, err := os.ReadFile(filepath.Join(dir, "internal", "domain", "resources", "registry.gen.go"))
	if err != nil {
		t.Fatalf("read generated registry: %v", err)
	}
	text := string(body)

	for _, want := range []string{
		`"github.com/irovee/starter-base/basecontract"`,
		`"github.com/irovee/starter-base/repository"`,
		`func RepositoryValidators() []basecontract.RepositorySpecValidator {`,
		`return repository.ValidateSpecContract(resource0.RepositorySpec)`,
		`return repository.ValidateSpecContract(resource1.RepositorySpec)`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in generated registry:\n%s", want, text)
		}
	}
}

func TestResourceMigrationOutputProtectsCleanBaseline(t *testing.T) {
	moduleDir := t.TempDir()
	temporaryDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(moduleDir, ".monkgen-clean-baseline"), []byte("clean\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := resourceMigrationOutput(moduleDir, temporaryDir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(temporaryDir, "migrations")
	if got != want {
		t.Fatalf("migration output = %q, want %q", got, want)
	}

	ordinary := t.TempDir()
	got, err = resourceMigrationOutput(ordinary, temporaryDir)
	if err != nil {
		t.Fatal(err)
	}
	if got != "migrations" {
		t.Fatalf("ordinary migration output = %q", got)
	}
}

func TestWriteGeneratedCRUDRoutesUsesReadOnlyAdapter(t *testing.T) {
	dir := t.TempDir()
	// The permission namespace is the canonical module key from module.go,
	// never the Go module path tail.
	if err := os.WriteFile(filepath.Join(dir, "module.go"), []byte("package testmodule\n\ntype Module struct{}\n\nfunc (Module) Name() string {\n\treturn \"app\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resources := []resourceDefinitionExport{
		{PackageName: "history", Resource: basemetadata.ResourceDefinition{Name: "history", TableName: "history", ReadOnly: true}},
		{PackageName: "publication", Resource: basemetadata.ResourceDefinition{Name: "publication", TableName: "publications", CommandControlled: true}},
		{PackageName: "entry", Resource: basemetadata.ResourceDefinition{Name: "entry", TableName: "entries", Frontend: basemetadata.FrontendDefinition{PermissionResource: "ledger_entry"}}},
		{PackageName: "catalog", Resource: basemetadata.ResourceDefinition{Name: "catalog", TableName: "catalogs", DeleteDisabled: true}},
		{PackageName: "evidence", Resource: basemetadata.ResourceDefinition{Name: "evidence", TableName: "evidence", ExactCRUDPermissions: true}},
		{PackageName: "skill", Resource: basemetadata.ResourceDefinition{Name: "skill", TableName: "skills", ExactCRUDReadPermission: true}},
	}

	if err := writeGeneratedCRUDRoutes(dir, "example.com/app", resources); err != nil {
		t.Fatalf("write generated CRUD routes: %v", err)
	}

	body, err := os.ReadFile(filepath.Join(dir, "internal", "api", "httpapi", "crud_routes.gen.go"))
	if err != nil {
		t.Fatalf("read generated CRUD routes: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		`httpx.AdaptCRUDHandlerReadOnly(handlers.History)`,
		`httpx.AdaptCRUDHandlerReadOnly(handlers.Publication)`,
		`httpx.AdaptCRUDHandler(handlers.Entry)`,
		`httpx.AdaptCRUDHandlerNoDelete(handlers.Catalog)`,
		`httpx.AdaptCRUDHandlerReadOnly(handler), httpx.StandardCRUDRouteMiddlewares("app", "history")`,
		`httpx.AdaptCRUDHandlerReadOnly(handler), httpx.StandardCRUDRouteMiddlewares("app", "publication")`,
		`httpx.AdaptCRUDHandler(handler), httpx.StandardCRUDRouteMiddlewares("app", "ledger_entry")`,
		`httpx.AdaptCRUDHandler(handlers.Entry), httpx.StandardCRUDRouteMiddlewares("app", "ledger_entry")`,
		`httpx.AdaptCRUDHandlerNoDelete(handler), httpx.StandardCRUDRouteMiddlewares("app", "catalog")`,
		`httpx.AdaptCRUDHandler(handlers.Evidence), httpx.ExactStandardCRUDRouteMiddlewares("app", "evidence")`,
		`httpx.AdaptCRUDHandler(handler), httpx.ExactStandardCRUDRouteMiddlewares("app", "evidence")`,
		`httpx.AdaptCRUDHandler(handlers.Skill), httpx.ExactReadStandardCRUDRouteMiddlewares("app", "skill")`,
		`httpx.AdaptCRUDHandler(handler), httpx.ExactReadStandardCRUDRouteMiddlewares("app", "skill")`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in generated routes:\n%s", want, text)
		}
	}
}
