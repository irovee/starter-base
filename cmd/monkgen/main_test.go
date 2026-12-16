package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	generatedcheck "github.com/irovee/starter-base/generated"
	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/swaggercontract"
	basevalidation "github.com/irovee/starter-base/validation"
)

func TestValidateCIUsageIncludesCI(t *testing.T) {
	err := runValidate(nil)
	if err == nil || !strings.Contains(err.Error(), "boundaries") || !strings.Contains(err.Error(), "openapi") {
		t.Fatalf("expected ci usage, got %v", err)
	}
}

func TestValidateCIRunsProductionOnlyWhenSkipped(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", "package main\n")

	err := validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	if err != nil {
		t.Fatalf("validate ci: %v", err)
	}
}

func TestValidateCIIncludesMigrationMetadataAndProductionGradeSteps(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", "package main\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/doc.go", "package comment\n")
	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-19-why-custom-code.md"), `# ADR-0001: Transitional Domain Package

Status: accepted
Date: 2026-06-19

## Context

The fixture needs a minimal internal/domain package so idempotent validation exercises monkgen generation.

## Decision

Keep the transitional package marker.

## Consequences

The fixture models a scoped temporary domain package.

## Custom Runtime Scope

- `+"`internal/domain/comment/doc.go`"+`

## Exit Criteria

Replace the transitional package with generated resource inputs when the fixture needs full CRUD coverage.
`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	err = validateCI(ciValidationOptions{
		ModuleDir: dir,
		SkipTests: true,
		SkipVet:   true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	if err != nil {
		t.Fatalf("validate ci: %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "==> idempotent validation") {
		t.Fatalf("expected idempotent validation step in output, got:\n%s", output)
	}
	if !strings.Contains(output, "==> migration metadata validation") {
		t.Fatalf("expected migration metadata validation step in output, got:\n%s", output)
	}
	if !strings.Contains(output, "==> production-grade validation") {
		t.Fatalf("expected production-grade validation step in output, got:\n%s", output)
	}
}

func TestValidateCIIncludesFullContractStepSet(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/doc.go", "package comment\n")
	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-19-why-custom-code.md"), `# ADR-0001: Transitional Domain Package

Status: accepted
Date: 2026-06-19

## Context

The fixture needs a minimal internal/domain package so validate ci exercises the
full non-generated contract path.

## Decision

Keep the transitional package marker.

## Consequences

The fixture models a scoped temporary domain package.

## Deviation Budget

- Target: 10% custom / 90% generated or base-reused.

## Custom Runtime Scope

- `+"`internal/domain/comment/doc.go`"+`

## Exit Criteria

Replace the transitional package with generated resource inputs when the fixture needs full CRUD coverage.
`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	if err != nil {
		t.Fatalf("validate ci: %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	expectedSteps := []string{
		"==> compatibility validation",
		"==> manifest validation",
		"==> registry validation",
		"==> production validation",
		"==> boundary validation",
		"==> openapi validation",
		"==> docs validation",
		"==> decision validation",
		"==> module contract validation",
		"==> resource source validation",
		"==> production-grade validation",
	}
	for _, step := range expectedSteps {
		if !strings.Contains(output, step) {
			t.Fatalf("expected %q in validate ci output, got:\n%s", step, output)
		}
	}
}

func TestValidateCIIncludesGoTestAndGoVetSteps(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", "package main\n")
	writeProductionValidationFile(t, dir, "module_test.go", `package main

import "testing"

func TestSmoke(t *testing.T) {}
`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	if err != nil {
		t.Fatalf("validate ci: %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "==> go test") {
		t.Fatalf("expected go test step in validate ci output, got:\n%s", output)
	}
	if !strings.Contains(output, "==> go vet") {
		t.Fatalf("expected go vet step in validate ci output, got:\n%s", output)
	}
}

func TestActiveGoPackagePatternsExcludeOnlyRootInactiveTrees(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "modules/base/go.mod", "module example.com/base\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "root.go", "package root\n")
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeProductionValidationFile(t, dir, filepath.Join(inactive, "legacy", "legacy.go"), "package legacy\n")
	}
	writeProductionValidationFile(t, dir, "internal/archive/active.go", "package archive\n")
	writeProductionValidationFile(t, dir, "testdata/fixture.go", "package fixture\n")
	writeProductionValidationFile(t, dir, ".hidden/hidden.go", "package hidden\n")
	writeProductionValidationFile(t, dir, "_hidden/hidden.go", "package hidden\n")
	writeProductionValidationFile(t, dir, "ignored/_ignored.go", "package ignored\n")
	writeProductionValidationFile(t, dir, "ignored/.ignored.go", "package ignored\n")
	writeProductionValidationFile(t, dir, "ineligible/windows.go", "//go:build windows\n\npackage ineligible\n")
	writeProductionValidationFile(t, dir, "modules/nested/go.mod", "module example.com/nested\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "modules/nested/nested.go", "package nested\n")

	patterns, err := activeGoPackagePatterns(dir, "./...")
	if err != nil {
		t.Fatalf("active Go package patterns: %v", err)
	}
	want := []string{"example.com/root", "example.com/root/internal/archive"}
	if strings.Join(patterns, ",") != strings.Join(want, ",") {
		t.Fatalf("unexpected active Go packages: got %v want %v", patterns, want)
	}
	custom, err := activeGoPackagePatterns(dir, "./internal/...")
	if err != nil || len(custom) != 1 || custom[0] != "./internal/..." {
		t.Fatalf("custom package pattern changed: %v, %v", custom, err)
	}
}

func TestValidateCIFailsRegistryViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedTestHeader("comment")+`

var ResourceDefinition = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment contract")+`

func TestResourceDefinition(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	err := validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "registry validation failed") {
		t.Fatalf("expected registry validation failure, got %v", err)
	}
}

func TestValidateCIFailsGeneratedHeaderViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", `package comment

var ResourceDefinition = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment")+`

func TestResourceDefinition(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen.go", generatedTestHeader("comment")+`

var RepositorySpec = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen_test.go", generatedTestHeader("comment")+`

func TestRepositorySpec(t *testing.T) {}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	os.Stderr = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	if err == nil || (!strings.Contains(err.Error(), "generated validation failed") && !strings.Contains(err.Error(), "compatibility validation failed")) {
		t.Fatalf("expected generated-header validation failure, got %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "generated Go artifact must start with // Code generated by monkgen. DO NOT EDIT.") {
		t.Fatalf("expected generated header violation in validate ci output, got:\n%s", output)
	}
}

func TestValidateCIFailsResourceSourceViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)
	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-19-why-custom-code.md"), `# ADR-0001: Legacy Entity-First Fixture

Status: accepted
Date: 2026-06-19

## Context

The fixture keeps one legacy entity-first resource only to exercise resource-source
validation through the canonical CI gate.

## Decision

Keep the entity-first file as a scoped compatibility fixture.

## Consequences

The fixture models legacy CRUD drift that must be rejected by resource-source
validation.

## Deviation Budget

- Target: 10% custom / 90% generated or base-reused.

## Custom Runtime Scope

- `+"`internal/domain/comment/entity.go`"+`

## Exit Criteria

Replace the entity-first fixture with a resource_definition.go source if this test no longer needs legacy drift coverage.
`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	os.Stderr = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	if err == nil || !strings.Contains(err.Error(), "resource source validation failed") {
		t.Fatalf("expected resource source validation failure, got %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "normal CRUD resources must be authored from resource_definition.go; convert this entity-first resource and regenerate CRUD artifacts") {
		t.Fatalf("expected resource source violation in validate ci output, got:\n%s", output)
	}
}

func TestValidateCIFailsOpenAPIViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedTestHeader("comment")+`

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Name:       "Comment",
	TableName:  "document_comments",
	PrimaryKey: "id",
	Fields: map[string]basemetadata.FieldDefinition{
		"id":   {JSONName: "id", Responseable: true, Selectable: true},
		"body": {JSONName: "body", Responseable: true, Selectable: true},
	},
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment")+`

func TestResourceDefinition(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{
  "paths": {
    "/v1/comments": {
      "get": {
        "parameters": [
          {"name":"fields","in":"query","schema":{"items":{"enum":["id"]}}},
          {"name":"limit","in":"query"},
          {"name":"offset","in":"query"},
          {"name":"q","in":"query"},
          {"name":"filter","in":"query"}
        ]
      }
    }
  }
}`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	os.Stderr = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	if err == nil || !strings.Contains(err.Error(), "openapi validation failed") {
		t.Fatalf("expected openapi validation failure, got %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "resource comments list path /v1/document-comments is missing") {
		t.Fatalf("expected OpenAPI violation details in validate ci output, got:\n%s", output)
	}
}

func TestValidateCIFailsMigrationMetadataViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/domain/resources"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:               Module{},
		RepositoryValidators: resources.RepositoryValidators(),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Name:       "comment",
	TableName:  "document_comments",
	PrimaryKey: "id",
	Fields: map[string]basemetadata.FieldDefinition{
		"id":    {JSONName: "id", DBColumn: "id", Responseable: true, Selectable: true},
		"title": {JSONName: "title", DBColumn: "title", Responseable: true, Selectable: true, Filterable: true, Sortable: true},
	},
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment")+`

func TestResourceDefinition(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen.go", generatedTestHeader("comment")+`

var RepositorySpec = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/domain_repository.gen.go", generatedTestHeader("comment")+`

var _ = RepositorySpec
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen_test.go", generatedTestHeader("comment")+`

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/irovee/starter-base/repository"
)

func TestRepositorySpecContract(t *testing.T) {
	basecontract.TestRepositoryContract(t, func() error {
		return repository.ValidateSpecContract(RepositorySpec)
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/registry.gen.go", generatedTestHeader("resources")+`

import (
	"github.com/irovee/starter-base/basecontract"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/repository"
	resource0 "example.com/app/internal/domain/comment"
)

var All = []basemetadata.ResourceDefinition{
	resource0.ResourceDefinition,
}

func RepositoryValidators() []basecontract.RepositorySpecValidator {
	return []basecontract.RepositorySpecValidator{
		func() error {
			return repository.ValidateSpecContract(resource0.RepositorySpec)
		},
	}
}
`)
	writeProductionValidationFile(t, dir, "migrations/000001_create_comments.up.sql", `CREATE TABLE IF NOT EXISTS other_comments (
  id text PRIMARY KEY,
  title text NOT NULL
);`)
	writeProductionValidationFile(t, dir, "migrations/000001_create_comments.down.sql", `-- base:allow-drop
DROP TABLE IF EXISTS other_comments;`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	os.Stderr = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:     dir,
		SkipGenerated: true,
		SkipTests:     true,
		SkipVet:       true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	if err == nil || !strings.Contains(err.Error(), "migration metadata validation failed") {
		t.Fatalf("expected migration metadata validation failure, got %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "metadata table is missing from migrations") {
		t.Fatalf("expected migration metadata violation in validate ci output, got:\n%s", output)
	}
}

func TestValidateDecisionsAllowsResourceDefinitionOnlyModule(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", "package comment\n")
	writeProductionValidationFile(t, dir, "internal/config/config.go", "package config\n")

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations, got %#v", violations)
	}
}

func TestValidateDecisionsRequiresADRForCustomRuntimeCode(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "hooks.go", "package app\n")

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != "decision.missing" {
		t.Fatalf("expected decision.missing violation, got %#v", violations)
	}

	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-16-why-custom-code.md"), `# ADR-0001: Custom Hook

Status: accepted
Date: 2026-06-16

## Context

Custom hook is module-specific.

## Decision

Keep the hook.

## Consequences

The module owns the custom rule.

## Custom Runtime Scope

- `+"`hooks.go`"+`

## Exit Criteria

Move reusable hook behavior into base or remove the custom hook.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after ADR: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after ADR, got %#v", violations)
	}
}

func TestValidateDecisionsAllowsCanonicalServerEntrypoint(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/app"
	"example.com/app/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected canonical server entrypoint to avoid ADR debt, got %#v", violations)
	}
}

func TestValidateDecisionsAllowsRootCompositionServerEntrypoint(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "modules/base/go.mod", "module example.com/base\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, ".monkgen-module-name", "root\n")
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/root"
	"example.com/root/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	app := base.NewApp(base.Config{Name: module.Module{}.Name()})
	if err := app.Register(module.Module{}); err != nil {
		log.Fatalf("register module: %v", err)
	}
	if err := app.UseHTTPServer(runtimeApp.Server, runtimeApp.ShutdownTimeout); err != nil {
		log.Fatalf("server attach: %v", err)
	}
	if err := app.Run(); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected root composition entrypoint to avoid ADR debt, got %#v", violations)
	}
}

func TestValidateDecisionsRequiresADRForCustomServerEntrypoint(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

func main() {
	startServer()
}
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime files or transitional markers require an accepted ADR under decisions/app; examples: cmd/server/main.go")
}

func TestValidateDecisionsUsesExplicitRootIdentityInIsolatedWorktree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "arbitrary-worktree-name")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "modules/base/go.mod", "module example.com/base\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, ".monkgen-module-name", "stable-root\n")
	writeProductionValidationFile(t, dir, "cmd/server/main.go", "package main\nfunc main() { startServer() }\n")
	writeProductionValidationFile(t, dir, "decisions/stable-root/2026-06-16-why-custom-code.md", `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-16

## Context
Custom runtime exists.

## Decision
Retain it.

## Consequences
The root owns this bounded composition temporarily.

## Capability Reuse Review
Base runtime was inspected.

## Custom Runtime Scope
- `+"`cmd/server/main.go`"+`

## Deviation Budget
Within the approved budget.

## Exit Criteria
Delete when Base owns composition.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("explicit root identity was not honored: %#v", violations)
	}
}

func TestValidateDecisionsRejectsMissingOrInvalidRootIdentity(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		marker *string
		want   string
	}{
		{name: "missing", want: "repository root decision identity is missing or unreadable"},
		{name: "invalid characters", marker: stringPointer("Invalid Root\n"), want: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes"},
		{name: "leading hyphen", marker: stringPointer("-root\n"), want: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes"},
		{name: "trailing hyphen", marker: stringPointer("root-\n"), want: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes"},
		{name: "double hyphen", marker: stringPointer("root--name\n"), want: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes"},
		{name: "hyphens only", marker: stringPointer("---\n"), want: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "arbitrary-worktree-name")
			writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
			writeProductionValidationFile(t, dir, "modules/base/go.mod", "module example.com/base\n\ngo 1.23\n")
			writeProductionValidationFile(t, dir, "cmd/server/main.go", "package main\nfunc main() { startServer() }\n")
			writeProductionValidationFile(t, dir, "decisions", "root marker")
			if testCase.marker != nil {
				writeProductionValidationFile(t, dir, ".monkgen-module-name", *testCase.marker)
			}
			violations, err := validateDecisions(dir)
			if err != nil {
				t.Fatalf("validate decisions: %v", err)
			}
			assertValidationMessage(t, violations, testCase.want)
		})
	}
}

func TestValidateDecisionsRequiresRootIdentityWithoutCustomRuntime(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "arbitrary-worktree-name")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "modules/base/go.mod", "module example.com/base\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "decisions", "root marker")

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "repository root decision identity is missing or unreadable")
}

func stringPointer(value string) *string { return &value }

func TestValidateDecisionsRequiresADRToNameTransitionalMarkers(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

func TestModuleContract() {
	// base:allow-missing-http-contract
}
`)

	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-16-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-16

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- module_contract_test.go

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "transitional base contract markers must be named in an accepted ADR: base:allow-missing-http-contract")

	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-16-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-16

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- module_contract_test.go
- Transitional marker: base:allow-missing-http-contract

## Exit Criteria

Move reusable behavior into base and remove base:allow-missing-http-contract.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after marker ADR: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after marker ADR, got %#v", violations)
	}
}

func TestValidateDecisionsRejectsVagueCustomRuntimeScope(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/usecase/workflow.go", "package usecase\n")

	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Existing authored runtime files in this module that are explicitly described by this ADR.

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime ADR scope must name concrete files, directories, or glob patterns; remove vague scope phrase(s): Existing authored runtime files in this module")

	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase`"+`.

## Exit Criteria

Move reusable behavior into base.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after scoped ADR: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after scoped ADR, got %#v", violations)
	}
}

func TestValidateDecisionsRequiresScopeToCoverCustomRuntimeFiles(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/usecase/workflow.go", "package usecase\n")
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", "package httpapi\n")

	moduleName := filepath.Base(dir)
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase`"+`.

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime ADR scope does not cover authored runtime file(s): internal/api/httpapi/router.go")

	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md"), `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase`"+`.
  - `+"`internal/api/httpapi`"+`.

## Exit Criteria

Move reusable behavior into base.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after covered scope: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after covered scope, got %#v", violations)
	}
}

func TestValidateDecisionsCombinesScopesFromAcceptedADRs(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/usecase/workflow.go", "package usecase\n")
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", "package httpapi\n")

	moduleName := filepath.Base(dir)
	decision := func(scope string) string {
		return `# ADR: Custom Runtime

Status: accepted

## Context
Custom runtime exists.
## Decision
Keep it temporarily.
## Consequences
The module owns this code.
## Custom Runtime Scope
- ` + "`" + scope + "`" + `
## Exit Criteria
Move reusable behavior into base.
`
	}
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md"), decision("internal/usecase"))
	writeProductionValidationFile(t, dir, filepath.Join("decisions", moduleName, "2026-06-18-workflow.md"), decision("internal/api/httpapi"))

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected accepted ADR scopes to be combined, got %#v", violations)
	}
}

func TestValidateDecisionsRejectsStaleCustomRuntimeScopePaths(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/usecase/workflow.go", "package usecase\n")

	moduleName := filepath.Base(dir)
	decisionPath := filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md")
	writeProductionValidationFile(t, dir, decisionPath, `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase`"+`.
  - `+"`internal/bootstrap`"+`.

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime ADR scope contains stale path(s) that no longer map to current authored runtime files: internal/bootstrap")

	writeProductionValidationFile(t, dir, decisionPath, `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase`"+`.

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after stale scope fix: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after stale scope fix, got %#v", violations)
	}
}

func TestValidateDecisionsRequiresDeviationBudgetWhenCustomRuntimeExceedsTarget(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/usecase/workflow.go", "package usecase\n")
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", "package httpapi\n")
	for i := 0; i < 9; i++ {
		writeProductionValidationFile(t, dir, fmt.Sprintf("internal/domain/generated%d/entity.gen.go", i), generatedTestHeader(fmt.Sprintf("generated%d", i)))
	}

	moduleName := filepath.Base(dir)
	decisionPath := filepath.Join("decisions", moduleName, "2026-06-17-why-custom-code.md")
	writeProductionValidationFile(t, dir, decisionPath, `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase/workflow.go`"+`.
  - `+"`internal/api/httpapi/router.go`"+`.

## Exit Criteria

Move reusable behavior into base.
`)

	violations, err := validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime ADR must include ## Deviation Budget because 2 of 11 runtime Go files are custom-owned; target is 10% custom / 90% generated or base-reused")

	writeProductionValidationFile(t, dir, decisionPath, `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Deviation Budget

- Target: 10% custom / 90% generated or base-reused.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase/workflow.go`"+`.
  - `+"`internal/api/httpapi/router.go`"+`.

## Exit Criteria

Move reusable behavior into base.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after budget: %v", err)
	}
	assertValidationMessage(t, violations, "custom runtime ADR Deviation Budget must record the 10% custom / 90% generated-or-base-reused target and the current custom runtime state")

	writeProductionValidationFile(t, dir, decisionPath, `# ADR-0001: Custom Runtime

Status: accepted
Date: 2026-06-17

## Context

Custom runtime exists.

## Decision

Keep it temporarily.

## Consequences

The module owns the custom code temporarily.

## Deviation Budget

- Target: 10% custom / 90% generated or base-reused.
- Current custom runtime files: 2.

## Custom Runtime Scope

- Current transitional authored runtime paths:
  - `+"`internal/usecase/workflow.go`"+`.
  - `+"`internal/api/httpapi/router.go`"+`.

## Exit Criteria

Move reusable behavior into base.
`)
	violations, err = validateDecisions(dir)
	if err != nil {
		t.Fatalf("validate decisions after structured budget: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no decision violations after budget, got %#v", violations)
	}
}

func TestValidateModuleContractSkipsNonModuleDirectory(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", "package app\n")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresRootModuleShapeWhenEntrypointExists(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/root\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package root

type Module struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate root module contract: %v", err)
	}
	assertValidationCode(t, violations, "module_contract.missing")
	assertValidationCode(t, violations, "module_contract.test_missing")

	writeProductionValidationFile(t, dir, "module.go", `package root

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "root" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package root

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate root module contract after fix: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no root module contract violations after module files, got %#v", violations)
	}
}

func TestModuleRootImportsAllowDeclarativeBuilderCapabilityProvider(t *testing.T) {
	sources := []goSourceFile{{Rel: "module.go", Text: `package example

import (
  "github.com/irovee/starter-base/buildercapability"
  "example.com/app/internal/sitecapabilities"
)

func (Module) BuilderCapabilities() []buildercapability.Manifest {
  return sitecapabilities.BuilderCapabilities()
}
`}}
	if violations := moduleRootImportContractViolations(sources); len(violations) != 0 {
		t.Fatalf("expected declarative capability imports to be allowed, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresCustomModuleShapeAndTest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "payment")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/payment\n\ngo 1.23\n")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationCode(t, violations, "module_contract.missing")
	assertValidationCode(t, violations, "module_contract.test_missing")
}

func TestValidateModuleContractAllowsNilResourcesForCustomModuleWithoutResourceDefinitions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "payment")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/payment\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package payment

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "payment" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package payment

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations for custom module without resources, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresGeneratedResourceRegistryWhenResourceDefinitionsExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "Module.Resources must return the generated resource registry when resource_definition.go files exist")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

var selectedResources []basemetadata.ResourceDefinition

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return selectedResources }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract with selected resources: %v", err)
	}
	assertValidationMessage(t, violations, "Module.Resources must return the generated resource registry when resource_definition.go files exist")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return domain.Resources() }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract with generated registry: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "Module.Resources must return the generated resource registry") {
			t.Fatalf("expected generated registry return to satisfy resources contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAcceptsGoldenExampleModule(t *testing.T) {
	violations, err := validateModuleContract(filepath.Join("..", "..", "..", "example"))
	if err != nil {
		t.Fatalf("validate golden example module contract: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected golden example module contract to pass, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresGoldenExampleCoverage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package example

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{Module: Module{}})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "golden example module must include one tenant-scoped resource")
	assertValidationMessage(t, violations, "golden example module must include one non-tenant simple resource")
	assertValidationMessage(t, violations, "golden example module must include relation metadata")
	assertValidationMessage(t, violations, "golden example module must include one custom usecase hook")
	assertValidationMessage(t, violations, "golden example module must include base health metadata and one custom endpoint")
	assertValidationMessage(t, violations, "golden example module must use the shared module, route metadata, and direct HTTP contract tests")
	assertValidationMessage(t, violations, "golden example module must use basecontract.StandardRouteRuntimeValidators(...), basecontract.StandardRouteRuntimeContract(...), basecontract.StandardRuntimeModuleContract(...), basecontract.TestStandardRuntimeModuleContracts(...), basecontract.TestStandardPublishedModuleContracts(...), or basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(...) for its runtime route contract wiring")
	assertValidationMessage(t, violations, "golden example module must include a minimal module config through base.StandardHTTPRuntimeSettings plus base.LoadStandardHTTPRuntimeSettings(...)")
	assertValidationMessage(t, violations, "golden example module must include a zero-dependency cmd/server entrypoint that either uses base.NewApp(...)+app.Register(...)+app.Run(...) or base.RunLoadedStandardRegisteredHTTPModule")
	assertValidationMessage(t, violations, "golden example module must include one migration up/down pair")
}

func TestValidateModuleContractRejectsGoldenExampleBootstrapAndHandlers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "golden example module must not define an internal/bootstrap package")
	assertValidationMessage(t, violations, "golden example module must not define an authored router bootstrap; publish routes through Module.Register and app.HTTPHandler() instead")
	assertValidationMessage(t, violations, "golden example module must not define an authored HTTP handlers package")
}

func TestValidateModuleContractRejectsGoldenExampleRouteSetRegistration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/example/internal/api/httpapi"
	"example.com/example/internal/domain"
	"example.com/example/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return domain.Resources() }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("product.before_create", usecase.ProductHooks{}); err != nil {
		return err
	}
	if err := app.RegisterRouteSet("custom-endpoints", httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/domain/resource_definition.go", `package domain

import "github.com/irovee/starter-base/basemetadata"

var CategoryResource = basemetadata.ResourceDefinition{
	Name: "category",
}

var ProductResource = basemetadata.ResourceDefinition{
	Name: "product",
	Tenant: &basemetadata.TenantDefinition{Enabled: true},
	Relationships: map[string]basemetadata.RelationshipDefinition{
		"category": {Name: "category", TargetResource: "category", RelationType: basemetadata.MANY_TO_ONE},
	},
}

func Resources() []basemetadata.ResourceDefinition { return []basemetadata.ResourceDefinition{CategoryResource, ProductResource} }
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

import "context"

type CreateProductRequest struct{ Name string }

type ProductHooks struct{}

func (ProductHooks) BeforeCreate(context.Context, CreateProductRequest) error { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

const customPingPath = "/v1/example:ping"

func Routes() []httpx.RouteDef[struct{}] {
	return []httpx.RouteDef[struct{}]{
		httpx.HealthRoute[struct{}](),
		{
			Name:   "ExamplePing",
			Method: http.MethodGet,
			Path:   customPingPath,
			Handler: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) {}
			},
			Doc: swaggerparams.RouteDoc{Tag: "example", Summary: "Ping example module", ResponseType: "map[string]string"},
		},
	}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package example

import (
	"net/http"
	"testing"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basecontract"
	"example.com/example/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	app := base.NewApp(base.Config{Name: "example"})
	if err := app.Register(Module{}); err != nil {
		t.Fatalf("register module: %v", err)
	}
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: app.HTTPHandler(),
		RouteSetNames: []string{
			"custom-endpoints",
		},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) { basecontract.TestRouteMetadataContract(tb, httpapi.Routes()) },
		},
	})
}

func TestGoldenHTTPHandler(t *testing.T) {
	app := base.NewApp(base.Config{Name: "example"})
	if err := app.Register(Module{}); err != nil {
		t.Fatalf("register module: %v", err)
	}
	var _ http.Handler = app.HTTPHandler()
}
`)
	writeProductionValidationFile(t, dir, "migrations/000001_example.up.sql", "create table example(id text);")
	writeProductionValidationFile(t, dir, "migrations/000001_example.down.sql", "drop table example;")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "golden example module must register custom route runtime through App.RegisterStandardRouteRuntime, App.RegisterStandardRouteRuntimeWithDefaultReadiness, or App.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness")
}

func TestValidateModuleContractRejectsGoldenExampleLocalFieldBuilders(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/example/internal/domain"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return domain.Resources() }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/domain/resource_definition.go", `package domain

import "github.com/irovee/starter-base/basemetadata"

var CategoryResource = basemetadata.ResourceDefinition{
	Name: "category",
}

var ProductResource = basemetadata.ResourceDefinition{
	Name: "product",
	Tenant: &basemetadata.TenantDefinition{Enabled: true},
	Relationships: map[string]basemetadata.RelationshipDefinition{
		"category": {Name: "category"},
	},
}

func Resources() []basemetadata.ResourceDefinition { return []basemetadata.ResourceDefinition{CategoryResource, ProductResource} }

func stringField(name string) basemetadata.FieldDefinition {
	return basemetadata.FieldDefinition{Name: name}
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"context"
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

func NewRouter() (http.Handler, error) {
	return httpx.NewGinRouter(httpx.RouterConfig{Health: true, Readiness: map[string]httpx.HealthCheck{"example": func(context.Context) error { return nil }}})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

const customPingPath = "/v1/example:ping"

func Routes() []httpx.RouteDef[struct{}] {
	return []httpx.RouteDef[struct{}]{httpx.HealthRoute[struct{}](), {Path: customPingPath}}
}
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

import (
	"context"

	baseusecase "github.com/irovee/starter-base/usecase"
)

type ProductHooks struct{}
type CreateProductRequest struct{}

var _ baseusecase.BeforeCreateHook[CreateProductRequest] = ProductHooks{}

func (ProductHooks) BeforeCreate(context.Context, CreateProductRequest) error { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package example

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) { basecontract.TestRouteMetadataContract(tb, nil) },
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "migrations/000001_example.up.sql", "create table example_categories (id text primary key);\n")
	writeProductionValidationFile(t, dir, "migrations/000001_example.down.sql", "drop table example_categories;\n")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "golden example module must compose base metadata field builders instead of local field-builder helpers")
}

func TestGoldenResourceScopeCoverageDistinguishesSimpleAndTenantResources(t *testing.T) {
	sources := []goSourceFile{{
		Rel: "internal/domain/resource_definition.go",
		Text: `package domain

import "github.com/irovee/starter-base/basemetadata"

var CategoryResource = basemetadata.ResourceDefinition{
	Name: "category",
}

var ProductResource = basemetadata.ResourceDefinition{
	Name: "product",
	Tenant: &basemetadata.TenantDefinition{Enabled: true},
}
`,
	}}

	hasSimpleResource, hasTenantResource := goldenResourceScopeCoverage(sources)
	if !hasSimpleResource || !hasTenantResource {
		t.Fatalf("expected simple and tenant resources, got simple=%v tenant=%v", hasSimpleResource, hasTenantResource)
	}
}

func TestValidateModuleContractRequiresModuleShapeAndTest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var CommentResource = basemetadata.ResourceDefinition{
	Name: "comments",
	Fields: map[string]basemetadata.FieldDefinition{
		"id": {JSONName: "id"},
	},
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", `package comment

import "github.com/irovee/starter-base/querytest"

func TestResourceQueryContract(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var Registry = basemetadata.Registry{
	Definition: ResourceDefinition,
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/all.gen.go", `package resources

import (
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/comment"
)

var All = []basemetadata.ResourceDefinition{
	comment.Registry.Definition,
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationCode(t, violations, "module_contract.missing")
	assertValidationCode(t, violations, "module_contract.test_missing")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after files: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after module files, got %#v", violations)
	}
}

func TestValidateModuleContractRejectsAuthoredCRUDArtifactBesideResourceDefinition(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "resource_definition.go owns this CRUD role; generate the artifact with monkgen or move custom behavior into hooks")
}

func TestValidateResourceSourcesRejectsEntityFirstResources(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)

	violations := validateResourceSources(dir, "")
	assertValidationCode(t, violations, basevalidation.CodeResourceSourceMissingDefinition)
	assertValidationMessage(t, violations, "normal CRUD resources must be authored from resource_definition.go; convert this entity-first resource and regenerate CRUD artifacts")
}

func TestValidateResourceSourcesAllowsResourceDefinitionFirstResources(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/entity.gen.go", generatedTestHeader("comment entity"))

	violations := validateResourceSources(dir, "")
	if len(violations) != 0 {
		t.Fatalf("expected no resource source violations, got %#v", violations)
	}
}

func TestValidateResourceSourcesRejectsLegacyGeneratedResourceDefinitionSource(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedTestHeader("comment")+`

var ResourceDefinition = true
`)

	violations := validateResourceSources(dir, "")
	assertValidationCode(t, violations, basevalidation.CodeGeneratedArtifactOwnership)
	assertValidationMessage(t, violations, "resource_definition.go is the authored CRUD source of truth; remove legacy resource_definition.gen.go and regenerate projections")
}

func TestValidateResourceSourcesRejectsLegacyGenerateShim(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/generate.go", `package comment`)

	violations := validateResourceSources(dir, "")
	assertValidationCode(t, violations, basevalidation.CodeGeneratedArtifactOwnership)
	assertValidationMessage(t, violations, "legacy internal/domain generate.go shims are not allowed once a module is on resource_definition.go; remove the shim and regenerate projections")
}

func TestValidateResourceSourcesAllowsBaselinedEntityFirstResources(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	moduleDir := filepath.Join(dir, "modules", "app")
	writeProductionValidationFile(t, dir, "go.work", "go 1.23\n")
	writeProductionValidationFile(t, moduleDir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, moduleDir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)
	writeProductionValidationFile(t, dir, "architecture/base/legacy_resource_sources.yaml", `version: v1
kind: legacy_resource_source_baseline
entries:
  - modules/app/internal/domain/comment/entity.go
`)

	violations := validateResourceSources(moduleDir, "architecture/base/legacy_resource_sources.yaml")
	if len(violations) != 0 {
		t.Fatalf("expected no resource source violations, got %#v", violations)
	}
}

func TestValidateResourceSourcesCommandDiscoversDefaultBaseline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	moduleDir := filepath.Join(dir, "modules", "app")
	writeProductionValidationFile(t, dir, "go.work", "go 1.23\n")
	writeProductionValidationFile(t, moduleDir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, moduleDir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)
	writeProductionValidationFile(t, dir, "architecture/base/legacy_resource_sources.yaml", `version: v1
kind: legacy_resource_source_baseline
entries:
  - modules/app/internal/domain/comment/entity.go
`)

	if err := validateResourceSourcesWithOptions(moduleDir, "", false); err != nil {
		t.Fatalf("expected default baseline discovery to pass, got %v", err)
	}
}

func TestValidateResourceSourcesRejectsStaleBaselineEntries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	moduleDir := filepath.Join(dir, "modules", "app")
	writeProductionValidationFile(t, dir, "go.work", "go 1.23\n")
	writeProductionValidationFile(t, moduleDir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "architecture/base/legacy_resource_sources.yaml", `version: v1
kind: legacy_resource_source_baseline
entries:
  - modules/app/internal/domain/comment/entity.go
`)

	violations := validateResourceSources(moduleDir, "architecture/base/legacy_resource_sources.yaml")
	assertValidationCode(t, violations, basevalidation.CodeResourceSourceBaselineStale)
}

func TestValidateResourceSourcesRootIgnoresModuleBaselineEntries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	writeProductionValidationFile(t, dir, "go.work", "go 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/user/entity.go", `package user

type User struct{}
`)
	writeProductionValidationFile(t, dir, "architecture/base/legacy_resource_sources.yaml", `version: v1
kind: legacy_resource_source_baseline
entries:
  - internal/domain/user/entity.go
  - modules/app/internal/domain/comment/entity.go
`)

	violations := validateResourceSources(dir, "architecture/base/legacy_resource_sources.yaml")
	if len(violations) != 0 {
		t.Fatalf("expected no resource source violations, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresSwaggerContractWhenDocsExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "docs/docs.go", `package docs

type spec struct{}

func (spec) ReadDoc() string { return "{}" }

var SwaggerInfo spec
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	module := Module{}
	resources := module.Resources()

	basecontract.TestModuleContract(t, module)
	if len(resources) > 0 {
		basecontract.TestResourceContracts(t, resources)
	}
	basecontract.TestTenantContract(t, resources)
	router, err := httpapi.NewRouter()
	if err != nil {
		t.Fatalf("build HTTP router: %v", err)
	}
	basecontract.TestHTTPContract(t, router)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationCode(t, violations, "module_contract.test_missing")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/docs"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:              Module{},
		SwaggerArtifactPath: "docs/swagger.json",
		SwaggerArtifact:     docs.SwaggerInfo.ReadDoc(),
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after swagger test: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after swagger test, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresHTTPContractForRouters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	module := Module{}
	resources := module.Resources()

	basecontract.TestModuleContract(t, module)
	basecontract.TestResourceContracts(t, resources)
	basecontract.TestTenantContract(t, resources)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must call basecontract.TestStandardModuleContracts or a standard basecontract.TestStandard*ModuleContracts helper")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	module := Module{}
	resources := module.Resources()

	basecontract.TestModuleContract(t, module)
	basecontract.TestResourceContracts(t, resources)
	basecontract.TestTenantContract(t, resources)
	// base:allow-missing-http-contract
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after marker: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "TestHTTPContract") {
			t.Fatalf("expected marker to suppress HTTP contract violation, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresStandardModuleContractsInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "other_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestOtherContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must call basecontract.TestStandardModuleContracts or a standard basecontract.TestStandard*ModuleContracts helper")
}

func TestValidateModuleContractRejectsExtraRootRuntimeFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	module := Module{}
	resources := module.Resources()

	basecontract.TestModuleContract(t, module)
	basecontract.TestResourceContracts(t, resources)
	basecontract.TestTenantContract(t, resources)
}
`)
	writeProductionValidationFile(t, dir, "hooks.go", `package app

type ProductHooks struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module root package must expose only the Module entry point; move hooks, custom endpoints, and business code under internal/")

	if err := os.Remove(filepath.Join(dir, "hooks.go")); err != nil {
		t.Fatalf("remove root hooks: %v", err)
	}
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after moving hook: %v", err)
	}
	for _, violation := range violations {
		if violation.Message == "module root package must expose only the Module entry point; move hooks, custom endpoints, and business code under internal/" {
			t.Fatalf("expected hook under internal/usecase to satisfy root surface contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresBaseHTTPBootstrap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", httpapi.NewRouter()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler {
	return http.NewServeMux()
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "HTTP router must be constructed through base httpx router helpers")
	assertValidationMessage(t, violations, "HTTP router must enable the base /healthz route with RouterConfig{Health: true}")

	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

func NewRouter() (http.Handler, error) {
	return httpx.NewHTTPMux(httpx.RouterConfig{Health: true})
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after router fix: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after router fix, got %#v", violations)
	}
}

func TestValidateModuleContractRejectsModuleLocalHealthRoute(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

func NewRouter() (http.Handler, error) {
	r, err := httpx.NewHTTPMux(httpx.RouterConfig{Health: true})
	if err != nil {
		return nil, err
	}
	r.HandleFunc("/healthz", func(http.ResponseWriter, *http.Request) {})
	return r, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/handlers/health.go", `package handlers

type HealthHandler struct{}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/handlers/health_handler.go", `package handlers

type LegacyHealthHandler struct{}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{
		Name: "Health",
		Method: "GET",
		Path: "/healthz",
	}}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module-local health handlers are forbidden; use httpx.NewGinRouter with RouterConfig{Health: true}")
	assertValidationMessage(t, violations, "module-local /healthz routes are forbidden; use the base httpx health route")
	assertValidationMessage(t, violations, "module-local /healthz route metadata is forbidden; use httpx.HealthRoute")
}

func TestValidateModuleContractRequiresTypedRouteMetadataValidator(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{Name: "Ping", Method: "GET", Path: "/v1/ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass basecontract.TestRouteMetadataContract through basecontract.TestStandardModuleContracts")
	assertValidationMessage(t, violations, "modules that expose typed Routes() must publish that metadata through Module.Register via App.RegisterRouteSet or App.RegisterRouteRuntime")
	assertValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after route validator: %v", err)
	}
	assertValidationMessage(t, violations, "modules that expose typed Routes() must publish that metadata through Module.Register via App.RegisterRouteSet or App.RegisterRouteRuntime")
	assertValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")

	writeProductionValidationFile(t, dir, "internal/api/httpapi/public.go", `package httpapi

import "github.com/gin-gonic/gin"

type PublicHandler struct{}

func newPublicHandler() *PublicHandler { return &PublicHandler{} }

func (h *PublicHandler) List(*gin.Context) {}
`)
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{Health: true}, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return migrationFS{} }

type migrationFS struct{}
func (migrationFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		RouteSetNames: basecontract.StandardRouteRuntimeSetNames("runtime", false),
		HTTPHandler: httpapi.NewRouter(),
		RouteValidators: basecontract.StandardRouteRuntimeValidators(httpapi.Routes()),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after route set names: %v", err)
	}
	assertNoValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")

	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

func NewRouter() (http.Handler, error) {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{Health: true})
	if err != nil {
		return nil, err
	}
	if err := httpx.RegisterRoutes(router, Deps{}, Routes()); err != nil {
		return nil, err
	}
	return router, nil
}
`)
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{Health: true}, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after route registration: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after route registration, got %#v", violations)
	}

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.StandardRouteRuntimeSetNames("runtime", false),
		HTTPHandler:   httpapi.NewRouter(),
		RouteValidators: basecontract.StandardRouteRuntimeValidators(httpapi.Routes()),
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after route set names: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "TestRouteMetadataContract") ||
			strings.Contains(violation.Message, "RouteSetNames") ||
			strings.Contains(violation.Message, "httpx.RegisterRoutes") ||
			strings.Contains(violation.Message, "publish that metadata through Module.Register") {
			t.Fatalf("expected route validator to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresRouteMetadataValidatorInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{Name: "Ping", Method: "GET", Path: "/v1/ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "other_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestOtherContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass basecontract.TestRouteMetadataContract through basecontract.TestStandardModuleContracts")
}

func TestValidateModuleContractRequiresRepositoryValidatorsInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{Name: "comment"}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/domain_repository.gen.go", generatedTestHeader("comment")+`

var RepositorySpec = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen_test.go", generatedTestHeader("comment")+`

func TestRepositorySpecContract() {
	basecontract.TestRepositoryContract(t, func() error {
		return repository.ValidateSpecContract(RepositorySpec)
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/registry.gen.go", generatedTestHeader("resources")+`
import (
	"github.com/irovee/starter-base/basecontract"
	"github.com/irovee/starter-base/basemetadata"
)

var All = []basemetadata.ResourceDefinition{{Name: "comment"}}

func RepositoryValidators() []basecontract.RepositorySpecValidator { return nil }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass RepositoryValidators through basecontract.TestStandardModuleContracts when generated repository specs exist")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/domain/resources"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:               Module{},
		RepositoryValidators: resources.RepositoryValidators(),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after repository validator fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module_contract_test.go must pass RepositoryValidators through basecontract.TestStandardModuleContracts when generated repository specs exist")
}

func TestValidateModuleContractRequiresGeneratedRepositoryValidatorHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/domain/resources"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RepositoryValidators: []basecontract.RepositorySpecValidator{
			func() error { return nil },
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{Name: "comment"}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/domain_repository.gen.go", generatedTestHeader("comment")+`

var RepositorySpec = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen_test.go", generatedTestHeader("comment")+`

func TestRepositorySpecContract() {
	basecontract.TestRepositoryContract(t, func() error {
		return repository.ValidateSpecContract(RepositorySpec)
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/registry.gen.go", generatedTestHeader("resources")+`
import (
	"github.com/irovee/starter-base/basecontract"
	"github.com/irovee/starter-base/basemetadata"
)

var All = []basemetadata.ResourceDefinition{{Name: "comment"}}

func RepositoryValidators() []basecontract.RepositorySpecValidator { return nil }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use generated resources.RepositoryValidators() when the module exposes the generated internal/domain/resources registry")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/domain/resources"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:               Module{},
		RepositoryValidators: resources.RepositoryValidators(),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after generated helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module_contract_test.go must use generated resources.RepositoryValidators() when the module exposes the generated internal/domain/resources registry")
}

func TestValidateModuleContractRequiresRouteSetNamesInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{Name: "Ping", Method: "GET", Path: "/v1/ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "other_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestOtherContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: []string{"route-metadata"},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass RouteSetNames through basecontract.TestStandardModuleContracts when Module.Register publishes route sets")
}

func TestValidateModuleContractRequiresStandardRouteSetNamesHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			basecontract.RouteMetadataValidator(httpapi.Routes()),
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.StandardRouteMetadataSetNames(...) when Module.Register publishes standard route metadata through app.RegisterRouteMetadata(httpapi.Routes(), ...)")
}

func TestValidateModuleContractRequiresStandardRouteRuntimeSetNamesHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntimeWithDefaultReadiness("runtime", httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   []string{"runtime"},
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.StandardRouteRuntimeSetNames(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntime(...), app.RegisterStandardRouteRuntimeWithSwagger(...), or the default-readiness helper family")
}

func TestValidateModuleContractAllowsStandardRouteRuntimeSetNamesHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("app", true),
		RouteValidators: basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntimeSetNames") {
			t.Fatalf("expected standard route runtime set names helper to satisfy route-set contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresStandardRouteRuntimeValidatorsHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		HTTPHandler:     basecontract.RegisteredHTTPHandler(t, Module{}),
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("runtime", false),
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntimeValidators") {
			t.Fatalf("expected generic standard route validators to satisfy published runtime helper path, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresStandardRouteRuntimeValidatorsWithDocsSwaggerHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		HTTPHandler:     basecontract.RegisteredHTTPHandler(t, Module{}),
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("app", true),
		RouteValidators: basecontract.StandardRouteValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntimeValidatorsWithDocsSwagger") {
			t.Fatalf("expected generic standard route validators with docs swagger to satisfy published runtime helper path, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsStandardRouteRuntimeValidatorsHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("runtime", true),
		RouteValidators: basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntimeValidators") {
			t.Fatalf("expected standard route runtime validators helpers to satisfy route validator contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsStandardRuntimeModuleContractTestHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(t,
		Module{},
		"runtime",
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
		basecontract.WithRegisteredHTTPHandler(t, Module{}),
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntime") || strings.Contains(violation.Message, "must pass HTTPHandler") {
			t.Fatalf("expected standard runtime module-contract test helper to satisfy route runtime contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsStandardPublishedRuntimeModuleContractTestHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
		basecontract.WithRegisteredHTTPHandler(t, Module{}),
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteRuntime") || strings.Contains(violation.Message, "must pass HTTPHandler") {
			t.Fatalf("expected standard published runtime module-contract helper to satisfy route runtime contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresSwaggerRouteMetadataValidator(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(outDir string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass basecontract.TestSwaggerRouteMetadataContract through basecontract.TestStandardModuleContracts whenever SwaggerRoutes are exposed")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestSwaggerRouteMetadataContract(tb, httpapi.SwaggerRoutes("docs"))
			},
		},
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after Swagger route validator: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "TestSwaggerRouteMetadataContract") {
			t.Fatalf("expected Swagger route validator to satisfy route metadata contract, got %#v", violations)
		}
	}

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			basecontract.SwaggerRouteMetadataValidatorWithDocs(httpapi.SwaggerRoutes),
		},
	})
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after Swagger docs helper validator: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "TestSwaggerRouteMetadataContract") {
			t.Fatalf("expected Swagger docs helper validator to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresStandardRouteMetadataValidatorsWithDocsSwaggerHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.StandardRouteMetadataSetNames(true),
		RouteValidators: []basecontract.ContractValidator{
			basecontract.RouteMetadataValidator(httpapi.Routes()),
			basecontract.SwaggerRouteMetadataValidator(httpapi.SwaggerRoutes("docs")),
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(..., httpapi.SwaggerRoutes), app.RegisterStandardRouteMetadataWithSwagger(...), app.RegisterStandardRouteMetadataWithDocsSwagger(...), or app.RegisterRouteMetadata(httpapi.Routes(), ...)")
}

func TestValidateModuleContractAllowsStandardRouteMetadataValidatorsWithDocsSwaggerHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(true),
		RouteValidators: basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteMetadataValidators") {
			t.Fatalf("expected docs swagger standard route validators helper to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresStandardRouteMetadataValidatorsHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(false),
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.StandardRouteMetadataValidators(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(...) or app.RegisterRouteMetadata(httpapi.Routes(), nil)")
}

func TestValidateModuleAllowsStandardRouteMetadataValidatorsHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(true),
		RouteValidators: basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteMetadataValidators") {
			t.Fatalf("expected standard route metadata validator helpers to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsStandardMetadataModuleContractTestHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteMetadata") {
			t.Fatalf("expected standard metadata module-contract test helper to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsStandardPublishedMetadataModuleContractTestHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "StandardRouteMetadata") {
			t.Fatalf("expected standard published metadata module-contract helper to satisfy route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsGeneratedResourceModuleContractTestHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestGeneratedResourceModuleContracts(t, Module{}, "{\"paths\":{}}")
}
`)
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{"paths":{}}`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "SwaggerArtifact") || strings.Contains(violation.Message, "TestStandardModuleContracts") {
			t.Fatalf("expected generated resource module-contract helper to satisfy standard module contract requirements, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresSwaggerRouteMetadataPublication(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(outDir string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestSwaggerRouteMetadataContract(tb, httpapi.SwaggerRoutes("docs"))
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules that expose SwaggerRoutes() must publish that metadata through Module.Register via App.RegisterRouteSet")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteSet("swagger-route-metadata", httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.SwaggerRouteSetNames(),
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestSwaggerRouteMetadataContract(tb, httpapi.SwaggerRoutes("docs"))
			},
		},
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after swagger route registration: %v", err)
	}
	assertNoValidationMessage(t, violations, "modules that expose SwaggerRoutes() must publish that metadata through Module.Register via App.RegisterRouteSet")
}

func TestValidateModuleContractRequiresSwaggerRouteSetNamesHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: []string{"swagger-route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			basecontract.SwaggerRouteMetadataValidatorWithDocs(httpapi.SwaggerRoutes),
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.SwaggerRouteSetNames(...) when Module.Register publishes Swagger-only route metadata through app.RegisterSwaggerRouteMetadata(...) or App.RegisterRouteSet(\"swagger-route-metadata\", ...)")
}

func TestValidateModuleContractRejectsPlaceholderSwaggerRoutes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		returnStmt string
	}{
		{name: "nil", returnStmt: "return nil"},
		{name: "empty slice", returnStmt: "return []swaggerparams.RouteConfig{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "modules", "app")
			writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
			writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteSet("swagger-route-metadata", httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
			writeProductionValidationFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(outDir string) []swaggerparams.RouteConfig {
	`+tc.returnStmt+`
}
`)
			writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: []string{"swagger-route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestSwaggerRouteMetadataContract(tb, httpapi.SwaggerRoutes("docs"))
			},
		},
	})
}
`)

			violations, err := validateModuleContract(dir)
			if err != nil {
				t.Fatalf("validate module contract: %v", err)
			}
			assertValidationMessage(t, violations, "SwaggerRoutes() must publish real route metadata; placeholder nil or empty route slices are forbidden")
		})
	}
}

func TestValidateModuleContractRequiresSwaggerRouteMetadataValidatorWhenTypedRoutesAlsoExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{Name: "Ping", Method: "GET", Path: "/v1/ping"}}
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(outDir string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass basecontract.TestSwaggerRouteMetadataContract through basecontract.TestStandardModuleContracts whenever SwaggerRoutes are exposed")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
			func(tb testing.TB) {
				basecontract.TestSwaggerRouteMetadataContract(tb, httpapi.SwaggerRoutes("docs"))
			},
		},
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after mixed route validators: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "TestSwaggerRouteMetadataContract") {
			t.Fatalf("expected Swagger route validator to satisfy mixed route metadata contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresHTTPHandlerForZeroArgRouter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass HTTPHandler when internal/api/httpapi.NewRouter is constructible without module dependencies")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after HTTP handler fix: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "must pass HTTPHandler") {
			t.Fatalf("expected HTTPHandler to satisfy zero-arg router contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresZeroDependencyRouterPublicationThroughRegister(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(),
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules with zero-dependency internal/api/httpapi.NewRouter must publish that HTTP surface through Module.Register via App.RegisterHTTPHandler, App.RegisterRouteSet, or App.RegisterRouteRuntime")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"
	"net/http"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after register fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "modules with zero-dependency internal/api/httpapi.NewRouter must publish that HTTP surface through Module.Register via App.RegisterHTTPHandler, App.RegisterRouteSet, or App.RegisterRouteRuntime")
}

func TestValidateModuleContractRequiresRegisteredHTTPHandlerCoverageForDirectHTTPPublication(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"
	"net/http"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(),
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after registered handler fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()")
}

func TestValidateModuleContractRejectsDuplicatedRegisteredHTTPHandlerHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"
	"net/http"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basecontract"
	"net/http"
	"testing"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: registeredHTTPHandler(t),
	})
}

func registeredHTTPHandler(t testing.TB) http.Handler {
	t.Helper()
	app := base.NewApp(base.Config{Name: "contract-test"})
	if err := app.Register(Module{}); err != nil {
		t.Fatalf("register module: %v", err)
	}
	return app.HTTPHandler()
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must use basecontract.RegisteredHTTPHandler(...) instead of duplicating the registered app HTTP helper locally")
}

func TestValidateModuleContractRequiresRegisteredHTTPHandlerCoverageForZeroDependencyRouteRuntime(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{
		Health: true,
		Readiness: map[string]base.HealthCheck{
			"self": func(context.Context) error { return nil },
		},
	}, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type RouteDef = httpx.RouteDef[struct{}]

func Routes() []RouteDef {
	return []RouteDef{
		{
			Name:    "Ping",
			Method:  http.MethodGet,
			Path:    "/v1/app:ping",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc: swaggerparams.RouteDoc{
				Tag:          "app",
				Summary:      "Ping",
				ResponseType: "map[string]any",
			},
		},
	}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: nil,
		RouteSetNames: []string{
			"runtime",
		},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: basecontract.RegisteredHTTPHandler(t, Module{}),
		RouteSetNames: []string{
			"runtime",
		},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after registered handler fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()")
}

func TestValidateModuleContractAllowsGeneratedPublishedRegisteredHTTPCoverageHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	return app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness("runtime", httpapi.Routes(), httpapi.SwaggerRoutes)
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type RouteDef = httpx.RouteDef[struct{}]

func Routes() []RouteDef {
	return []RouteDef{
		{
			Name:    "Ping",
			Method:  http.MethodGet,
			Path:    "/v1/app:ping",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc: swaggerparams.RouteDoc{
				Tag:          "app",
				Summary:      "Ping",
				ResponseType: "map[string]any",
			},
		},
	}
}

func SwaggerRoutes(string) []swaggerparams.RouteConfig { return nil }
`)
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{}`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
		"{}",
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()")
}

func TestValidateModuleContractAllowsHTTPAPIImportForRouteMetadataWithoutRouterCoverage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	_ = httpapi.Routes
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "module_contract_test.go must pass HTTPHandler when it imports internal/api/httpapi") {
			t.Fatalf("expected imported httpapi route metadata wiring to stay valid without direct HTTPHandler, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRejectsDependencyAwareRouterCoverageInModuleContractTest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(deps Deps) http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(httpapi.Deps{}),
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must not construct dependency-aware internal/api/httpapi.NewRouter; omit HTTPHandler and let basecontract.TestStandardModuleContracts fall back to base-owned app HTTP coverage unless Module.Register publishes zero-dependency HTTP")
}

func TestValidateModuleContractRequiresHTTPHandlerInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	_ = httpapi.NewRouter
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "other_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestOtherContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(),
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass HTTPHandler when internal/api/httpapi.NewRouter is constructible without module dependencies")
}

func TestValidateModuleContractRequiresRouteRuntimeForZeroDependencyTypedRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"
	"net/http"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

func NewRouter() http.Handler { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:      Module{},
		HTTPHandler: httpapi.NewRouter(),
		RouteValidators: []basecontract.ContractValidator{
			func(testing.TB) { _ = httpapi.Routes() },
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules with zero-dependency typed Routes() must publish runtime through App.RegisterRouteRuntime")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{Health: true}, nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after route-runtime fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "modules with zero-dependency typed Routes() must publish runtime through App.RegisterRouteRuntime")
}

func TestValidateModuleContractRejectsRouteMetadataOnlyPublicationForZeroDependencyTypedRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(testing.TB) { _ = httpapi.Routes() },
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules with zero-dependency typed Routes() must publish runtime through App.RegisterRouteRuntime")
}

func TestValidateModuleContractRejectsLocalRouteRegistrationHelpersOnceTypedRoutesExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	return app.RegisterRouteMetadata(httpapi.Routes(), nil)
}
func (Module) Migrations() fs.FS { return migrationFS{} }

type migrationFS struct{}
func (migrationFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

func NewRouter() http.Handler {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{Health: true})
	if err != nil {
		panic(err)
	}
	if err := httpx.RegisterRoutes(router, routeHandlerSet{}, Routes()); err != nil {
		panic(err)
	}
	return router
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type routeHandlerSet struct{ public *PublicHandler }
type RouteDef = httpx.RouteDef[routeHandlerSet]

func Routes() []RouteDef {
	return []RouteDef{{
		Name: "PublicList",
		Method: http.MethodGet,
		Path: "/v1/public",
		Handler: func(deps routeHandlerSet) gin.HandlerFunc {
			return func(c *gin.Context) { deps.public.List(c) }
		},
		Doc: swaggerparams.RouteDoc{Tag: "public", Summary: "List public items", ResponseType: "dto.PublicListResponse"},
	}}
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/public.go", `package httpapi

import "github.com/gin-gonic/gin"

type PublicHandler struct{}

func registerPublicRoutes(group gin.IRoutes) {
	h := &PublicHandler{}
	group.GET("/public", h.List)
}

func (h *PublicHandler) List(*gin.Context) {}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules with typed Routes() must not keep local registerXRoutes helpers that wire custom handler methods; move those routes into Routes() metadata")
}

func TestValidateModuleContractRejectsRouteRegistrarCallbacksOnceTypedRoutesExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{
		Name: "Ping",
		Method: http.MethodGet,
		Path: "/v1/ping",
		Handler: func(Deps) gin.HandlerFunc { return func(*gin.Context) {} },
		Doc: swaggerparams.RouteDoc{Tag: "ping", Summary: "Ping", ResponseType: "map[string]any"},
	}}
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

type EducationRoutesRegistrar func(*gin.Engine) error

type Deps struct {
	RegisterEducationRoutes EducationRoutesRegistrar
}

func NewRouter(deps Deps) (*gin.Engine, error) {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{
		Health: true,
		Readiness: map[string]httpx.HealthCheck{
			"app": func(context.Context) error { return nil },
		},
	})
	if err != nil {
		return nil, err
	}
	if deps.RegisterEducationRoutes != nil {
		if err := deps.RegisterEducationRoutes(router); err != nil {
			return nil, err
		}
	}
	return router, nil
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	router, err := httpapi.NewRouter(httpapi.Deps{})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		HTTPHandler:   router,
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules with typed Routes() must not keep RegisterXRoutes registrar callbacks in router deps; runtime must consume Routes() directly")
}

func TestValidateModuleContractRejectsTypedRoutesNotConsumedByRouter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{
		Name: "Ping",
		Method: http.MethodGet,
		Path: "/v1/ping",
		Handler: func(Deps) gin.HandlerFunc { return func(*gin.Context) {} },
		Doc: swaggerparams.RouteDoc{Tag: "ping", Summary: "Ping", ResponseType: "map[string]any"},
	}}
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/helper.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func helperUsesRoutes() {
	_ = httpx.ValidateRouteMetadataSet(Routes())
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

func NewRouter() (http.Handler, error) {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{Health: true})
	if err != nil {
		return nil, err
	}
	router.GET("/v1/ping", func(*gin.Context) {})
	return router, nil
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	router, err := httpapi.NewRouter()
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		HTTPHandler:   router,
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")
}

func TestValidateModuleContractRequiresSwaggerArtifactWhenDocsExist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{}`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass SwaggerArtifact when the module ships generated Swagger docs")

	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

type swaggerSpec struct{}

func (swaggerSpec) ReadDoc() string { return "{}" }

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:              Module{},
		SwaggerArtifactPath: "docs/swagger.json",
		SwaggerArtifact:     swaggerSpec{}.ReadDoc(),
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after SwaggerArtifact fix: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "must pass SwaggerArtifact") {
			t.Fatalf("expected SwaggerArtifact to satisfy module contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresSwaggerArtifactInModuleContractTestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{}`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "other_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

type swaggerSpec struct{}

func (swaggerSpec) ReadDoc() string { return "{}" }

func TestOtherContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		SwaggerArtifact: swaggerSpec{}.ReadDoc(),
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module_contract_test.go must pass SwaggerArtifact when the module ships generated Swagger docs")
}

func TestValidateModuleContractAllowsTypedRoutesConsumedByGroupedRouter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	return app.RegisterRouteMetadata(httpapi.Routes(), nil)
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

type Deps struct{}

func NewRouter() (http.Handler, error) {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{Health: true, Readiness: map[string]httpx.HealthCheck{"app": nil}, AccessLogs: true, EnableSecurity: true})
	if err != nil {
		return nil, err
	}
	if _, err := httpx.RegisterGroupedRoutes(router, "/v1", Deps{}, Routes()); err != nil {
		return nil, err
	}
	return router, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{
		Name:   "Ping",
		Method: http.MethodGet,
		Path:   "/v1/ping",
		Handler: func(Deps) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusNoContent) }
		},
		Doc: swaggerparams.RouteDoc{Tag: "app", Summary: "Ping", ResponseType: "map[string]any"},
	}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	router, err := httpapi.NewRouter()
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		HTTPHandler:   router,
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")
}

func TestValidateModuleContractAllowsTypedRoutesConsumedByGroupedRouterAndCRUDBindings(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	return app.RegisterRouteMetadata(httpapi.Routes(), nil)
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

type Deps struct{}

func NewRouter() (http.Handler, error) {
	router, err := httpx.NewGinRouter(httpx.RouterConfig{Health: true, Readiness: map[string]httpx.HealthCheck{"app": nil}, AccessLogs: true, EnableSecurity: true})
	if err != nil {
		return nil, err
	}
	if _, err := httpx.RegisterGroupedRoutesAndCRUDBindings(router, "/v1", Deps{}, Routes(), []httpx.CRUDRouteBinding{
		{
			Path: "/widgets",
			Handlers: httpx.CRUDHandlers[struct{}]{
				List: func(struct{}) gin.HandlerFunc {
					return func(c *gin.Context) { c.Status(http.StatusNoContent) }
				},
			},
		},
	}); err != nil {
		return nil, err
	}
	return router, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{
		Name:   "Ping",
		Method: http.MethodGet,
		Path:   "/v1/ping",
		Handler: func(Deps) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusNoContent) }
		},
		Doc: swaggerparams.RouteDoc{Tag: "app", Summary: "Ping", ResponseType: "map[string]any"},
	}}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	router, err := httpapi.NewRouter()
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		HTTPHandler:   router,
		RouteSetNames: []string{"route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime")
}

func TestValidateModuleContractRequiresGeneratedResourceRegistryPerResourceDefinition(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/domain/resources"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedTestHeader("comment")+`

var ResourceDefinition = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment")+`

func TestResourceQueryContract() {
	querytest.AssertListContract()
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/all.gen.go", generatedTestHeader("resources")+`

import "github.com/irovee/starter-base/basemetadata"

var All []basemetadata.ResourceDefinition
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "resource definitions (1) must match generated resource registries (0)")

	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after resource registry fix: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "must match generated resource registries") {
			t.Fatalf("expected generated resource registry to satisfy module contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractAllowsSwaggerOnlyTypedRoutesWithoutRuntimeRegistration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

type Deps struct{}
type RouteDef = httpx.RouteDef[Deps]

func Routes() []RouteDef {
	return []RouteDef{{Name: "Ping", Method: "GET", Path: "/v1/ping", Handler: noopHandler}}
}

func noopHandler(Deps) gin.HandlerFunc {
	return func(*gin.Context) {}
}
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"example.com/app/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				basecontract.TestRouteMetadataContract(tb, httpapi.Routes())
			},
		},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "httpx.RegisterRoutes") {
			t.Fatalf("expected Swagger-only typed routes to skip runtime registration contract, got %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresBaseRuntimeBootstrap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/config"
)

type App struct {
	Config config.Config
	Server *http.Server
}

func NewApp() (*App, error) {
	cfg := config.Config{}
	router := http.NewServeMux()
	return &App{Config: cfg, Server: httpx.NewServer(cfg.HTTP, router)}, nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap App must alias httpx.Runtime[config.Config] instead of redefining server runtime fields")
	assertValidationMessage(t, violations, "module bootstrap must expose type App = httpx.Runtime[config.Config]")
	assertValidationMessage(t, violations, "module bootstrap must construct HTTP runtime through httpx.NewRuntime")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	router := http.NewServeMux()
	return httpx.NewRuntime(cfg, cfg.HTTP, router), nil
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after runtime fix: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after runtime fix, got %#v", violations)
	}
}

func TestValidateModuleContractRequiresBaseServerEntrypoint(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
	`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

func main() {}
`)
	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must delegate lifecycle to base.NewApp(base.Config{...}) + app.Register(module), then either app.UseRegisteredHTTPServer(...) + app.Run(), or one of the base/basedb helper paths (base.RunModuleRuntime, base.RunLoadedRegisteredHTTPModule, base.RunLoadedStandardRegisteredHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithRouter, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter, basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule, or basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule)")
}

func TestValidateModuleContractRejectsEmptyBootstrapAuxPlaceholder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]
type appHookedAux struct{}

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (appHookedAux, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return appHookedAux{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, _ appHookedAux, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) (httpapi.RouterOptions, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			_ = hookedHandlers
			return httpapi.RouterOptions{}, nil
		},
		httpapi.NewRouterWithOptions,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type RouterOptions struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouterWithOptions(RouterOptions) http.Handler { return http.NewServeMux() }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap empty aux placeholders must use anonymous struct{} instead of a named Aux type")
}

func TestValidateModuleContractRejectsBootstrapAuxWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

type appHookedAux struct {
	CartCommandUseCase any
}

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (appHookedAux, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return appHookedAux{CartCommandUseCase: struct{}{}}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, aux appHookedAux, generatedHookedHandlers httpapi.GeneratedHookedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			_ = generatedHookedHandlers
			_ = aux
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(Deps) http.Handler { return http.NewServeMux() }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap named Aux wrapper structs must use httpapi.Deps for carried route deps instead of a module-local Aux type")
}

func TestValidateModuleContractAllowsAnonymousBootstrapAuxPlaceholder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (struct{}, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return struct{}{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, _ struct{}, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) (httpapi.RouterOptions, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			_ = hookedHandlers
			return httpapi.RouterOptions{}, nil
		},
		httpapi.NewRouterWithOptions,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type RouterOptions struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouterWithOptions(RouterOptions) http.Handler { return http.NewServeMux() }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap empty aux placeholders must use anonymous struct{} instead of a named Aux type")
}

func TestValidateModuleContractRequiresBaseServerEntrypointVariants(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import "log"

func main() {
	app, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := app.Server.ListenAndServe(); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must not call ListenAndServe directly; use a base runtime helper")
	assertValidationMessage(t, violations, "module server entrypoint must delegate lifecycle to base.NewApp(base.Config{...}) + app.Register(module), then either app.UseRegisteredHTTPServer(...) + app.Run(), or one of the base/basedb helper paths (base.RunModuleRuntime, base.RunLoadedRegisteredHTTPModule, base.RunLoadedStandardRegisteredHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithRouter, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter, basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule, or basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule)")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := httpx.RunServerWithSignals("app", runtimeApp.Server, runtimeApp.Config.HTTP.ShutdownTimeout); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract for direct httpx lifecycle: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must not call httpx.RunServerWithSignals directly; use a base runtime helper")
	assertValidationMessage(t, violations, "module server entrypoint must delegate lifecycle to base.NewApp(base.Config{...}) + app.Register(module), then either app.UseRegisteredHTTPServer(...) + app.Run(), or one of the base/basedb helper paths (base.RunModuleRuntime, base.RunLoadedRegisteredHTTPModule, base.RunLoadedStandardRegisteredHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithRouter, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter, basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule, or basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule)")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/app"
	"example.com/app/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunRegisteredRuntime(runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
	_ = module.Module{}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract for redundant module import: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must not call base.RunRegisteredRuntime directly; use base.RunModuleRuntime(module.Module{}, runtimeApp)")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	"example.com/app/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunRegisteredRuntime(runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after base runtime fix: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must not call base.RunRegisteredRuntime directly; use base.RunModuleRuntime(module.Module{}, runtimeApp)")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/app"
	"example.com/app/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after canonical runtime fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module server entrypoint must construct bootstrap.NewApp explicitly and pass the runtime to base.RunModuleRuntime")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/app"
	"example.com/app/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after bootstrapped runtime fix: %v", err)
	}
	assertValidationMessage(t, violations, "module server entrypoint must construct bootstrap.NewApp explicitly and pass the runtime to base.RunModuleRuntime")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after generated crud runtime helper fix: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no module contract violations after generated crud runtime helper fix, got %#v", violations)
	}
}

func TestValidateModuleContractRejectsZeroDependencyHTTPBootstrapPassthrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "payment")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/payment\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package payment

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "payment" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return app.RegisterHTTPHandler("router", httpapi.NewRouter()) }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package payment

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	"example.com/payment"
	"example.com/payment/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return base.NewLoadedRegisteredHTTPRuntime(
		payment.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		nil,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "zero-dependency HTTP modules should call base.NewApp(...)+app.Register(...)+app.Run(...) from cmd/server instead of keeping an internal/bootstrap passthrough")
}

func TestValidateModuleContractRejectsOpenCodedStandardPostgresRouterRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "routerapp")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/routerapp\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package routerapp

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "routerapp" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package routerapp

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "example.com/routerapp"
	"example.com/routerapp/internal/api/httpapi"
	"example.com/routerapp/internal/config"
)

func main() {
	runtimeApp, err := basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(config.Config, any) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard Postgres router modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithRouter from cmd/server instead of open-coding NewLoadedStandardModulePostgresRuntimeWithRouter plus base.RunModuleRuntime")
}

func TestValidateModuleContractRejectsOpenCodedStandardRegisteredPreparedGeneratedCRUDRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "authapp")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/authapp\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package authapp

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "authapp" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package authapp

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "example.com/authapp"
	"example.com/authapp/internal/config"
)

type generated struct{}
type deps struct{}

func main() {
	runtimeApp, err := basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(
		module.Module{},
		config.Load,
		func(any) (generated, error) { return generated{}, nil },
		func(*base.App, config.Config, any) (deps, error) { return deps{}, nil },
		func(deps, config.Config) http.Handler { return http.NewServeMux() },
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard registered prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime")
}

func TestValidateModuleContractRejectsOpenCodedStandardPreparedGeneratedHookedCRUDRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "hookapp")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/hookapp\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package hookapp

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "hookapp" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package hookapp

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "example.com/hookapp"
	"example.com/hookapp/internal/config"
)

type generated struct{}
type deps struct{}
type hooks struct{}
type hooked struct{}

func main() {
	runtimeApp, err := basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(any) (generated, error) { return generated{}, nil },
		func(config.Config, any) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(any, hooks) (hooked, error) { return hooked{}, nil },
		func(*deps, generated, hooked) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime")
}

func TestValidateModuleContractRejectsPureGeneratedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "egov")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/egov\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package egov

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "egov" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package egov

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/egov"
	"example.com/egov/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/egov"
	"example.com/egov/internal/api/httpapi"
	"example.com/egov/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	return Config{}, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(Deps) http.Handler { return http.NewServeMux() }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/egov"
	"example.com/egov/internal/api/httpapi"
	"example.com/egov/internal/config"
)

func main() {
	if err := basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper: %v", err)
	}
	assertValidationMessage(t, violations, "pure generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper without bootstrap: %v", err)
	}
	assertNoValidationMessage(t, violations, "pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough")
	assertNoValidationMessage(t, violations, "pure generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go")
}

func TestValidateModuleContractRejectsPreparedGeneratedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "agri")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/agri\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package agri

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "agri" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package agri

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/agri"
	"example.com/agri/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/agri"
	"example.com/agri/internal/api/httpapi"
	"example.com/agri/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) {
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	return Config{}, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(Deps) http.Handler { return http.NewServeMux() }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/agri"
	"example.com/agri/internal/api/httpapi"
	"example.com/agri/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper without bootstrap: %v", err)
	}
	assertNoValidationMessage(t, violations, "prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough")
	assertNoValidationMessage(t, violations, "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go")
}

func TestValidateModuleContractRejectsPreparedGeneratedCRUDPostgresBootstrapPassthroughWithRouterError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "notification")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/notification\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package notification

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "notification" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package notification

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/notification"
	"example.com/notification/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/notification"
	"example.com/notification/internal/api/httpapi"
	"example.com/notification/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	return Config{}, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated-CRUD Postgres modules with router-error constructors must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/notification"
	"example.com/notification/internal/api/httpapi"
	"example.com/notification/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule must not keep internal/bootstrap/app.go")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper without bootstrap: %v", err)
	}
	assertNoValidationMessage(t, violations, "prepared generated-CRUD Postgres modules with router-error constructors must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough")
	assertNoValidationMessage(t, violations, "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule must not keep internal/bootstrap/app.go")
}

func TestValidateModuleContractRejectsPreparedGeneratedHookedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "shopping")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/shopping\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package shopping

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "shopping" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package shopping

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/shopping"
	"example.com/shopping/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/shopping"
	"example.com/shopping/internal/api/httpapi"
	"example.com/shopping/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		httpapi.NewRouter,
	)
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	return Config{}, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers   GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough")

	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/shopping"
	"example.com/shopping/internal/api/httpapi"
	"example.com/shopping/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(_ *base.App, _ config.Config, _ *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper: %v", err)
	}
	assertValidationMessage(t, violations, "prepared generated hooked-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule must not keep internal/bootstrap/app.go")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct helper without bootstrap: %v", err)
	}
	assertNoValidationMessage(t, violations, "prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough")
	assertNoValidationMessage(t, violations, "prepared generated hooked-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule must not keep internal/bootstrap/app.go")
}

func TestValidateModuleContractRequiresRegisteredRuntimeForHookBindings(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"fmt"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("user.before_create", usecase.UserHooks{}); err != nil {
		return fmt.Errorf("register hook: %w", err)
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type UserHooks struct{}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return basedb.NewPostgresRuntime(cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(*gorm.DB) (http.Handler, error) {
		return http.NewServeMux(), nil
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that relies on RegisterHookBinding, RegisterHookBindings, or RegisterStandardCRUDHookBindings must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return basedb.NewRegisteredPostgresRuntime(module.Module{}, cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(app *base.App, db *gorm.DB) (http.Handler, error) {
		return http.NewServeMux(), nil
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after registered runtime fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that relies on RegisterHookBinding, RegisterHookBindings, or RegisterStandardCRUDHookBindings must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")
}

func TestValidateModuleContractRequiresBasePostgresRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/config"
	"example.com/app/internal/repository/postgres"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	db, err := postgres.NewDB(cfg.DB.DSN, false)
	if err != nil {
		return nil, err
	}
	_ = db
	return httpx.NewRuntime(cfg, cfg.HTTP, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that uses cfg.DB.DSN must construct runtime through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, or db.NewLoadedModulePostgresRuntime so base.App registration state is preserved")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return basedb.NewRegisteredPostgresRuntime(module.Module{}, cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(_ *base.App, db *gorm.DB) (http.Handler, error) {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after postgres runtime helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that uses cfg.DB.DSN must construct runtime through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, or db.NewLoadedModulePostgresRuntime so base.App registration state is preserved")
}

func TestValidateModuleContractRequiresGeneratedCRUDRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntime(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (http.Handler, error) {
			generatedHandlers, err := httpapi.NewGeneratedCRUDHandlers(db)
			if err != nil {
				return nil, err
			}
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = generatedHandlers
			}), nil
		},
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedCRUDHandlers(db) must use a db generated-CRUD runtime helper so base owns that bootstrap assembly step")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = db
				_ = generatedHandlers
			}), nil
		},
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedCRUDHandlers(db) must use a db generated-CRUD runtime helper so base owns that bootstrap assembly step")
}

func TestValidateModuleContractRequiresRouterRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(deps Deps) http.Handler {
	_ = deps
	return http.NewServeMux()
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntime(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (http.Handler, error) {
			_ = cfg
			_ = db
			return httpapi.NewRouter(httpapi.Deps{}), nil
		},
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that only prepares route deps then calls httpapi.NewRouter must use db.NewLoadedModulePostgresRuntimeWithRouter so base owns the final deps-to-router handoff")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after router helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that only prepares route deps then calls httpapi.NewRouter must use db.NewLoadedModulePostgresRuntimeWithRouter so base owns the final deps-to-router handoff")
}

func TestValidateModuleContractAllowsGeneratedCRUDRouterRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			return httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that uses cfg.DB.DSN must construct runtime through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, or db.NewLoadedModulePostgresRuntime so base.App registration state is preserved")
}

func TestValidateModuleContractRejectsStandardPostgresRuntimeConfigSelectorWrappers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return cfg.Env == "dev" },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard Postgres runtime config handoff must use basedb.NewLoadedStandard* helpers plus config.Config runtime methods")
}

func TestValidateModuleContractAllowsStandardPostgresRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	settings, err := basedb.LoadStandardPostgresRuntimeSettings(basedb.StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN", "DB_DSN"},
		RequireDSN:   true,
	})
	if err != nil {
		return Config{}, err
	}
	return Config{StandardPostgresRuntimeSettings: settings}, nil
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "standard Postgres runtime config handoff must use basedb.NewLoadedStandard* helpers plus config.Config runtime methods")
}

func TestValidateModuleContractRequiresStandardPostgresRuntimeSettingsEmbedding(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import "github.com/irovee/starter-base/httpx"

type DBConfig struct{ DSN string }
type Config struct {
	Env  string
	HTTP httpx.ServerConfig
	DB   DBConfig
}

func Load() (Config, error) { return Config{}, nil }
func (c Config) RuntimeHTTPConfig() httpx.ServerConfig { return c.HTTP }
func (c Config) RuntimePostgresDSN() string            { return c.DB.DSN }
func (c Config) RuntimePostgresDebug() bool            { return c.Env == "dev" }
func (c Config) RuntimePostgresRequiredHint() string   { return "APP_DB_DSN is required" }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard Postgres runtime config modules must use basedb.LoadStandardPostgresRuntimeSettings and embed basedb.StandardPostgresRuntimeSettings in internal/config/config.go")
}

func TestValidateModuleContractRejectsStandardRuntimeEnvHelperWrappers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct{}

func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import (
	basedb "github.com/irovee/starter-base/db"
	baseenv "github.com/irovee/starter-base/env"
)

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	settings, err := basedb.LoadStandardPostgresRuntimeSettings(basedb.StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN"},
		RequireDSN:   true,
	})
	if err != nil {
		return Config{}, err
	}
	return Config{StandardPostgresRuntimeSettings: settings}, nil
}

func getEnv(key, def string) string {
	return baseenv.String(key, def)
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard runtime config modules must use baseenv helpers directly instead of local env helper wrappers in internal/config/config.go")
}

func TestValidateModuleContractRequiresStandardHTTPRuntimeSettingsEmbedding(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import "github.com/irovee/starter-base/httpx"

type Config struct {
	HTTP httpx.ServerConfig
}

func Load() (Config, error) { return Config{}, nil }
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "example.com/app"
	"example.com/app/internal/config"
)

func main() {
	if err := base.RunLoadedStandardRegisteredHTTPModule(module.Module{}, config.Load, nil); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard HTTP runtime config modules must use base.LoadStandardHTTPRuntimeSettings and embed base.StandardHTTPRuntimeSettings in internal/config/config.go")
}

func TestValidateModuleContractRejectsLegacyStandardHTTPRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import base "github.com/irovee/starter-base"

type Config struct {
	base.StandardHTTPRuntimeSettings
}

func Load() (Config, error) {
	settings, err := base.LoadStandardHTTPRuntimeSettings(":8080")
	if err != nil {
		return Config{}, err
	}
	return Config{StandardHTTPRuntimeSettings: settings}, nil
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
)

func main() {
	if err := base.RunLoadedRegisteredHTTPModule(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		nil,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard HTTP runtime modules must call base.RunLoadedStandardRegisteredHTTPModule instead of base.RunLoadedRegisteredHTTPModule")
}

func TestValidateModuleContractRejectsOldGeneratedCRUDRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "generated CRUD router bootstrap that only carries generatedHandlers into route deps must use the prepared generated-CRUD router helper path")
}

func TestValidateModuleAllowsPreparedGeneratedCRUDRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		basedb.BindGeneratedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "generated CRUD router bootstrap that only carries generatedHandlers into route deps must use the prepared generated-CRUD router helper path")
}

func TestValidateModuleContractRejectsStandardGeneratedCRUDBinderWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard generated CRUD binder closures must use basedb.BindGeneratedCRUDHandlers")
}

func TestValidateModuleContractRejectsOldGeneratedValidatedRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct {
	GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(any, GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, deps httpapi.Deps, generatedValidatedHandlers httpapi.GeneratedValidatedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			_ = deps
			return httpapi.Deps{GeneratedValidatedHandlers: generatedValidatedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "generated validated router bootstrap that only carries generatedValidatedHandlers into route deps must use the prepared generated-validated router helper path")
}

func TestValidateModuleAllowsPreparedGeneratedValidatedRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(any, GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		basedb.BindGeneratedValidatedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers, httpapi.GeneratedValidatedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "generated validated router bootstrap that only carries generatedValidatedHandlers into route deps must use the prepared generated-validated router helper path")
}

func TestValidateModuleContractRejectsStandardGeneratedValidatedBinderWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(any, GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, generatedValidatedHandlers httpapi.GeneratedValidatedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
			deps.GeneratedValidatedHandlers = generatedValidatedHandlers
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard generated validated binder closures must use basedb.BindGeneratedValidatedCRUDHandlers")
}

func TestValidateModuleContractRejectsOldGeneratedHookedRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct {
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, deps httpapi.Deps, generatedHookedHandlers httpapi.GeneratedHookedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			_ = deps
			return httpapi.Deps{GeneratedHookedHandlers: generatedHookedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "generated hooked router bootstrap that only carries generatedHookedHandlers into route deps must use the prepared generated-hooked router helper path")
}

func TestValidateModuleAllowsPreparedGeneratedHookedRouterCarrierHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		basedb.BindGeneratedHookedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers, httpapi.GeneratedHookedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "generated hooked router bootstrap that only carries generatedHookedHandlers into route deps must use the prepared generated-hooked router helper path")
}

func TestValidateModuleContractRejectsStandardGeneratedHookedBinderWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, generatedHookedHandlers httpapi.GeneratedHookedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
			deps.GeneratedHookedHandlers = generatedHookedHandlers
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard generated hooked binder closures must use basedb.BindGeneratedHookedCRUDHandlers")
}

func TestValidateModuleContractRejectsStandardReadinessBinding(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

type Deps struct {
	Readiness map[string]httpx.HealthCheck
}

func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			return httpapi.Deps{Readiness: basedb.GORMReadiness("db", db)}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue")
}

func TestValidateModuleContractRejectsInlineBindReadiness(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

type Deps struct {
	Readiness map[string]httpx.HealthCheck
}

func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			deps := httpapi.Deps{}
			basedb.BindReadiness(&deps, "db", db)
			return deps, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue")
}

func TestValidateModuleContractAllowsPreparedPostgresReadinessHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

type Deps struct {
	Readiness map[string]httpx.HealthCheck
}

func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			return httpapi.Deps{}, nil
		}),
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "standard readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue")
}

func TestValidateModuleContractRejectsGenericPostgresReadinessHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

type Deps struct {
	Readiness map[string]httpx.HealthCheck
}

func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithReadiness("postgres", func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		}),
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "standard Postgres readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue")
}

func TestValidateModuleContractRejectsDBBackedDependencyChainAdapterHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(db *gorm.DB) error {
	ideaSvc, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaRepository, basedb.AdaptValueBuilder[*postgres.IdeaRepository, ideaRepo](usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	ideaSvc2, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaStore, basedb.AdaptValueBuilderValue[*postgres.IdeaStore, ideaRepo](usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	_, _ = ideaSvc, ideaSvc2
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "DB-backed dependency chains that only adapt concrete repositories or stores onto interface builders must use the combined basedb.NewAdapted* helpers")
}

func TestValidateModuleContractAllowsCombinedAdaptedDBBackedDependencyHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(db *gorm.DB) error {
	ideaSvc, err := basedb.NewAdaptedCheckedDBBackedValue[*postgres.IdeaRepository, ideaRepo](db, postgres.NewIdeaRepository, usecase.NewIdeaUseCase)
	if err != nil {
		return err
	}
	ideaSvc2, err := basedb.NewAdaptedCheckedDBBackedValueValue[*postgres.IdeaStore, ideaRepo](db, postgres.NewIdeaStore, usecase.NewIdeaUseCase)
	if err != nil {
		return err
	}
	_, _ = ideaSvc, ideaSvc2
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "DB-backed dependency chains that only adapt concrete repositories or stores onto interface builders must use the combined basedb.NewAdapted* helpers")
}

func TestValidateModuleContractRejectsLiftedOrBoundSecondArgDBBackedHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type cfg struct{}

func build(db *gorm.DB, c cfg) error {
	ideaSvc, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.LiftValueBuilder(usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	ideaSvc2, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.BindSecondArg(c, usecase.NewIdeaWithConfigUseCase))
	if err != nil {
		return err
	}
	ideaSvc3, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.BindSecondArgValue(c, usecase.NewIdeaValueWithConfigUseCase))
	if err != nil {
		return err
	}
	_, _, _ = ideaSvc, ideaSvc2, ideaSvc3
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "DB-backed dependency chains that only lift value builders or bind one stable second argument must use the combined basedb.NewLifted* or basedb.NewBoundSecondArg* helpers")
}

func TestValidateModuleContractRejectsAdaptedBoundFirstArgDBBackedHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(app *base.App, db *gorm.DB) error {
	ideaSvc, err := basedb.NewAdaptedCheckedDBBackedValue[*postgres.IdeaRepository, ideaRepo](db, postgres.NewIdeaRepository, basedb.BindFirstArg(app, usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	_ = ideaSvc
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "adapted DB-backed dependency chains that only bind one stable first argument must use the combined basedb.NewAdaptedBoundFirstArg* helpers")
}

func TestValidateModuleContractAllowsAdaptedBoundFirstArgDBBackedHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(app *base.App, db *gorm.DB) error {
	ideaSvc := basedb.NewAdaptedBoundFirstArgCheckedDBBackedValueSlot[*base.App, *postgres.IdeaRepository, ideaRepo](postgres.NewIdeaRepository, app, usecase.NewIdeaUseCase)
	if err := basedb.LoadCheckedValues(db, ideaSvc); err != nil {
		return err
	}
	_ = ideaSvc.Value()
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "adapted DB-backed dependency chains that only bind one stable first argument must use the combined basedb.NewAdaptedBoundFirstArg* helpers")
}

func TestValidateModuleContractRejectsDiscardedRuntimeConfigHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

func build(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
	_ = db
	return httpapi.Deps{}, nil
}

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(build),
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "cmd/server runtime prep callbacks that ignore loaded config must use basedb.PrepareWithoutConfig or basedb.PrepareWithoutConfigValue instead of keeping an unused cfg parameter")
}

func TestValidateModuleContractAllowsPrepareWithoutConfigHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfigWithPostgresReadiness[config.Config](func(_ *gorm.DB) (httpapi.Deps, error) {
			return httpapi.Deps{}, nil
		}),
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "cmd/server runtime prep callbacks that ignore loaded config must use basedb.PrepareWithoutConfig or basedb.PrepareWithoutConfigValue instead of keeping an unused cfg parameter")
}

func TestValidateModuleContractRejectsNestedPrepareWithoutConfigReadinessHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(basedb.PrepareWithoutConfig[config.Config](func(_ *gorm.DB) (httpapi.Deps, error) {
			return httpapi.Deps{}, nil
		})),
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "db-only cmd/server runtime prep with standard Postgres readiness must use basedb.PrepareWithoutConfigWithPostgresReadiness or basedb.PrepareWithoutConfigValueWithPostgresReadiness instead of nesting basedb.PrepareWithPostgresReadiness over basedb.PrepareWithoutConfig")
}

func TestValidateModuleContractAllowsCombinedLiftedAndBoundSecondArgHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type cfg struct{}

func build(db *gorm.DB, c cfg) error {
	ideaSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewIdeaRepository, usecase.NewIdeaUseCase)
	ideaSvc2 := basedb.NewBoundSecondArgDBBackedValueSlot(postgres.NewIdeaRepository, c, usecase.NewIdeaWithConfigUseCase)
	ideaSvc3 := basedb.NewBoundSecondArgDBBackedValueValueSlot(postgres.NewIdeaRepository, c, usecase.NewIdeaValueWithConfigUseCase)
	if err := basedb.LoadCheckedValues(db, ideaSvc2, ideaSvc3); err != nil {
		return err
	}
	basedb.LoadValues(db, ideaSvc)
	_, _, _ = ideaSvc.Value(), ideaSvc2.Value(), ideaSvc3.Value()
	return nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "batch lifted or bound-second DB-backed construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot or basedb.NewBoundSecondArg*Slot helpers plus basedb.LoadValues or basedb.LoadCheckedValues")
}

func TestValidateModuleContractRejectsDirectSpecCheckedRepositoryCallsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/domain/foo"
	"github.com/yourorg/module/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			fooRepo, err := basedb.NewSpecCheckedRepository(db, foo.RepositorySpec)
			if err != nil {
				return struct{}{}, err
			}
			_ = fooRepo
			_ = cfg
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "spec-checked repository construction in cmd/server must use basedb.NewSpecCheckedRepositorySlot plus basedb.LoadSpecCheckedRepositories")
}

func TestValidateModuleContractAllowsSpecCheckedRepositorySlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/domain/foo"
	"github.com/yourorg/module/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewSpecCheckedRepositorySlot(foo.RepositorySpec)
			if err := basedb.LoadSpecCheckedRepositories(db, fooRepo); err != nil {
				return struct{}{}, err
			}
			_ = fooRepo.Value()
			_ = cfg
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "spec-checked repository construction in cmd/server must use basedb.NewSpecCheckedRepositorySlot plus basedb.LoadSpecCheckedRepositories")
}

func TestValidateModuleContractRejectsDirectCheckedValueConstructorBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo, err := postgres.NewFooRepository(db)
			if err != nil {
				return struct{}{}, err
			}
			barRepo, err := postgres.NewBarRepository(db)
			if err != nil {
				return struct{}{}, err
			}
			_, _ = fooRepo, barRepo
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "batch checked repository/store construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractRejectsDirectRepoConstructionInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := service.FooService{
				Repo: &postgres.FooRepository{DB: db},
			}
			_ = fooSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "repository/store construction in cmd/server must use basedb.NewValueSlot or basedb.NewCheckedValueSlot plus basedb.LoadValues or basedb.LoadCheckedValues instead of direct postgres constructors or repo literals")
}

func TestValidateModuleContractAllowsCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
			barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
			if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
				return struct{}{}, err
			}
			_, _ = fooRepo.Value(), barRepo.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "batch checked repository/store construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractRejectsDirectValueConstructorBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := postgres.NewFooRepository(db)
			barRepo := postgres.NewBarRepository(db)
			taskSvc := usecase.NewTaskUseCase(fooRepo, barRepo)
			_ = taskSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "batch repository/store construction in cmd/server must use basedb.NewValueSlot plus basedb.LoadValues")
}

func TestValidateModuleContractAllowsValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
			barRepo := basedb.NewValueSlot(postgres.NewBarRepository)
			basedb.LoadValues(db, fooRepo, barRepo)
			taskSvc := usecase.NewTaskUseCase(fooRepo.Value(), barRepo.Value())
			_ = taskSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "batch repository/store construction in cmd/server must use basedb.NewValueSlot plus basedb.LoadValues")
}

func TestValidateModuleContractRejectsDirectRepoBackedServiceBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			deps := struct {
				Foo service.FooService
				Bar service.BarService
			}{
				Foo: service.FooService{Repo: postgres.NewFooRepository(db)},
				Bar: service.BarService{Repo: postgres.NewBarRepository(db)},
			}
			_ = deps
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "batch repo-backed service construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot plus basedb.LoadValues")
}

func TestValidateModuleContractAllowsLiftedRepoBackedServiceSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewFooRepository, func(repo postgres.FooRepository) service.FooService {
				return service.FooService{Repo: repo}
			})
			barSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewBarRepository, func(repo postgres.BarRepository) service.BarService {
				return service.BarService{Repo: repo}
			})
			basedb.LoadValues(db, fooSvc, barSvc)
			_, _ = fooSvc.Value(), barSvc.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "batch repo-backed service construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot plus basedb.LoadValues")
}

func TestValidateModuleContractRejectsDirectAdaptedValueBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	module "example.com/app"
	"gorm.io/gorm"
)

type fooRepo interface{}
type barRepo interface{}

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc, err := basedb.NewAdaptedCheckedDBBackedValue[*postgres.FooRepository, fooRepo](db, postgres.NewFooRepository, usecase.NewFooUseCase)
			if err != nil {
				return struct{}{}, err
			}
			barSvc, err := basedb.NewAdaptedDBBackedValueValue[*postgres.BarStore, barRepo](db, postgres.NewBarStore, usecase.NewBarUseCase)
			if err != nil {
				return struct{}{}, err
			}
			_, _ = fooSvc, barSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "adapted repository/store construction in cmd/server must use basedb.NewAdapted*Slot helpers plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractAllowsAdaptedValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	module "example.com/app"
	"gorm.io/gorm"
)

type fooRepo interface{}
type barRepo interface{}

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewAdaptedCheckedDBBackedValueSlot[*postgres.FooRepository, fooRepo](postgres.NewFooRepository, usecase.NewFooUseCase)
			barSvc := basedb.NewAdaptedDBBackedValueValueSlot[*postgres.BarStore, barRepo](postgres.NewBarStore, usecase.NewBarUseCase)
			if err := basedb.LoadCheckedValues(db, fooSvc, barSvc); err != nil {
				return struct{}{}, err
			}
			_, _ = fooSvc.Value(), barSvc.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "adapted repository/store construction in cmd/server must use basedb.NewAdapted*Slot helpers plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractRejectsDirectCapturedValueConstructionInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
			basedb.LoadValues(db, fooRepo)
			fooSvc := usecase.NewFooUseCase(fooRepo.Value())
			_ = fooSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "usecase/service construction in cmd/server must use basedb.NewCapturedValueSlot plus basedb.LoadCapturedValues")
}

func TestValidateModuleContractAllowsCapturedValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
			basedb.LoadValues(db, fooRepo)
			fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
				return usecase.NewFooUseCase(fooRepo.Value())
			})
			basedb.LoadCapturedValues(fooSvc)
			_ = fooSvc.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "usecase/service construction in cmd/server must use basedb.NewCapturedValueSlot plus basedb.LoadCapturedValues")
}

func TestValidateModuleContractRejectsDBLoadersForCapturedSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
			basedb.LoadValues(db, fooRepo)
			fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
				return usecase.NewFooUseCase(fooRepo.Value())
			})
			basedb.LoadValues(db, fooSvc)
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "captured slot loading in cmd/server must use basedb.LoadCapturedValues or basedb.LoadCapturedCheckedValues instead of DB-oriented slot loaders")
}

func TestValidateModuleContractAllowsCapturedSlotLoadersInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
			basedb.LoadValues(db, fooRepo)
			fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
				return usecase.NewFooUseCase(fooRepo.Value())
			})
			basedb.LoadCapturedValues(fooSvc)
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "captured slot loading in cmd/server must use basedb.LoadCapturedValues or basedb.LoadCapturedCheckedValues instead of DB-oriented slot loaders")
}

func TestValidateModuleContractRejectsDirectHandlerConstructionInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase { return &usecase.FooUseCase{} })
			basedb.LoadCapturedValues(fooSvc)
			fooHandler := handlers.NewFooHandler(fooSvc.Value())
			_ = fooHandler
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "handler construction in cmd/server must use basedb.NewCapturedValueSlot or basedb.NewAdapted*Slot plus the standard slot loaders")
}

func TestValidateModuleContractRejectsGlobalServiceFactoryMutationInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/service"
	"gorm.io/gorm"
)

func main() {
	service.SetFooFactory(func() service.Foo { return service.Foo{} })
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "cmd/server must not mutate process-global service factories; inject providers or clients through module deps instead")
}

func TestValidateModuleContractRejectsSlotValueMutatorCallsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

type fooService struct{}

func (*fooService) SetBar(string) {}

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewCapturedValueSlot(func() *fooService { return &fooService{} })
			basedb.LoadCapturedValues(fooSvc)
			fooSvc.Value().SetBar("x")
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "slot-loaded runtime values in cmd/server must be fully configured inside their constructor slot; do not call mutator setters on .Value() results")
}

func TestValidateModuleContractAllowsHandlerSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase { return &usecase.FooUseCase{} })
			basedb.LoadCapturedValues(fooSvc)
			fooHandler := basedb.NewCapturedValueSlot(func() *handlers.FooHandler {
				return handlers.NewFooHandler(fooSvc.Value())
			})
			basedb.LoadCapturedValues(fooHandler)
			_ = fooHandler.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "handler construction in cmd/server must use basedb.NewCapturedValueSlot or basedb.NewAdapted*Slot plus the standard slot loaders")
}

func TestValidateModuleContractAllowsFullyConfiguredCapturedCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

type fooService struct{}
type barService struct{ foo *fooService }

func newBarService(foo *fooService) (*barService, error) { return &barService{foo: foo}, nil }

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooSvc := basedb.NewCapturedValueSlot(func() *fooService { return &fooService{} })
			basedb.LoadCapturedValues(fooSvc)
			barSvc := basedb.NewCapturedCheckedValueSlot(func() (*barService, error) {
				return newBarService(fooSvc.Value())
			})
			if err := basedb.LoadCapturedCheckedValues(barSvc); err != nil {
				return struct{}{}, err
			}
			_ = barSvc.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "slot-loaded runtime values in cmd/server must be fully configured inside their constructor slot; do not call mutator setters on .Value() results")
}

func TestValidateModuleContractRejectsDirectCapturedCheckedValueBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
			barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
			if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
				return struct{}{}, err
			}
			fooSvc, err := usecase.NewFooUseCase(fooRepo.Value())
			if err != nil {
				return struct{}{}, err
			}
			barSvc, err := usecase.NewBarUseCase(barRepo.Value())
			if err != nil {
				return struct{}{}, err
			}
			_, _ = fooSvc, barSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "checked usecase/service construction in cmd/server must use basedb.NewCapturedCheckedValueSlot plus basedb.LoadCapturedCheckedValues")
}

func TestValidateModuleContractRejectsSingleDirectCapturedCheckedValueConstructionInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
			if err := basedb.LoadCheckedValues(db, fooRepo); err != nil {
				return struct{}{}, err
			}
			fooSvc, err := usecase.NewFooUseCase(fooRepo.Value())
			if err != nil {
				return struct{}{}, err
			}
			_ = fooSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "checked usecase/service construction in cmd/server must use basedb.NewCapturedCheckedValueSlot plus basedb.LoadCapturedCheckedValues")
}

func TestValidateModuleContractAllowsCapturedCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithoutConfig[config.Config](func(db *gorm.DB) (struct{}, error) {
			fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
			barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
			if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
				return struct{}{}, err
			}
			fooSvc := basedb.NewCapturedCheckedValueSlot(func() (*usecase.FooUseCase, error) {
				return usecase.NewFooUseCase(fooRepo.Value())
			})
			barSvc := basedb.NewCapturedCheckedValueSlot(func() (*usecase.BarUseCase, error) {
				return usecase.NewBarUseCase(barRepo.Value())
			})
			if err := basedb.LoadCapturedCheckedValues(fooSvc, barSvc); err != nil {
				return struct{}{}, err
			}
			_, _ = fooSvc.Value(), barSvc.Value()
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "checked usecase/service construction in cmd/server must use basedb.NewCapturedCheckedValueSlot plus basedb.LoadCapturedCheckedValues")
}

func TestValidateModuleContractRejectsDirectSpecCheckedCRUDResourceBatchesInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	baseusecase "github.com/irovee/starter-base/usecase"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/domain/foo"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			fooCRUD, err := baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
				db,
				foo.RepositorySpec,
				foo.CreateToDomain,
				foo.UpdateToDomain,
				foo.PatchToDomain,
				foo.ToResponse,
			)
			if err != nil {
				return struct{}{}, err
			}
			barCRUD, err := baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
				db,
				foo.RepositorySpec,
				foo.CreateToDomain,
				foo.UpdateToDomain,
				foo.PatchToDomain,
				foo.ToResponse,
			)
			if err != nil {
				return struct{}{}, err
			}
			_, _, _ = fooCRUD, barCRUD, cfg
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "batch spec-checked CRUD resource construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractAllowsSpecCheckedCRUDResourceSlotsInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	baseusecase "github.com/irovee/starter-base/usecase"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/domain/foo"
	module "example.com/app"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			fooCRUD := basedb.NewCheckedValueSlot(func(db *gorm.DB) (baseusecase.SpecCheckedCRUDResource[foo.Entity, foo.FilterField, foo.CreateRequest, foo.UpdateRequest, foo.PatchRequest, foo.Response], error) {
				return baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
					db,
					foo.RepositorySpec,
					foo.CreateToDomain,
					foo.UpdateToDomain,
					foo.PatchToDomain,
					foo.ToResponse,
				)
			})
			barCRUD := basedb.NewCheckedValueSlot(func(db *gorm.DB) (baseusecase.SpecCheckedCRUDResource[foo.Entity, foo.FilterField, foo.CreateRequest, foo.UpdateRequest, foo.PatchRequest, foo.Response], error) {
				return baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
					db,
					foo.RepositorySpec,
					foo.CreateToDomain,
					foo.UpdateToDomain,
					foo.PatchToDomain,
					foo.ToResponse,
				)
			})
			if err := basedb.LoadCheckedValues(db, fooCRUD, barCRUD); err != nil {
				return struct{}{}, err
			}
			_, _, _ = fooCRUD.Value(), barCRUD.Value(), cfg
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "batch spec-checked CRUD resource construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues")
}

func TestValidateModuleContractRejectsNestedDBBackedDependencyChainInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"example.com/app/internal/config"
	"example.com/app/internal/repository/postgres"
	"example.com/app/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			ideaRepo, err := postgres.NewIdeaRepository(db)
			if err != nil {
				return struct{}{}, err
			}
			ideaSvc, err := usecase.NewIdeaUseCase(ideaRepo)
			if err != nil {
				return struct{}{}, err
			}
			_ = cfg
			_ = ideaSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "DB-backed dependency chains inside cmd/server runtime callbacks must use base db dependency-chain helpers instead of open-coded repository/store constructor handoff")
}

func TestValidateModuleContractRejectsNestedDirectDBBackedDependencyCallInCmdServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "example.com/app"
	"example.com/app/internal/config"
	"example.com/app/internal/repository/postgres"
	"example.com/app/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			ideaSvc := usecase.NewIdeaUseCase(postgres.NewIdeaRepository(db))
			_ = cfg
			_ = ideaSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	); err != nil {
		log.Fatal(err)
	}
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "DB-backed dependency chains inside cmd/server runtime callbacks must use base db dependency-chain helpers instead of open-coded repository/store constructor handoff")
}

func TestValidateModuleContractRejectsGeneratedValidatedProjectionWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct {
	EducationSubject any
	EducationTopic any
}
type Deps struct {
	Generated any
	Subject any
	Topic any
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(any, GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, validatedHandlers httpapi.GeneratedValidatedCRUDHandlers) {
			deps.Generated = generatedHandlers
			deps.Subject = validatedHandlers.EducationSubject
			deps.Topic = validatedHandlers.EducationTopic
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "generated validated projection closures must use basedb.ProjectGeneratedFields")
}

func TestValidateModuleContractRejectsGeneratedHookedProjectionWrapper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct {
	AIProvider any
	AIPromptVersion any
}
type RouterOptions struct {
	GeneratedCRUDHandlers any
	AIProvider any
	AIPromptVersion any
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouterWithOptions(opts RouterOptions) http.Handler { return http.NewServeMux() }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.RouterOptions, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.RouterOptions{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(opts *httpapi.RouterOptions, generatedHandlers httpapi.GeneratedCRUDHandlers, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) {
			opts.GeneratedCRUDHandlers = generatedHandlers
			opts.AIProvider = hookedHandlers.AIProvider
			opts.AIPromptVersion = hookedHandlers.AIPromptVersion
		},
		httpapi.NewRouterWithOptions,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "generated hooked projection closures must use basedb.ProjectGeneratedFields")
}

func TestValidateModuleContractRejectsNoOpRouterFactoryWrapperForRouterRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) http.Handler { return http.NewServeMux() }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, nil
		},
		func(deps httpapi.Deps) (http.Handler, error) { return httpapi.NewRouter(deps), nil },
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap router runtime helpers must pass httpapi.NewRouter/httpapi.NewRouterWithOptions directly, or use basedb.HTTPHandlerValueFactory / basedb.HTTPHandlerErrorFactory for adapter-only handoff")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after handler factory fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap router runtime helpers must pass httpapi.NewRouter/httpapi.NewRouterWithOptions directly, or use basedb.HTTPHandlerValueFactory / basedb.HTTPHandlerErrorFactory for adapter-only handoff")
}

func TestValidateModuleContractAllowsRegisteredGeneratedCRUDRouterRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return app.RegisterHookBinding("x", struct{}{}) }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) http.Handler { return http.NewServeMux() }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(app *base.App, cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = app
			_ = cfg
			_ = db
			return httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers}, nil
		},
		basedb.HTTPHandlerValueFactory(httpapi.NewRouter),
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that relies on RegisterHookBinding, RegisterHookBindings, or RegisterStandardCRUDHookBindings must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")
}

func TestValidateModuleContractAllowsRegisteredGeneratedCRUDRouterRuntimeHelperWithConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return app.RegisterHookBinding("x", struct{}{}) }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}
type Config struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps, cfg Config) http.Handler {
	_ = deps
	_ = cfg
	return http.NewServeMux()
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(app *base.App, cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = app
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		basedb.BindGeneratedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that relies on RegisterHookBinding must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")
}

func TestValidateModuleContractRequiresRegisteredGeneratedCRUDRouterRuntimeHelperWithConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return app.RegisterHookBinding("x", struct{}{}) }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}
type Config struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps, cfg Config) http.Handler {
	_ = deps
	_ = cfg
	return http.NewServeMux()
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

type routeDeps struct {
	Config config.Config
	Deps   httpapi.Deps
}

func NewApp() (*App, error) {
	return basedb.NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(app *base.App, cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (routeDeps, error) {
			_ = app
			_ = db
			return routeDeps{
				Config: cfg,
				Deps:   httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers},
			}, nil
		},
		basedb.HTTPHandlerValueFactory(func(input routeDeps) http.Handler {
			return httpapi.NewRouter(input.Deps, input.Config)
		}),
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "registered generated CRUD router bootstrap that only carries config plus deps into httpapi.NewRouter must use db.NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig")
}

func TestValidateModuleContractRequiresGeneratedValidatedCRUDRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (http.Handler, error) {
			validatedHandlers, err := httpapi.NewGeneratedValidatedCRUDHandlers(db, httpapi.GeneratedValidatedCRUDValidators{})
			if err != nil {
				return nil, err
			}
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = generatedHandlers
				_ = validatedHandlers
			}), nil
		},
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedValidatedCRUDHandlers(db, validators) must use a db generated validated-CRUD runtime helper so base owns that bootstrap assembly step")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (struct{}, httpapi.GeneratedValidatedCRUDValidators, error) {
			return struct{}{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, aux struct{}, validatedHandlers httpapi.GeneratedValidatedCRUDHandlers) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = generatedHandlers
				_ = aux
				_ = validatedHandlers
			}), nil
		},
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedValidatedCRUDHandlers(db, validators) must use a db generated validated-CRUD runtime helper so base owns that bootstrap assembly step")
}

func TestValidateModuleContractRequiresGeneratedHookedCRUDRuntimeHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (http.Handler, error) {
			hookedHandlers, err := httpapi.NewGeneratedHookedCRUDHandlers(db, httpapi.GeneratedHookedCRUDHooks{})
			if err != nil {
				return nil, err
			}
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = generatedHandlers
				_ = hookedHandlers
			}), nil
		},
	)
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedHookedCRUDHandlers(db, hooks) must use a db generated hook-aware CRUD runtime helper so base owns that bootstrap assembly step")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/api/httpapi"
	"example.com/app/internal/config"
	module "example.com/app"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (struct{}, httpapi.GeneratedHookedCRUDHooks, error) {
			return struct{}{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, aux struct{}, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				_ = generatedHandlers
				_ = aux
				_ = hookedHandlers
			}), nil
		},
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedHookedCRUDHandlers(db, hooks) must use a db generated hook-aware CRUD runtime helper so base owns that bootstrap assembly step")
}

func TestValidateModuleContractPrefersLoadedRuntimeHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/config/config.go", `package config

import "github.com/irovee/starter-base/httpx"

type DBConfig struct{ DSN string }

type Config struct {
	HTTP httpx.ServerConfig
	DB   DBConfig
}

func Load() (Config, error) { return Config{}, nil }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return basedb.NewModulePostgresRuntime(module.Module{}, cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(db *gorm.DB) (http.Handler, error) {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap should use base loaded runtime helpers so config.Load plus runtime handoff stays in base")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntime(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
		},
	)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after loaded helper fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap should use base loaded runtime helpers so config.Load plus runtime handoff stays in base")
}

func TestValidateModuleContractRequiresRegisteredRuntimeForHTTPHandler(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"
	"net/http"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return httpx.NewRuntime(cfg, cfg.HTTP, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), nil
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap that relies on RegisterHTTPHandler must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return base.NewRegisteredHTTPRuntime(module.Module{}, cfg, cfg.HTTP, nil)
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after registered HTTP runtime fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap that relies on RegisterHTTPHandler must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration")
}

func TestValidateModuleContractRequiresBaseGORMReadinessHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return basedb.NewRegisteredPostgresRuntime(module.Module{}, cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(_ *base.App, db *gorm.DB) (http.Handler, error) {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, err
		}
		_ = map[string]httpx.HealthCheck{
			"postgres": httpx.PingReadinessCheck(sqlDB),
		}
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap readiness checks must use db.GORMReadiness or db.GORMHealthCheck instead of extracting sql.DB via db.DB()")

	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "example.com/app"
	"example.com/app/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	return basedb.NewRegisteredPostgresRuntime(module.Module{}, cfg, cfg.HTTP, cfg.DB.DSN, false, "APP_DB_DSN is required", func(_ *base.App, db *gorm.DB) (http.Handler, error) {
		_ = basedb.GORMReadiness("postgres", db)
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
	})
}
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract after readiness fix: %v", err)
	}
	assertNoValidationMessage(t, violations, "module bootstrap readiness checks must use db.GORMReadiness or db.GORMHealthCheck instead of extracting sql.DB via db.DB()")
}

func TestValidateModuleContractRejectsExtraBootstrapFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	"github.com/irovee/starter-base/httpx"
	"example.com/app/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	cfg := config.Config{}
	router := http.NewServeMux()
	return httpx.NewRuntime(cfg, cfg.HTTP, router), nil
}
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/helpers.go", `package bootstrap

func helper() {}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "module bootstrap must stay in internal/bootstrap/app.go; move helper wiring under internal/ package ownership outside bootstrap")
}

func TestValidateModuleContractRejectsModuleRootRuntimeImports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/bootstrap"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { _, _ = bootstrap.NewApp, httpx.RouterConfig{}; return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	found := false
	for _, violation := range violations {
		if strings.Contains(violation.Message, "module root package imports must stay limited to base, resource registries, hook packages, and route metadata; move runtime wiring out of module.go:") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected module root import violation, got %#v", violations)
	}
}

func TestValidateModuleContractAcceptsModuleRootHookAndRouteImports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"embed"
	"fmt"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/example/internal/api/httpapi"
	"example.com/example/internal/domain/resources"
	"example.com/example/internal/usecase"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("product.before_create", usecase.ProductHooks{}); err != nil {
		return fmt.Errorf("register product hook binding: %w", err)
	}
	if err := app.RegisterRouteSet("custom-endpoints", httpapi.Routes()); err != nil {
		return fmt.Errorf("register custom route set: %w", err)
	}
	return nil
}
func (Module) Migrations() fs.FS { return migrationFS }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package example

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/resources.go", `package resources

import "github.com/irovee/starter-base/basemetadata"

var All []basemetadata.ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/example:ping"} }
`)
	writeProductionValidationFile(t, dir, "migrations/000001_example.up.sql", "-- up")
	writeProductionValidationFile(t, dir, "migrations/000001_example.down.sql", "-- down")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "module root package imports must stay limited") {
			t.Fatalf("unexpected module root import violation: %#v", violations)
		}
	}
}

func TestValidateModuleContractRejectsImperativeRegisterBody(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	_ = app.Config()
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "Module.Register must stay declarative; only app.RegisterHookBinding/app.RegisterHookBindings/app.RegisterStandardCRUDHookBindings/app.RegisterRouteMetadata/app.RegisterStandardPublishedRouteMetadata/app.RegisterStandardRouteMetadata/app.RegisterStandardRouteMetadataWithSwagger/app.RegisterStandardRouteMetadataWithDocsSwagger/app.RegisterSwaggerRouteMetadata/app.RegisterRouteSet/app.RegisterRouteRuntime/app.RegisterStandardRouteRuntime/app.RegisterStandardRouteRuntimeWithSwagger/app.RegisterStandardRouteRuntimeWithDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness/app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterHTTPHandler calls with immediate error returns are allowed")
}

func TestValidateModuleContractAcceptsDeclarativeRegisterBody(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "example")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/example\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package example

import (
	"embed"
	"fmt"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/example/internal/api/httpapi"
	"example.com/example/internal/domain/resources"
	"example.com/example/internal/usecase"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "example" }
func (Module) Resources() []basemetadata.ResourceDefinition { return resources.All }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("product.before_create", usecase.ProductHooks{}); err != nil {
		return fmt.Errorf("register product hook binding: %w", err)
	}
	if err := app.RegisterRouteSet("custom-endpoints", httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return migrationFS }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package example

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/resources/resources.go", `package resources

import "github.com/irovee/starter-base/basemetadata"

var All []basemetadata.ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/example:ping"} }
`)
	writeProductionValidationFile(t, dir, "migrations/000001_example.up.sql", "-- up")
	writeProductionValidationFile(t, dir, "migrations/000001_example.down.sql", "-- down")

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	for _, violation := range violations {
		if violation.Message == "Module.Register must stay declarative; only app.RegisterHookBinding/app.RegisterHookBindings/app.RegisterStandardCRUDHookBindings/app.RegisterRouteMetadata/app.RegisterStandardPublishedRouteMetadata/app.RegisterStandardRouteMetadata/app.RegisterStandardRouteMetadataWithSwagger/app.RegisterStandardRouteMetadataWithDocsSwagger/app.RegisterSwaggerRouteMetadata/app.RegisterRouteSet/app.RegisterRouteRuntime/app.RegisterStandardRouteRuntime/app.RegisterStandardRouteRuntimeWithSwagger/app.RegisterStandardRouteRuntimeWithDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness/app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterHTTPHandler calls with immediate error returns are allowed" {
			t.Fatalf("unexpected declarative register violation: %#v", violations)
		}
	}
}

func TestValidateModuleContractRequiresRouteMetadataHelper(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteSet("route-metadata", httpapi.Routes()); err != nil {
		return err
	}
	if err := app.RegisterRouteSet("swagger-route-metadata", httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module: Module{},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "Module.Register must publish standard route metadata through app.RegisterRouteMetadata(...)")
}

func TestValidateModuleContractRequiresStandardRouteMetadataHelperForTypedAndSwaggerRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteSet("custom-endpoints", httpapi.Routes()); err != nil {
		return err
	}
	if err := app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.StandardRouteRuntimeSetNames("custom-endpoints", true),
		RouteValidators: []basecontract.ContractValidator{
			func(tb testing.TB) {
				_ = tb
			},
		},
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertValidationMessage(t, violations, "modules that expose both Routes() and SwaggerRoutes() must publish standard route metadata through App.RegisterRouteMetadata(...)")
}

func TestValidateModuleContractAllowsRouteRuntimePlusSwaggerHelperForZeroDependencyTypedRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness("runtime", httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import (
	"context"
	"testing"

	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.StandardRouteRuntimeSetNames("runtime", true),
	})
}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract: %v", err)
	}
	assertNoValidationMessage(t, violations, "modules that expose both Routes() and SwaggerRoutes() must publish standard route metadata through App.RegisterRouteMetadata(...)")
}

func TestValidateModuleContractRejectsDefaultDocsStandardRouteRuntimeHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness("runtime", httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract default docs route runtime helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard zero-dependency typed-plus-swagger route runtime publication on the default docs path must use app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...)")
}

func TestValidateModuleContractRejectsDirectStandardRouteRuntimeHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{
		EnableSecurity: true,
		AccessLogs:     true,
		Health:         true,
		Readiness: map[string]base.HealthCheck{
			"self": func(context.Context) error { return nil },
		},
	}, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract typed route runtime helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard zero-dependency typed route runtime publication must use app.RegisterStandardRouteRuntime(...)")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{
		EnableSecurity: true,
		AccessLogs:     true,
		Health:         true,
		Readiness: map[string]base.HealthCheck{
			"self": func(context.Context) error { return nil },
		},
	}, httpapi.Routes()); err != nil {
		return err
	}
	if err := app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract typed+swagger runtime helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard zero-dependency typed-plus-swagger route runtime publication must use app.RegisterStandardRouteRuntimeWithSwagger(...)")
}

func TestValidateModuleContractRejectsNoopStandardRouteRuntimeHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntime("runtime", "self", func(context.Context) error { return nil }, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract noop runtime helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard zero-dependency typed route runtime publication without module-specific readiness must use app.RegisterStandardRouteRuntimeWithDefaultReadiness(...)")
}

func TestValidateModuleContractRejectsDirectStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("product.before_create", usecase.ProductHooks{}); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract direct CRUD hook binding helper: %v", err)
	}
	assertValidationMessage(t, violations, "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)")
}

func TestValidateModuleContractRejectsBulkStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBindings(base.NamedHook{
		Name: "product.before_create",
		Hook: usecase.ProductHooks{},
	}); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract bulk CRUD hook binding helper: %v", err)
	}
	assertValidationMessage(t, violations, "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)")
}

func TestValidateModuleContractAllowsStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardCRUDHookBindings("product", usecase.ProductHooks{}, base.CRUDBeforeCreate); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract standard CRUD hook binding helper: %v", err)
	}
	for _, violation := range violations {
		if strings.Contains(violation.Message, "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)") {
			t.Fatalf("unexpected standard CRUD hook binding helper violation: %#v", violations)
		}
	}
}

func TestValidateModuleContractRejectsDirectStandardRouteMetadataHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract typed-only helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard typed route metadata publication must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes())")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract typed+swagger helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard typed-plus-swagger route metadata publication must use app.RegisterStandardRouteMetadataWithSwagger(httpapi.Routes(), httpapi.SwaggerRoutes(...))")

	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(nil, httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)

	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract swagger-only helper: %v", err)
	}
	assertValidationMessage(t, violations, "swagger-only route metadata publication must use app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes(...))")
}

func TestValidateModuleContractRejectsDefaultDocsStandardRouteMetadataHelpers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "app")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"example.com/app/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteMetadataWithSwagger(httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "module_contract_test.go", `package app

import "testing"

func TestModuleContract(t *testing.T) {}
`)
	writeProductionValidationFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate module contract default docs route metadata helper: %v", err)
	}
	assertValidationMessage(t, violations, "standard typed-plus-swagger route metadata publication on the default docs path must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes)")
}

func TestValidateCIFailsProductionViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "router.go", `package main

import "github.com/gin-gonic/gin"

func router() *gin.Engine {
	return gin.New()
}
`)

	err := validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "production validation failed") {
		t.Fatalf("expected production validation failure, got %v", err)
	}
}

func TestValidateCIFailsTenantExposureViolation(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(*base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`)
	writeProductionValidationFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Fields: map[string]basemetadata.FieldDefinition{
		"tenant_id": {
			JSONName:    "tenant_id",
			DBColumn:    "tenant_id",
			Requestable: true,
		},
	},
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/order/resource_registry.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package order

var Registry = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/order/resource_definition.gen_test.go", generatedTestHeader("order contract")+`

func TestResourceDefinition(t *testing.T) {
	querytest.AssertListContract(t, ResourceDefinition)
}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	os.Stderr = writer
	err = validateCI(ciValidationOptions{
		ModuleDir:      dir,
		SkipGenerated:  true,
		SkipMigrations: true,
		SkipTests:      true,
		SkipVet:        true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	if err == nil || !strings.Contains(err.Error(), "production validation failed") {
		t.Fatalf("expected production validation failure, got %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	output := stdout.String()
	if !strings.Contains(output, "tenant_id is persistence metadata and must not be requestable, creatable, updatable, or patchable") {
		t.Fatalf("expected tenant exposure violation in validate ci output, got:\n%s", output)
	}
}

func TestValidateProductionJSONOutput(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "router.go", `package app

import "github.com/gin-gonic/gin"

func router() *gin.Engine {
	return gin.New()
}
`)

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	err = validateProductionWithOptions(dir, "migrations", true, "strict")
	_ = writer.Close()
	os.Stdout = oldStdout
	if err == nil {
		t.Fatal("expected validation error")
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	var report productionValidationReportData
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal json report: %v\n%s", err, stdout.String())
	}
	if report.Status != "failed" || len(report.Violations) != 1 || report.Violations[0].Code != "gin_new" {
		t.Fatalf("unexpected json report: %#v", report)
	}
}

func TestValidateProductionGradeJSONOutput(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Name: "comments",
	Fields: map[string]basemetadata.FieldDefinition{
		"id": {JSONName: "id"},
	},
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen_test.go", generatedTestHeader("comment")+`

func TestResourceQueryContract() {
	querytest.AssertListContract()
}
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/domain_repository.gen.go", generatedTestHeader("comment")+`

var RepositorySpec = true
`)
	writeProductionValidationFile(t, dir, "internal/domain/comment/repository_spec.gen_test.go", generatedTestHeader("comment")+`

func TestRepositorySpecContract() {
	basecontract.TestRepositoryContract(t, func() error {
		return repository.ValidateSpecContract(RepositorySpec)
	})
}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	var stdout bytes.Buffer
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	err = validateProductionGrade(productionGradeOptions{
		ModuleDir:     dir,
		MigrationsDir: "migrations",
		JSONOutput:    true,
		SkipGenerated: true,
	})
	_ = writer.Close()
	os.Stdout = oldStdout
	if err != nil {
		t.Fatalf("validate production-grade: %v", err)
	}
	if _, copyErr := stdout.ReadFrom(reader); copyErr != nil {
		t.Fatalf("read stdout: %v", copyErr)
	}
	var report productionGradeReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal json report: %v\n%s", err, stdout.String())
	}
	if report.Status != "passed" || report.Health.ResourceDefinitions != 1 || report.Health.ResourceRegistries != 1 || report.Health.RepositoryContractTests != 1 {
		t.Fatalf("unexpected production-grade report: %#v", report)
	}
}

func TestValidateProductionGradeRejectsMissingResourceRegistry(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Name: "comments",
	Fields: map[string]basemetadata.FieldDefinition{
		"id": {JSONName: "id"},
	},
}
`)
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	err := validateProductionGrade(productionGradeOptions{
		ModuleDir:     dir,
		MigrationsDir: "migrations",
		SkipGenerated: true,
	})
	if err == nil || !strings.Contains(err.Error(), "production-grade validation failed") {
		t.Fatalf("expected production-grade validation failure, got %v", err)
	}
	violations := resourceRegistryViolations(dir)
	if len(violations) != 1 || violations[0].Code != basevalidation.CodeGeneratedResourceRegistryMissing {
		t.Fatalf("unexpected registry violations: %#v", violations)
	}
}

func TestProductionGradeHealthExcludesOnlyRootInactiveTrees(t *testing.T) {
	dir := t.TempDir()
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeProductionValidationFile(t, dir, filepath.Join(inactive, "legacy", "resource_definition.gen.go"), "package legacy\nvar ResourceDefinition = true\n")
		writeProductionValidationFile(t, dir, filepath.Join(inactive, "legacy", "resource_registry.gen.go"), "package legacy\nvar Registry ResourceDefinition\n")
		writeProductionValidationFile(t, dir, filepath.Join(inactive, "legacy", "resource_definition.gen_test.go"), "package legacy\nfunc TestContract(){ querytest.AssertListContract() }\n")
	}
	writeProductionValidationFile(t, dir, "internal/domain/archive/resource_definition.gen.go", "package archive\nvar ResourceDefinition = true\n")
	writeProductionValidationFile(t, dir, "internal/domain/archive/resource_registry.gen.go", "package archive\nvar Registry ResourceDefinition\n")
	writeProductionValidationFile(t, dir, "internal/domain/archive/resource_definition.gen_test.go", "package archive\nfunc TestContract(){ querytest.AssertListContract() }\n")

	health, err := collectProductionGradeHealth(dir)
	if err != nil {
		t.Fatalf("collect production-grade health: %v", err)
	}
	if health.ResourceDefinitions != 1 || health.ResourceRegistries != 1 || health.ResourceContractTests != 1 {
		t.Fatalf("inactive roots or active nested archive counted incorrectly: %#v", health)
	}
}

func TestResourceRegistryViolationsExcludeOnlyRootInactiveTrees(t *testing.T) {
	dir := t.TempDir()
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeProductionValidationFile(t, dir, filepath.Join(inactive, "legacy", "resource_definition.gen.go"), "package legacy\nvar ResourceDefinition = true\n")
	}
	activeDefinition := "internal/domain/archive/resource_definition.gen.go"
	writeProductionValidationFile(t, dir, activeDefinition, "package archive\nvar ResourceDefinition = true\n")

	violations := resourceRegistryViolations(dir)
	if len(violations) != 1 || violations[0].Code != basevalidation.CodeGeneratedResourceRegistryMissing || violations[0].File != activeDefinition {
		t.Fatalf("inactive root or active nested archive registry boundary drift: %#v", violations)
	}
}

func TestValidateProductionGradeRejectsEntityFirstResourceWithoutBaseline(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/entity.go", `package comment

type Comment struct{}
`)

	err := validateProductionGrade(productionGradeOptions{
		ModuleDir:     dir,
		MigrationsDir: "migrations",
		SkipGenerated: true,
	})
	if err == nil || !strings.Contains(err.Error(), "production-grade validation failed") {
		t.Fatalf("expected production-grade validation failure, got %v", err)
	}
	report := resourceSourceValidationReport(dir, "")
	assertValidationCode(t, report.Violations, basevalidation.CodeResourceSourceMissingDefinition)
}

func TestValidateRegistriesCommand(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedTestHeader("comment")+`

var ResourceDefinition = true
`)

	err := runValidate([]string{"registries", "-module-dir", dir})
	if err == nil || !strings.Contains(err.Error(), "registry validation failed") {
		t.Fatalf("expected registry validation failure, got %v", err)
	}

	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_registry.gen.go", generatedTestHeader("comment")+`

var Registry = ResourceDefinition
`)
	if err := runValidate([]string{"registries", "-module-dir", dir}); err != nil {
		t.Fatalf("validate registries: %v", err)
	}
}

func TestGeneratedMigrationProfileIgnoresLegacyScaffoldMigrationPolicy(t *testing.T) {
	errs := []migration.ValidationError{
		{File: "001.down.sql", Message: "unsafe DROP requires base:allow-drop annotation"},
		{File: "002.up.sql", Message: "cursor/sort column requires supporting index"},
	}
	if got := filterMigrationErrors(errs, "generated"); len(got) != 0 {
		t.Fatalf("expected generated profile to ignore scaffold migration policy, got %#v", got)
	}
	if got := filterMigrationErrors(errs, "scaffold"); len(got) != 0 {
		t.Fatalf("expected scaffold profile to ignore scaffold migration policy, got %#v", got)
	}
}

func TestGeneratedMigrationProfileFiltersProductionMigrationViolations(t *testing.T) {
	violations := []productionViolation{
		{File: "migration/001.down.sql", Code: basevalidation.CodeMigrationPolicy, Message: "unsafe DROP requires base:allow-drop annotation"},
		{File: "internal/api/httpapi/router.go", Code: "http_router", Message: "use httpx.NewGinRouter"},
	}
	got := filterProductionMigrationViolations(violations, "generated")
	if len(got) != 1 || got[0].File != "internal/api/httpapi/router.go" {
		t.Fatalf("unexpected filtered violations: %#v", got)
	}
}

func TestValidateCompatibilityRejectsRemovedSwaggerSearch(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{"parameters":[{"name":"search","in":"query"}]}`)

	err := validateCompatibility(dir, false)
	if err == nil || !strings.Contains(err.Error(), "compatibility validation failed") {
		t.Fatalf("expected compatibility validation failure, got %v", err)
	}
	violations, err := compatibilityViolations(dir)
	if err != nil {
		t.Fatalf("compatibility violations: %v", err)
	}
	assertProductionViolationCode(t, violations, swaggercontract.CodeRemovedSearch)
}

func TestCompatibilityLegacySearchFieldDetectionUsesExactGoIdentifier(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/domain/resource_definition.go", `package domain

var presentation = struct {
	SearchFields []string
}{SearchFields: []string{"name", "code"}}
`)

	violations, err := compatibilityViolations(dir)
	if err != nil {
		t.Fatalf("compatibility violations: %v", err)
	}
	for _, violation := range violations {
		if violation.Code == basevalidation.CodeCompatLegacySearchField {
			t.Fatalf("SearchFields must not be treated as the legacy SearchField identifier: %#v", violation)
		}
	}

	writeProductionValidationFile(t, dir, "internal/domain/legacy.go", `package domain

type SearchField string
`)
	violations, err = compatibilityViolations(dir)
	if err != nil {
		t.Fatalf("compatibility violations: %v", err)
	}
	assertProductionViolationCode(t, violations, basevalidation.CodeCompatLegacySearchField)
}

func TestValidateCompatibilityRejectsListSwaggerMissingQFilter(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{
  "paths": {
    "/v1/comments": {
      "get": {
        "parameters": [
          {"name":"limit","in":"query"},
          {"name":"offset","in":"query"},
          {"name":"fields","in":"query"},
          {"name":"include","in":"query"}
        ]
      }
    }
  }
}`)

	err := validateCompatibility(dir, false)
	if err == nil || !strings.Contains(err.Error(), "compatibility validation failed") {
		t.Fatalf("expected compatibility validation failure, got %v", err)
	}
	violations, err := compatibilityViolations(dir)
	if err != nil {
		t.Fatalf("compatibility violations: %v", err)
	}
	assertProductionViolationCode(t, violations, swaggercontract.CodeListQueryContract)
}

func TestValidateCompatibilityRejectsGeneratedCRUDRouteUsecaseWrapper(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", generatedTestHeader("httpapi")+`package httpapi

import baseusecase "github.com/irovee/starter-base/usecase"

var _ = baseusecase.NewCRUDUseCase
var _ = baseusecase.CRUDUseCaseConfig[int, string, string, string, string, string, string]{}
`)

	err := validateCompatibility(dir, false)
	if err == nil || !strings.Contains(err.Error(), "compatibility validation failed") {
		t.Fatalf("expected compatibility validation failure, got %v", err)
	}
	violations, err := compatibilityViolations(dir)
	if err != nil {
		t.Fatalf("compatibility violations: %v", err)
	}
	assertProductionViolationCode(t, violations, basevalidation.CodeCompatGeneratedCRUDRouteUsecase)
}

func TestValidateBoundariesRejectsRuntimeToolingImport(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "internal/api/handler.go", `package api

import "github.com/irovee/starter-base/generated"

var _ = generated.ValidateModule
`)

	err := validateBoundariesWithOptions(dir, false)
	if err == nil || !strings.Contains(err.Error(), "boundary validation failed") {
		t.Fatalf("expected boundary validation failure, got %v", err)
	}
}

func TestValidateOpenAPIRejectsMissingResourceField(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "internal/domain/comment/resource_definition.go", `package comment

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Name:       "Comment",
	TableName:  "document_comments",
	PrimaryKey: "id",
	Fields: map[string]basemetadata.FieldDefinition{
		"id": {JSONName: "id", Responseable: true, Selectable: true},
		"body": {JSONName: "body", Responseable: true, Selectable: true},
	},
}
`)
	writeProductionValidationFile(t, dir, "docs/swagger.json", `{
  "paths": {
    "/v1/comments": {
      "get": {
        "parameters": [
          {"name":"fields","in":"query","schema":{"items":{"enum":["id"]}}},
          {"name":"limit","in":"query"},
          {"name":"offset","in":"query"},
          {"name":"q","in":"query"},
          {"name":"filter","in":"query"}
        ]
      }
    }
  }
}`)

	err := validateOpenAPIWithOptions(dir, false)
	if err == nil || !strings.Contains(err.Error(), "openapi validation failed") {
		t.Fatalf("expected openapi validation failure, got %v", err)
	}
}

func TestValidateDocsRejectsMissingRegistryCode(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{
		"docs/base/README.md",
		"docs/base/ARCHITECTURE.md",
		"docs/base/CONTRACTS.md",
		"docs/base/AI_GUIDE.md",
		"docs/base/EXTENSION_RULES.md",
		"docs/base/PRODUCTION_CHECKLIST.md",
		"docs/base/DECISIONS.md",
	} {
		writeProductionValidationFile(t, dir, rel, "placeholder\n")
	}

	err := validateDocsWithOptions(dir, false)
	if err == nil || !strings.Contains(err.Error(), "docs validation failed") {
		t.Fatalf("expected docs validation failure, got %v", err)
	}
}

func TestValidateManifestCommandRejectsStaleArtifact(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "internal/domain/comment/mapper.gen.go", "package comment\nconst Version = 1\n")
	if err := generatedcheck.WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	writeProductionValidationFile(t, dir, "internal/domain/comment/mapper.gen.go", "package comment\nconst Version = 2\n")

	err := validateManifestWithOptions(dir, false)
	if err == nil || !strings.Contains(err.Error(), "manifest validation failed") {
		t.Fatalf("expected manifest validation failure, got %v", err)
	}
}

func TestFilterProductionViolationsHTTPOnly(t *testing.T) {
	violations := []productionViolation{
		{Code: basevalidation.CodeGinNew},
		{Code: basevalidation.CodeRawSQL},
		{Code: basevalidation.CodeSwaggerContractRemovedSearch},
	}
	filtered := filterProductionViolations(violations, "http-only")
	if len(filtered) != 2 || filtered[0].Code != basevalidation.CodeGinNew || filtered[1].Code != basevalidation.CodeSwaggerContractRemovedSearch {
		t.Fatalf("unexpected filtered violations: %#v", filtered)
	}
}

func TestFilterMigrationErrorsLegacyProfileSuppressesLegacyNoise(t *testing.T) {
	errs := []migration.ValidationError{
		{File: "001.down.sql", Message: "unsafe DROP requires base:allow-drop annotation"},
		{File: "002.up.sql", Message: "missing up migration"},
	}
	filtered := filterMigrationErrors(errs, "legacy")
	if len(filtered) != 1 || filtered[0].Message != "missing up migration" {
		t.Fatalf("unexpected filtered errors: %#v", filtered)
	}
}

func TestFilterMigrationErrorsStrictKeepsLegacyNoise(t *testing.T) {
	errs := []migration.ValidationError{
		{File: "001.down.sql", Message: "unsafe DROP requires base:allow-drop annotation"},
	}
	filtered := filterMigrationErrors(errs, "strict")
	if len(filtered) != 1 || filtered[0].Message != errs[0].Message {
		t.Fatalf("strict profile must keep legacy noise, got %#v", filtered)
	}
}

func TestGeneratedDriftViolationsDetectsStaleArtifact(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, original, "internal/domain/comment/mapper.gen.go", `package comment
const Version = "old"
`)
	writeProductionValidationFile(t, generated, "internal/domain/comment/mapper.gen.go", `package comment
const Version = "new"
`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	assertGeneratedViolationCode(t, violations, generatedcheck.CodeFileStale)
}

func TestGeneratedValidationPassesWithoutDomainRoot(t *testing.T) {
	dir := t.TempDir()
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/base\n\ngo 1.23\n")

	report, err := generatedValidationReport(dir)
	if err != nil {
		t.Fatalf("generated validation report: %v", err)
	}
	if report.Status != "passed" || len(report.Violations) != 0 {
		t.Fatalf("expected generated validation pass, got %#v", report)
	}
}

func TestGeneratedDriftViolationsDetectsMissingArtifact(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, generated, "internal/domain/comment/mapper.gen.go", `package comment`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	assertGeneratedViolationCode(t, violations, generatedcheck.CodeFileMissing)
}

func TestGeneratedDriftViolationsDetectsGeneratedTestArtifact(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, generated, "internal/domain/comment/resource_definition.gen_test.go", `package comment`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	assertGeneratedViolationCode(t, violations, generatedcheck.CodeFileMissing)
}

func TestGeneratedDriftViolationsDetectsExtraArtifact(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, original, "internal/domain/comment/mapper.gen.go", `package comment`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	assertGeneratedViolationCode(t, violations, generatedcheck.CodeFileExtra)
}

func TestGeneratedDriftViolationsIgnoresNonGeneratedFiles(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, original, "internal/domain/comment/comment.go", `package comment
const Version = "old"
`)
	writeProductionValidationFile(t, generated, "internal/domain/comment/comment.go", `package comment
const Version = "new"
`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected no generated drift, got %#v", violations)
	}
}

func TestGeneratedDriftViolationsIgnoresNestedModules(t *testing.T) {
	original := t.TempDir()
	generated := t.TempDir()
	writeProductionValidationFile(t, original, "modules/auth/internal/domain/user/mapper.gen.go", `package user`)

	violations, err := generatedcheck.DriftViolations(original, generated)
	if err != nil {
		t.Fatalf("generated drift violations: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected nested module artifacts ignored, got %#v", violations)
	}
}

func writeProductionValidationFile(t *testing.T, dir string, name string, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir validation file dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write validation file: %v", err)
	}
}

func generatedTestHeader(pkg string) string {
	return "// Code generated by monkgen. DO NOT EDIT.\n// Generator: monkgen base.v1\npackage " + pkg + "\n"
}

func assertGeneratedViolationCode(t *testing.T, violations []generatedcheck.Violation, code string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Code == code {
			return
		}
	}
	t.Fatalf("expected generated violation code %q, got %#v", code, violations)
}

func assertProductionViolationCode(t *testing.T, violations []productionViolation, code string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Code == code {
			return
		}
	}
	t.Fatalf("expected production violation code %q, got %#v", code, violations)
}

func assertValidationCode(t *testing.T, violations []basevalidation.Violation, code string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Code == code {
			return
		}
	}
	t.Fatalf("expected validation code %q, got %#v", code, violations)
}

func assertValidationMessage(t *testing.T, violations []basevalidation.Violation, message string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Message == message {
			return
		}
	}
	t.Fatalf("expected validation message %q, got %#v", message, violations)
}

func assertNoValidationMessage(t *testing.T, violations []basevalidation.Violation, message string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Message == message {
			t.Fatalf("did not expect validation message %q, got %#v", message, violations)
		}
	}
}

func TestValidateModuleContractAcceptsHostedLogicalModules(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "modules", "platform_services")
	writeProductionValidationFile(t, dir, "go.mod", "module example.com/platform-services\n\ngo 1.23\n")
	writeProductionValidationFile(t, dir, "cmd/server/main.go", `package main

import base "github.com/irovee/starter-base"

func main() { _ = base.RunHostedRuntime(nil) }
`)
	writeProductionValidationFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import basedb "github.com/irovee/starter-base/db"

func NewApp() { basedb.NewHostedPostgresRuntime() }
`)

	moduleSource := `package logical

import (
	"io/fs"
	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
)

type Module struct{}
var _ base.Module = Module{}
func (Module) Name() string { return "logical" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error { return nil }
func (Module) Migrations() fs.FS { return nil }
`
	contractTest := `package logical

import (
	"testing"
	"github.com/irovee/starter-base/basecontract"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{Module: Module{}})
}
`
	for _, name := range []string{"masterdata", "workflow"} {
		writeProductionValidationFile(t, dir, name+"/module.go", moduleSource)
		writeProductionValidationFile(t, dir, name+"/module_contract_test.go", contractTest)
	}

	violations, err := validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate hosted module contract: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected hosted module contract to pass, got %#v", violations)
	}

	if err := os.Remove(filepath.Join(dir, "workflow", "module_contract_test.go")); err != nil {
		t.Fatalf("remove child contract test: %v", err)
	}
	violations, err = validateModuleContract(dir)
	if err != nil {
		t.Fatalf("validate hosted module contract without child test: %v", err)
	}
	assertValidationCode(t, violations, "module_contract.test_missing")
}

func TestBootstrapContractAcceptsDecoratedGeneratedCRUDFactory(t *testing.T) {
	sources := []goSourceFile{{Rel: "internal/bootstrap/app.go", Text: `package bootstrap
 type App = httpx.Runtime[config.Config]
 func NewApp() (*App,error) {
  return basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(module.Module{}, config.Load, decorated, prepare, router)
 }
 func decorated(db *gorm.DB) (httpapi.GeneratedCRUDHandlers,error) {
  return httpapi.NewGeneratedCRUDHandlers(db)
 }
 `}}
	violations := bootstrapRuntimeContractViolations(sources)
	assertNoValidationMessage(t, violations, "module bootstrap that constructs httpapi.NewGeneratedCRUDHandlers(db) must use a db generated-CRUD runtime helper so base owns that bootstrap assembly step")
}
