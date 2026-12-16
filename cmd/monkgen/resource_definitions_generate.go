package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
)

// canonicalPermissionNamespace resolves the stable permission namespace for
// generated CRUD routes: the module's canonical key (Module.Name()),
// falling back to the module directory name. The Go module path must never
// leak into permission namespaces: it reflects packaging, not the product
// API contract (see base-goal.md §10 and architecture/base/contracts.yaml
// logical_modules_keep_independent_permission_namespaces).
func canonicalPermissionNamespace(moduleDir string) string {
	if data, err := os.ReadFile(filepath.Join(moduleDir, "module.go")); err == nil {
		if match := moduleNameReturnPattern.FindSubmatch(data); match != nil {
			if name := strings.TrimSpace(string(match[1])); name != "" {
				return name
			}
		}
	}
	return filepath.Base(filepath.Clean(moduleDir))
}

func generateResourceDefinitionArtifacts(moduleDir string) error {
	packages, err := discoverResourceDefinitionPackages(moduleDir)
	if err != nil {
		return err
	}
	if len(packages) == 0 {
		return nil
	}
	modulePath, err := readModulePath(moduleDir)
	if err != nil {
		return err
	}
	resources, err := exportResourceDefinitions(moduleDir, modulePath, packages)
	if err != nil {
		return err
	}
	if len(resources) == 0 {
		return nil
	}
	if err := writeResourceDefinitionRegistry(moduleDir, modulePath, resources); err != nil {
		return err
	}
	if err := writeGeneratedCRUDRoutes(moduleDir, modulePath, resources); err != nil {
		return err
	}
	if err := writeGeneratedValidatedHandlerHelpers(moduleDir, modulePath, resources); err != nil {
		return err
	}
	if err := writeGeneratedHookedHandlerHelpers(moduleDir, modulePath, resources); err != nil {
		return err
	}
	if err := writeGeneratedPostgresDB(moduleDir); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "monkgen-resources-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	migrationOut, err := resourceMigrationOutput(moduleDir, tmpDir)
	if err != nil {
		return err
	}
	dtoOut := filepath.Join("internal", "api", "httpapi", "dto")
	dtoImport := modulePath + "/internal/api/httpapi/dto"
	for _, resource := range resources {
		if strings.TrimSpace(resource.Resource.Name) == "" {
			continue
		}
		typeName := exportedTypeName(resource.Resource.Name)
		inputPath := filepath.Join(tmpDir, resource.PackageName+".json")
		input := resourceDefinitionFieldgenInput{
			PackageName: resource.PackageName,
			ModulePath:  modulePath,
			Resource:    resource.Resource,
		}
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if err := os.WriteFile(inputPath, data, 0o644); err != nil {
			return err
		}
		outDir := filepath.Join("internal", "domain", resource.PackageName)
		if err := removeReducedResourceDefinitionArtifacts(filepath.Join(moduleDir, outDir)); err != nil {
			return err
		}
		if err := runCmd(moduleDir,
			"go", "run", "github.com/irovee/starter-base/cmd/fieldgen",
			"-resource-json", inputPath,
			"-type", typeName,
			"-out", outDir,
			"-dto", dtoImport,
			"-dto-out", dtoOut,
			"-migrate-out", migrationOut,
		); err != nil {
			return err
		}
	}
	return writeQueryIndexCatalog(moduleDir, resources)
}

func resourceMigrationOutput(moduleDir, temporaryDir string) (string, error) {
	// Clean-baseline modules regenerate their canonical baseline separately.
	// Discarding fieldgen's incremental migration output prevents retired
	// history from being silently recreated during ordinary generation.
	if _, err := os.Stat(filepath.Join(moduleDir, ".monkgen-clean-baseline")); err == nil {
		return filepath.Join(temporaryDir, "migrations"), nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return "migrations", nil
}

func removeReducedResourceDefinitionArtifacts(outDir string) error {
	for _, name := range []string{
		"pagination.gen.go",
		"resource_definition.gen.go",
		"resource_definition.gen_test.go",
		"resource_registry.gen.go",
		"soft_delete.gen.go",
		"table_name.gen.go",
		"tenant.gen.go",
	} {
		if err := os.Remove(filepath.Join(outDir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func hasResourceDefinitionSources(moduleDir string) bool {
	packages, err := discoverResourceDefinitionPackages(moduleDir)
	return err == nil && len(packages) > 0
}

func discoverResourceDefinitionPackages(moduleDir string) ([]resourceDefinitionPackage, error) {
	domainDir := filepath.Join(moduleDir, "internal", "domain")
	entries, err := os.ReadDir(domainDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	packages := make([]resourceDefinitionPackage, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkg := entry.Name()
		if pkg == "resources" {
			continue
		}
		sourcePath := filepath.Join(domainDir, pkg, "resource_definition.go")
		info, err := os.Stat(sourcePath)
		if err == nil && !info.IsDir() {
			packages = append(packages, resourceDefinitionPackage{Name: pkg})
			continue
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	return packages, nil
}

func exportResourceDefinitions(moduleDir, modulePath string, packages []resourceDefinitionPackage) ([]resourceDefinitionExport, error) {
	helperDir := filepath.Join(moduleDir, ".monkgen", "resource_export")
	if err := os.RemoveAll(helperDir); err != nil {
		return nil, err
	}
	defer os.RemoveAll(filepath.Join(moduleDir, ".monkgen"))
	if err := os.MkdirAll(helperDir, 0o755); err != nil {
		return nil, err
	}
	imports := strings.Builder{}
	entries := strings.Builder{}
	for i, pkg := range packages {
		if err := writeIsolatedResourceExportPackage(moduleDir, helperDir, pkg.Name); err != nil {
			return nil, err
		}
		alias := fmt.Sprintf("resource%d", i)
		imports.WriteString(fmt.Sprintf("\t%s \"%s/.monkgen/resource_export/%s\"\n", alias, modulePath, pkg.Name))
		entries.WriteString(fmt.Sprintf("\t\t{PackageName: %q, Resource: %s.ResourceDefinition},\n", pkg.Name, alias))
	}
	helper := fmt.Sprintf(`package main

import (
	"encoding/json"
	"os"

	"github.com/irovee/starter-base/basemetadata"
%s
)

type resourceDefinitionExport struct {
	PackageName string
	Resource basemetadata.ResourceDefinition
}

func main() {
	resources := []resourceDefinitionExport{
%s	}
	if err := json.NewEncoder(os.Stdout).Encode(resources); err != nil {
		panic(err)
	}
}
`, imports.String(), entries.String())
	if err := os.WriteFile(filepath.Join(helperDir, "main.go"), []byte(helper), 0o644); err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "run", "./.monkgen/resource_export")
	cmd.Dir = moduleDir
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var resources []resourceDefinitionExport
	if err := json.Unmarshal(stdout.Bytes(), &resources); err != nil {
		return nil, err
	}
	return resources, nil
}

func writeIsolatedResourceExportPackage(moduleDir, helperDir, pkg string) error {
	srcDir := filepath.Join(moduleDir, "internal", "domain", pkg)
	dstDir := filepath.Join(helperDir, pkg)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	found := false
	// Generated entities are outputs of this pipeline. Copying entity.gen.go here
	// makes stale generated code an input to resource export and can prevent the
	// generator from repairing itself after a template change.
	for _, name := range []string{"resource_definition.go", "entity.go", "doc.go"} {
		srcPath := filepath.Join(srcDir, name)
		data, err := os.ReadFile(srcPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		found = true
		if err := os.WriteFile(filepath.Join(dstDir, name), data, 0o644); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("no authored resource export sources found for package %s", pkg)
	}
	return nil
}

func writeResourceDefinitionRegistry(moduleDir, modulePath string, resources []resourceDefinitionExport) error {
	registryDir := filepath.Join(moduleDir, "internal", "domain", "resources")
	if err := os.MkdirAll(registryDir, 0o755); err != nil {
		return err
	}
	imports := strings.Builder{}
	entries := strings.Builder{}
	validators := strings.Builder{}
	for i, resource := range resources {
		alias := fmt.Sprintf("resource%d", i)
		imports.WriteString(fmt.Sprintf("\t%s \"%s/internal/domain/%s\"\n", alias, modulePath, resource.PackageName))
		entries.WriteString(fmt.Sprintf("\t%s.ResourceDefinition,\n", alias))
		validators.WriteString("\tfunc() error {\n")
		validators.WriteString(fmt.Sprintf("\t\treturn repository.ValidateSpecContract(%s.RepositorySpec)\n", alias))
		validators.WriteString("\t},\n")
	}
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package resources\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basecontract\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basemetadata\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString(imports.String())
	b.WriteString(")\n\n")
	b.WriteString("var All = []basemetadata.ResourceDefinition{\n")
	b.WriteString(entries.String())
	b.WriteString("}\n")
	b.WriteString("\n")
	b.WriteString("func RepositoryValidators() []basecontract.RepositorySpecValidator {\n")
	b.WriteString("\treturn []basecontract.RepositorySpecValidator{\n")
	b.WriteString(validators.String())
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(registryDir, "registry.gen.go"), []byte(b.String()), 0o644); err != nil {
		return err
	}
	return writeResourceDefinitionRegistryTest(registryDir)
}

func writeResourceDefinitionRegistryTest(registryDir string) error {
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package resources\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"testing\"\n\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basemetadata\"\n")
	b.WriteString(")\n\n")
	b.WriteString("func TestResourceDefinitionsAreValid(t *testing.T) {\n")
	b.WriteString("\tif len(All) == 0 {\n")
	b.WriteString("\t\tt.Fatal(\"expected resource definitions\")\n")
	b.WriteString("\t}\n")
	b.WriteString("\tseen := map[string]struct{}{}\n")
	b.WriteString("\tfor _, def := range All {\n")
	b.WriteString("\t\tif _, ok := seen[def.Name]; ok {\n")
	b.WriteString("\t\t\tt.Fatalf(\"duplicate resource definition %s\", def.Name)\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tseen[def.Name] = struct{}{}\n")
	b.WriteString("\t\tif err := basemetadata.ValidateResourceDefinition(def); err != nil {\n")
	b.WriteString("\t\t\tt.Fatalf(\"%s resource definition is invalid: %v\", def.Name, err)\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tif err := basemetadata.ValidateTenantIsolation(def); err != nil {\n")
	b.WriteString("\t\t\tt.Fatalf(\"%s tenant isolation is invalid: %v\", def.Name, err)\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return os.WriteFile(filepath.Join(registryDir, "registry.gen_test.go"), []byte(b.String()), 0o644)
}

func writeGeneratedCRUDRoutes(moduleDir, modulePath string, resources []resourceDefinitionExport) error {
	outDir := filepath.Join(moduleDir, "internal", "api", "httpapi")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if hasLifecycleRouteOverrides(outDir) {
		if err := os.Remove(filepath.Join(outDir, "crud_routes.gen.go")); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	imports := strings.Builder{}
	needsLegacyLifecycleImports := false
	needsEAVImport := false
	validatedEligible := make([]resourceDefinitionExport, 0, len(resources))
	hookedEligible := make([]resourceDefinitionExport, 0, len(resources))
	for i, resource := range resources {
		imports.WriteString(fmt.Sprintf("\tresource%d \"%s/internal/domain/%s\"\n", i, modulePath, resource.PackageName))
		if resource.Resource.EAV != nil && resource.Resource.EAV.Enabled {
			needsEAVImport = true
		}
		hasID := false
		hasCreatedAt := false
		hasUpdatedAt := false
		if _, ok := resource.Resource.Fields["id"]; ok {
			hasID = true
		}
		if _, ok := resource.Resource.Fields["created_at"]; ok {
			hasCreatedAt = true
		}
		if _, ok := resource.Resource.Fields["updated_at"]; ok {
			hasUpdatedAt = true
		}
		if !(hasID && hasCreatedAt && hasUpdatedAt) && (hasID || hasCreatedAt || hasUpdatedAt) {
			needsLegacyLifecycleImports = true
		}
		if hasID && hasCreatedAt && hasUpdatedAt {
			validatedEligible = append(validatedEligible, resource)
			hookedEligible = append(hookedEligible, resource)
		}
	}
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package httpapi\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"context\"\n")
	if needsLegacyLifecycleImports {
		b.WriteString("\t\"time\"\n")
	}
	b.WriteString("\n")
	b.WriteString("\t\"github.com/gin-gonic/gin\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/httpx\"\n")
	if needsEAVImport {
		b.WriteString("\t\"github.com/irovee/starter-base/eav\"\n")
	}
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	if needsLegacyLifecycleImports {
		b.WriteString("\tbaseusecase \"github.com/irovee/starter-base/usecase\"\n")
	}
	b.WriteString("\t\"" + modulePath + "/internal/api/httpapi/dto\"\n")
	if len(validatedEligible) > 0 {
		b.WriteString("\tcrudhandlers \"" + modulePath + "/internal/api/httpapi/handlers\"\n")
	}
	b.WriteString(imports.String())
	b.WriteString("\t\"gorm.io/gorm\"\n")
	b.WriteString(")\n\n")
	b.WriteString("// GeneratedCRUDRegistrar registers generated CRUD routes for a module.\n")
	b.WriteString("// Hand-written routers receive this function from bootstrap so they do not\n")
	b.WriteString("// own database handles or construct repositories directly.\n")
	b.WriteString("type GeneratedCRUDRegistrar func(gin.IRoutes) error\n\n")
	b.WriteString("// GeneratedCRUDHandlers resolves generated CRUD handlers for a module.\n")
	b.WriteString("// Bootstrap may use this to pass standard CRUD handler surfaces into\n")
	b.WriteString("// hand-written routers without constructing repositories per resource.\n")
	b.WriteString("type GeneratedCRUDHandlers struct {\n")
	for _, resource := range resources {
		typeName := exportedTypeName(resource.Resource.Name)
		b.WriteString(fmt.Sprintf("\t%s httpx.CRUDHandler\n", typeName))
	}
	b.WriteString("}\n\n")
	b.WriteString("// GeneratedResourceRegistrar registers one generated CRUD resource at the\n")
	b.WriteString("// caller-provided path. Bootstrap uses this for modules that need custom route\n")
	b.WriteString("// grouping while keeping database binding out of hand-written HTTP files.\n")
	b.WriteString("type GeneratedResourceRegistrar func(gin.IRoutes, string) error\n\n")
	b.WriteString("// NewGeneratedCRUDHandlers binds generated CRUD handler construction to db.\n")
	b.WriteString("// The generated layer owns repository construction for generated resources;\n")
	b.WriteString("// bootstrap should prefer this over module-local repo -> handler assembly.\n")
	b.WriteString("func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {\n")
	b.WriteString("\tvar handlers GeneratedCRUDHandlers\n")
	for _, resource := range resources {
		typeName := exportedTypeName(resource.Resource.Name)
		varName := lowerCamelName(typeName) + "Handler"
		b.WriteString(fmt.Sprintf("\t%s, err := New%sCRUDHandler(db)\n", varName, typeName))
		b.WriteString("\tif err != nil {\n")
		b.WriteString("\t\treturn GeneratedCRUDHandlers{}, err\n")
		b.WriteString("\t}\n")
		b.WriteString(fmt.Sprintf("\thandlers.%s = %s\n", typeName, varName))
	}
	b.WriteString("\treturn handlers, nil\n")
	b.WriteString("}\n\n")
	if len(validatedEligible) > 0 {
		b.WriteString("// GeneratedValidatedCRUDHandlers resolves generated validated CRUD\n")
		b.WriteString("// handlers for a module.\n")
		b.WriteString("type GeneratedValidatedCRUDHandlers struct {\n")
		for _, resource := range validatedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			b.WriteString(fmt.Sprintf("\t%s httpx.CRUDHandler\n", typeName))
		}
		b.WriteString("}\n\n")
		b.WriteString("// GeneratedValidatedCRUDValidators captures the module-owned entity\n")
		b.WriteString("// validators used to build generated validated CRUD handlers.\n")
		b.WriteString("type GeneratedValidatedCRUDValidators struct {\n")
		for _, resource := range validatedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			idx := indexOfResource(resources, resource)
			alias := fmt.Sprintf("resource%d", idx)
			b.WriteString(fmt.Sprintf("\t%s func(context.Context, *%s.%s) error\n", typeName, alias, typeName))
		}
		b.WriteString("}\n\n")
		b.WriteString("// NewGeneratedValidatedCRUDHandlers binds generated validated CRUD\n")
		b.WriteString("// handler construction to db and validator callbacks.\n")
		b.WriteString("func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {\n")
		b.WriteString("\tvar handlers GeneratedValidatedCRUDHandlers\n")
		for _, resource := range validatedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			idx := indexOfResource(resources, resource)
			alias := fmt.Sprintf("resource%d", idx)
			repoVar := lowerCamelName(typeName) + "Repo"
			handlerVar := lowerCamelName(typeName) + "Handler"
			b.WriteString(fmt.Sprintf("\t%s, err := repository.NewRepositoryPortFromSpecChecked(db, %s.RepositorySpec)\n", repoVar, alias))
			b.WriteString("\tif err != nil {\n")
			b.WriteString("\t\treturn GeneratedValidatedCRUDHandlers{}, err\n")
			b.WriteString("\t}\n")
			b.WriteString(fmt.Sprintf("\t%s, err := crudhandlers.NewGenerated%sValidatedCRUDHandler(%s, validators.%s)\n", handlerVar, typeName, repoVar, typeName))
			b.WriteString("\tif err != nil {\n")
			b.WriteString("\t\treturn GeneratedValidatedCRUDHandlers{}, err\n")
			b.WriteString("\t}\n")
			b.WriteString(fmt.Sprintf("\thandlers.%s = %s\n", typeName, handlerVar))
		}
		b.WriteString("\treturn handlers, nil\n")
		b.WriteString("}\n\n")
	}
	if len(hookedEligible) > 0 {
		b.WriteString("// GeneratedHookedCRUDHandlers resolves generated hook-aware CRUD\n")
		b.WriteString("// handlers for a module.\n")
		b.WriteString("type GeneratedHookedCRUDHandlers struct {\n")
		for _, resource := range hookedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			b.WriteString(fmt.Sprintf("\t%s httpx.CRUDHandler\n", typeName))
		}
		b.WriteString("}\n\n")
		b.WriteString("// GeneratedHookedCRUDHooks captures the module-owned hook callbacks\n")
		b.WriteString("// used to build generated hook-aware CRUD handlers.\n")
		b.WriteString("type GeneratedHookedCRUDHooks struct {\n")
		for _, resource := range hookedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			b.WriteString(fmt.Sprintf("\t%s crudhandlers.Generated%sHookedCRUDHandlerHooks\n", typeName, typeName))
		}
		b.WriteString("}\n\n")
		b.WriteString("// NewGeneratedHookedCRUDHandlers binds generated hook-aware CRUD\n")
		b.WriteString("// handler construction to db and hook callbacks.\n")
		b.WriteString("func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {\n")
		b.WriteString("\tvar handlers GeneratedHookedCRUDHandlers\n")
		for _, resource := range hookedEligible {
			typeName := exportedTypeName(resource.Resource.Name)
			idx := indexOfResource(resources, resource)
			alias := fmt.Sprintf("resource%d", idx)
			repoVar := lowerCamelName(typeName) + "Repo"
			handlerVar := lowerCamelName(typeName) + "Handler"
			b.WriteString(fmt.Sprintf("\t%s, err := repository.NewRepositoryPortFromSpecChecked(db, %s.RepositorySpec)\n", repoVar, alias))
			b.WriteString("\tif err != nil {\n")
			b.WriteString("\t\treturn GeneratedHookedCRUDHandlers{}, err\n")
			b.WriteString("\t}\n")
			b.WriteString(fmt.Sprintf("\t%s, err := crudhandlers.NewGenerated%sHookedCRUDHandler(%s, hooks.%s)\n", handlerVar, typeName, repoVar, typeName))
			b.WriteString("\tif err != nil {\n")
			b.WriteString("\t\treturn GeneratedHookedCRUDHandlers{}, err\n")
			b.WriteString("\t}\n")
			b.WriteString(fmt.Sprintf("\thandlers.%s = %s\n", typeName, handlerVar))
		}
		b.WriteString("\treturn handlers, nil\n")
		b.WriteString("}\n\n")
	}
	moduleName := canonicalPermissionNamespace(moduleDir)
	b.WriteString("// RegisterGeneratedCRUDHandlers registers generated CRUD routes from a prebuilt\n")
	b.WriteString("// handler set. Hand-written routers should prefer this path when bootstrap has\n")
	b.WriteString("// already resolved generated CRUD handlers.\n")
	b.WriteString("func RegisterGeneratedCRUDHandlers(v1 gin.IRoutes, handlers GeneratedCRUDHandlers) error {\n")
	for _, resource := range resources {
		typeName := exportedTypeName(resource.Resource.Name)
		path := basemetadata.ResourceAPIRoutePath(resource.Resource)
		permissionResource := frontendPermissionResource(resource.Resource)
		permissionMiddlewares := generatedCRUDPermissionMiddlewares(resource.Resource)
		adapter := "AdaptCRUDHandler"
		if basemetadata.IsPublicReadOnly(resource.Resource) {
			adapter = "AdaptCRUDHandlerReadOnly"
		} else if resource.Resource.AppendOnly {
			adapter = "AdaptCRUDHandlerCreateListGetByID"
		} else if resource.Resource.DeleteDisabled {
			adapter = "AdaptCRUDHandlerNoDelete"
		}
		b.WriteString(fmt.Sprintf("\thttpx.RegisterCRUDRoutes(v1, %q, httpx.%s(handlers.%s), httpx.%s(%q, %q))\n", path, adapter, typeName, permissionMiddlewares, moduleName, permissionResource))
	}
	b.WriteString("\treturn nil\n")
	b.WriteString("}\n\n")
	b.WriteString("// NewGeneratedCRUDRegistrar binds generated CRUD route registration to db.\n")
	b.WriteString("// The generated layer owns repository construction for generated resources;\n")
	b.WriteString("// hand-written HTTP code must call the returned registrar instead of importing\n")
	b.WriteString("// repository or ORM packages.\n")
	b.WriteString("func NewGeneratedCRUDRegistrar(db *gorm.DB) GeneratedCRUDRegistrar {\n")
	b.WriteString("\treturn func(v1 gin.IRoutes) error {\n")
	b.WriteString("\t\thandlers, err := NewGeneratedCRUDHandlers(db)\n")
	b.WriteString("\t\tif err != nil {\n")
	b.WriteString("\t\t\treturn err\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\treturn RegisterGeneratedCRUDHandlers(v1, handlers)\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n\n")
	for _, resource := range resources {
		typeName := exportedTypeName(resource.Resource.Name)
		hasID := false
		hasCreatedAt := false
		hasUpdatedAt := false
		if _, ok := resource.Resource.Fields["id"]; ok {
			hasID = true
		}
		if _, ok := resource.Resource.Fields["created_at"]; ok {
			hasCreatedAt = true
		}
		if _, ok := resource.Resource.Fields["updated_at"]; ok {
			hasUpdatedAt = true
		}
		b.WriteString(fmt.Sprintf("// New%sCRUDHandler binds generated %s handler construction to db.\n", typeName, typeName))
		b.WriteString(fmt.Sprintf("func New%sCRUDHandler(db *gorm.DB) (httpx.CRUDHandler, error) {\n", typeName))
		b.WriteString(fmt.Sprintf("\treturn new%sCRUDHandler(db)\n", typeName))
		b.WriteString("}\n\n")
		if hasID && hasCreatedAt && hasUpdatedAt {
			alias := fmt.Sprintf("resource%d", indexOfResource(resources, resource))
			b.WriteString(fmt.Sprintf("// New%sValidatedCRUDHandler binds generated %s handler construction to a spec-backed repo and entity validator.\n", typeName, typeName))
			b.WriteString(fmt.Sprintf("func New%sValidatedCRUDHandler(repo repository.BaseRepositoryPort[%s.%s, string, %s.FilterField], validate func(context.Context, *%s.%s) error) (httpx.CRUDHandler, error) {\n", typeName, alias, typeName, alias, alias, typeName))
			b.WriteString(fmt.Sprintf("\treturn httpx.NewValidatedPublicMappedStringIDAuditCRUDHandler(repo, httpx.DomainHTTPConfig[%s.FilterField, dto.%sResponse]{\n", alias, typeName))
			b.WriteString(fmt.Sprintf("\t\tRegistry: %s.Relations.Query,\n", alias))
			b.WriteString(fmt.Sprintf("\t\tResourceDefinition: %s.ResourceDefinition,\n", alias))
			b.WriteString(fmt.Sprintf("\t\tRelationResourceDefinitions: %s.RelationResourceDefinitions,\n", alias))
			b.WriteString(fmt.Sprintf("\t\tRootFields: %s.RootFields,\n", alias))
			b.WriteString(fmt.Sprintf("\t\tPatchFields: %s.PatchFieldMap,\n", alias))
			b.WriteString(fmt.Sprintf("\t\tFilterFields: %s.FilterFields,\n", alias))
			b.WriteString("\t\tQueryLimits: query.DefaultLimits(),\n")
			b.WriteString(fmt.Sprintf("\t\tListResponse: func(items []dto.%sResponse, q query.Query[%s.FilterField]) any {\n", typeName, alias))
			b.WriteString(fmt.Sprintf("\t\t\treturn %s.%sListFromResponses(items, q)\n", alias, typeName))
			b.WriteString("\t\t},\n")
			b.WriteString("\t},\n")
			b.WriteString(fmt.Sprintf("\t\t%s.%sCreateToDomain,\n", alias, typeName))
			b.WriteString(fmt.Sprintf("\t\t%s.%sUpdateToDomain,\n", alias, typeName))
			b.WriteString(fmt.Sprintf("\t\t%s.%sPatchToDomain,\n", alias, typeName))
			b.WriteString(fmt.Sprintf("\t\t%s.%sToResponse,\n", alias, typeName))
			b.WriteString("\t\tvalidate,\n")
			b.WriteString("\t)\n")
			b.WriteString("}\n\n")
		}
		b.WriteString(fmt.Sprintf("// New%sResourceRegistrar binds generated %s route registration to db.\n", typeName, typeName))
		b.WriteString(fmt.Sprintf("func New%sResourceRegistrar(db *gorm.DB) GeneratedResourceRegistrar {\n", typeName))
		b.WriteString("\treturn func(v1 gin.IRoutes, path string) error {\n")
		b.WriteString(fmt.Sprintf("\t\treturn register%sResource(v1, db, path)\n", typeName))
		b.WriteString("\t}\n")
		b.WriteString("}\n\n")
	}
	for i, resource := range resources {
		typeName := exportedTypeName(resource.Resource.Name)
		alias := fmt.Sprintf("resource%d", i)
		b.WriteString(fmt.Sprintf("func new%sCRUDHandler(db *gorm.DB) (httpx.CRUDHandler, error) {\n", typeName))
		b.WriteString(fmt.Sprintf("\tbaseRepo, err := repository.NewRepositoryFromSpecChecked(db, %s.RepositorySpec)\n", alias))
		b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
		b.WriteString(fmt.Sprintf("\tvar repo repository.BaseRepositoryPort[%s.%s, string, %s.FilterField] = baseRepo\n", alias, typeName, alias))
		if resource.Resource.EAV != nil && resource.Resource.EAV.Enabled {
			identityColumn := resource.Resource.EAV.IdentityColumn
			if identityColumn == "" {
				identityColumn = "entity_id"
			}
			b.WriteString(fmt.Sprintf("\trepo, err = eav.NewConfiguredRepository(db, baseRepo, %q, %q, %t)\n", resource.Resource.EAV.EntityName, identityColumn, resource.Resource.EAV.IncludeEntityType))
			b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
		}
		hasID := false
		hasCreatedAt := false
		hasUpdatedAt := false
		if _, ok := resource.Resource.Fields["id"]; ok {
			hasID = true
		}
		if _, ok := resource.Resource.Fields["created_at"]; ok {
			hasCreatedAt = true
		}
		if _, ok := resource.Resource.Fields["updated_at"]; ok {
			hasUpdatedAt = true
		}
		constructor := "NewCRUDDomainResource"
		if hasID && hasCreatedAt && hasUpdatedAt {
			constructor = "NewStringIDAuditCRUDDomainResource"
		}
		b.WriteString(fmt.Sprintf("\tresource, err := httpx.%s(httpx.CRUDDomainResourceConfig[%s.%s, %s.FilterField, dto.%sCreateRequest, dto.%sUpdateRequest, dto.%sPatchRequest, dto.%sResponse]{\n", constructor, alias, typeName, alias, typeName, typeName, typeName, typeName))
		b.WriteString("\t\tRepo: repo,\n")
		b.WriteString(fmt.Sprintf("\t\tCreate: func(ctx context.Context, req dto.%sCreateRequest) (*%s.%s, error) {\n", typeName, alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t\treturn %s.%sCreateToDomain(req), nil\n", alias, typeName))
		b.WriteString("\t\t},\n")
		b.WriteString(fmt.Sprintf("\t\tUpdate: func(ctx context.Context, entity *%s.%s, req dto.%sUpdateRequest) error {\n", alias, typeName, typeName))
		b.WriteString(fmt.Sprintf("\t\t\t%s.%sUpdateToDomain(entity, req)\n", alias, typeName))
		b.WriteString("\t\t\treturn nil\n\t\t},\n")
		b.WriteString(fmt.Sprintf("\t\tPatch: func(ctx context.Context, entity *%s.%s, req dto.%sPatchRequest) error {\n", alias, typeName, typeName))
		b.WriteString(fmt.Sprintf("\t\t\t%s.%sPatchToDomain(entity, req)\n", alias, typeName))
		b.WriteString("\t\t\treturn nil\n\t\t},\n")
		b.WriteString(fmt.Sprintf("\t\tResponse: func(ctx context.Context, entity *%s.%s) dto.%sResponse {\n", alias, typeName, typeName))
		b.WriteString(fmt.Sprintf("\t\t\treturn %s.%sToResponse(entity)\n", alias, typeName))
		b.WriteString("\t\t},\n")
		b.WriteString("\t\tPublic: true,\n")
		if !(hasID && hasCreatedAt && hasUpdatedAt) {
			b.WriteString(fmt.Sprintf("\t\tBeforeAdd: func(entity *%s.%s) error {\n", alias, typeName))
			b.WriteString("\t\t\tnow := time.Now().UTC()\n")
			if hasID {
				b.WriteString("\t\t\tentity.ID = baseusecase.DefaultIDGenerator()\n")
			}
			if hasCreatedAt {
				b.WriteString("\t\t\tentity.CreatedAt = now\n")
			}
			if hasUpdatedAt {
				b.WriteString("\t\t\tentity.UpdatedAt = now\n")
			}
			b.WriteString("\t\t\treturn nil\n\t\t},\n")
			if hasUpdatedAt {
				b.WriteString(fmt.Sprintf("\t\tBeforeWrite: func(entity *%s.%s) error {\n", alias, typeName))
				b.WriteString("\t\t\tentity.UpdatedAt = time.Now().UTC()\n")
				b.WriteString("\t\t\treturn nil\n\t\t},\n")
			}
		}
		b.WriteString(fmt.Sprintf("\t\tHTTP: httpx.DomainHTTPConfig[%s.FilterField, dto.%sResponse]{\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t\tRegistry: %s.Relations.Query,\n", alias))
		b.WriteString(fmt.Sprintf("\t\t\tResourceDefinition: %s.ResourceDefinition,\n", alias))
		b.WriteString(fmt.Sprintf("\t\t\tRelationResourceDefinitions: %s.RelationResourceDefinitions,\n", alias))
		b.WriteString(fmt.Sprintf("\t\t\tRootFields: %s.RootFields,\n", alias))
		b.WriteString(fmt.Sprintf("\t\t\tPatchFields: %s.PatchFieldMap,\n", alias))
		b.WriteString(fmt.Sprintf("\t\t\tFilterFields: %s.FilterFields,\n", alias))
		b.WriteString("\t\t\tQueryLimits: query.DefaultLimits(),\n")
		b.WriteString(fmt.Sprintf("\t\t\tListResponse: func(items []dto.%sResponse, q query.Query[%s.FilterField]) any {\n", typeName, alias))
		b.WriteString(fmt.Sprintf("\t\t\t\treturn %s.%sListFromResponses(items, q)\n", alias, typeName))
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t},\n")
		b.WriteString("\t})\n")
		b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
		b.WriteString("\treturn resource, nil\n")
		b.WriteString("}\n\n")
		b.WriteString(fmt.Sprintf("func register%sResource(v1 gin.IRoutes, db *gorm.DB, path string) error {\n", typeName))
		b.WriteString(fmt.Sprintf("\thandler, err := New%sCRUDHandler(db)\n", typeName))
		b.WriteString("\tif err != nil {\n\t\treturn err\n\t}\n")
		adapter := "AdaptCRUDHandler"
		if basemetadata.IsPublicReadOnly(resource.Resource) {
			adapter = "AdaptCRUDHandlerReadOnly"
		} else if resource.Resource.AppendOnly {
			adapter = "AdaptCRUDHandlerCreateListGetByID"
		} else if resource.Resource.DeleteDisabled {
			adapter = "AdaptCRUDHandlerNoDelete"
		}
		permissionResource := frontendPermissionResource(resource.Resource)
		permissionMiddlewares := generatedCRUDPermissionMiddlewares(resource.Resource)
		b.WriteString(fmt.Sprintf("\thttpx.RegisterCRUDRoutes(v1, path, httpx.%s(handler), httpx.%s(%q, %q))\n", adapter, permissionMiddlewares, moduleName, permissionResource))
		b.WriteString("\treturn nil\n")
		b.WriteString("}\n\n")
	}
	return os.WriteFile(filepath.Join(outDir, "crud_routes.gen.go"), []byte(b.String()), 0o644)
}

func generatedCRUDPermissionMiddlewares(resource basemetadata.ResourceDefinition) string {
	if resource.ExactCRUDPermissions {
		return "ExactStandardCRUDRouteMiddlewares"
	}
	if resource.ExactCRUDReadPermission {
		return "ExactReadStandardCRUDRouteMiddlewares"
	}
	return "StandardCRUDRouteMiddlewares"
}

func writeGeneratedValidatedHandlerHelpers(moduleDir, modulePath string, resources []resourceDefinitionExport) error {
	outDir := filepath.Join(moduleDir, "internal", "api", "httpapi", "handlers")
	outPath := filepath.Join(outDir, "validated_handlers.gen.go")
	eligible := make([]resourceDefinitionExport, 0, len(resources))
	for _, resource := range resources {
		if _, ok := resource.Resource.Fields["id"]; !ok {
			continue
		}
		if _, ok := resource.Resource.Fields["created_at"]; !ok {
			continue
		}
		if _, ok := resource.Resource.Fields["updated_at"]; !ok {
			continue
		}
		eligible = append(eligible, resource)
	}
	if len(eligible) == 0 {
		if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package handlers\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"context\"\n\n")
	b.WriteString("\t\"github.com/irovee/starter-base/httpx\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString(fmt.Sprintf("\tdto \"%s/internal/api/httpapi/dto\"\n", modulePath))
	for i, resource := range eligible {
		b.WriteString(fmt.Sprintf("\tresource%d \"%s/internal/domain/%s\"\n", i, modulePath, resource.PackageName))
	}
	b.WriteString(")\n\n")
	for i, resource := range eligible {
		typeName := exportedTypeName(resource.Resource.Name)
		alias := fmt.Sprintf("resource%d", i)
		b.WriteString(fmt.Sprintf("// NewGenerated%sValidatedCRUDHandler binds generated %s handler construction to a spec-backed repo and entity validator.\n", typeName, typeName))
		b.WriteString(fmt.Sprintf("func NewGenerated%sValidatedCRUDHandler(repo repository.BaseRepositoryPort[%s.%s, string, %s.FilterField], validate func(context.Context, *%s.%s) error) (httpx.CRUDHandler, error) {\n", typeName, alias, typeName, alias, alias, typeName))
		b.WriteString(fmt.Sprintf("\treturn httpx.NewValidatedPublicMappedStringIDAuditCRUDHandler(repo, httpx.DomainHTTPConfig[%s.FilterField, dto.%sResponse]{\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\tRegistry: %s.Relations.Query,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tResourceDefinition: %s.ResourceDefinition,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tRelationResourceDefinitions: %s.RelationResourceDefinitions,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tRootFields: %s.RootFields,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tPatchFields: %s.PatchFieldMap,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tFilterFields: %s.FilterFields,\n", alias))
		b.WriteString("\t\tQueryLimits: query.DefaultLimits(),\n")
		b.WriteString(fmt.Sprintf("\t\tListResponse: func(items []dto.%sResponse, q query.Query[%s.FilterField]) any {\n", typeName, alias))
		b.WriteString(fmt.Sprintf("\t\t\treturn %s.%sListFromResponses(items, q)\n", alias, typeName))
		b.WriteString("\t\t},\n")
		b.WriteString("\t},\n")
		b.WriteString(fmt.Sprintf("\t\t%s.%sCreateToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sUpdateToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sPatchToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sToResponse,\n", alias, typeName))
		b.WriteString("\t\tvalidate,\n")
		b.WriteString("\t)\n")
		b.WriteString("}\n\n")
	}
	return os.WriteFile(outPath, []byte(b.String()), 0o644)
}

func writeGeneratedHookedHandlerHelpers(moduleDir, modulePath string, resources []resourceDefinitionExport) error {
	outDir := filepath.Join(moduleDir, "internal", "api", "httpapi", "handlers")
	outPath := filepath.Join(outDir, "hooked_handlers.gen.go")
	eligible := make([]resourceDefinitionExport, 0, len(resources))
	for _, resource := range resources {
		if _, ok := resource.Resource.Fields["id"]; !ok {
			continue
		}
		if _, ok := resource.Resource.Fields["created_at"]; !ok {
			continue
		}
		if _, ok := resource.Resource.Fields["updated_at"]; !ok {
			continue
		}
		eligible = append(eligible, resource)
	}
	if len(eligible) == 0 {
		if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package handlers\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"github.com/irovee/starter-base/httpx\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString(fmt.Sprintf("\tdto \"%s/internal/api/httpapi/dto\"\n", modulePath))
	for i, resource := range eligible {
		b.WriteString(fmt.Sprintf("\tresource%d \"%s/internal/domain/%s\"\n", i, modulePath, resource.PackageName))
	}
	b.WriteString(")\n\n")
	for i, resource := range eligible {
		typeName := exportedTypeName(resource.Resource.Name)
		alias := fmt.Sprintf("resource%d", i)
		hooksType := fmt.Sprintf("Generated%sHookedCRUDHandlerHooks", typeName)
		b.WriteString(fmt.Sprintf("// %s captures only the module-owned hooks for generated %s CRUD handlers.\n", hooksType, typeName))
		b.WriteString(fmt.Sprintf("type %s = httpx.PublicMappedCRUDHooks[%s.%s, %s.FilterField, dto.%sCreateRequest, dto.%sUpdateRequest, dto.%sPatchRequest, dto.%sResponse]\n\n", hooksType, alias, typeName, alias, typeName, typeName, typeName, typeName))
		b.WriteString(fmt.Sprintf("// NewGenerated%sHookedCRUDHandler binds generated %s handler construction to a spec-backed repo and hook callbacks.\n", typeName, typeName))
		b.WriteString(fmt.Sprintf("func NewGenerated%sHookedCRUDHandler(repo repository.BaseRepositoryPort[%s.%s, string, %s.FilterField], hooks %s) (httpx.CRUDHandler, error) {\n", typeName, alias, typeName, alias, hooksType))
		b.WriteString(fmt.Sprintf("\treturn httpx.NewPublicMappedStringIDAuditCRUDHandlerWithHooks(repo, httpx.DomainHTTPConfig[%s.FilterField, dto.%sResponse]{\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\tRegistry: %s.Relations.Query,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tResourceDefinition: %s.ResourceDefinition,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tRelationResourceDefinitions: %s.RelationResourceDefinitions,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tRootFields: %s.RootFields,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tPatchFields: %s.PatchFieldMap,\n", alias))
		b.WriteString(fmt.Sprintf("\t\tFilterFields: %s.FilterFields,\n", alias))
		b.WriteString("\t\tQueryLimits: query.DefaultLimits(),\n")
		b.WriteString(fmt.Sprintf("\t\tListResponse: func(items []dto.%sResponse, q query.Query[%s.FilterField]) any {\n", typeName, alias))
		b.WriteString(fmt.Sprintf("\t\t\treturn %s.%sListFromResponses(items, q)\n", alias, typeName))
		b.WriteString("\t\t},\n")
		b.WriteString("\t},\n")
		b.WriteString(fmt.Sprintf("\t\t%s.%sCreateToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sUpdateToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sPatchToDomain,\n", alias, typeName))
		b.WriteString(fmt.Sprintf("\t\t%s.%sToResponse,\n", alias, typeName))
		b.WriteString("\t\thooks,\n")
		b.WriteString("\t)\n")
		b.WriteString("}\n\n")
	}
	return os.WriteFile(outPath, []byte(b.String()), 0o644)
}

func exportedTypeName(name string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(name), func(r rune) bool {
		return r == '_' || r == '-' || r == ' '
	})
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]))
		if len(part) > 1 {
			b.WriteString(part[1:])
		}
	}
	return b.String()
}

func lowerCamelName(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToLower(name[:1]) + name[1:]
}

func indexOfResource(resources []resourceDefinitionExport, target resourceDefinitionExport) int {
	for i, resource := range resources {
		if resource.PackageName == target.PackageName && resource.Resource.Name == target.Resource.Name {
			return i
		}
	}
	return -1
}

func hasLifecycleRouteOverrides(outDir string) bool {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), "_lifecycle_routes.go") {
			return true
		}
	}
	contract, err := os.ReadFile(filepath.Join(outDir, "router_contract_test.go"))
	if err == nil && strings.Contains(string(contract), "registerGeneratedCRUD") {
		return true
	}
	return false
}

func writeGeneratedPostgresDB(moduleDir string) error {
	outDir := filepath.Join(moduleDir, "internal", "repository", "postgres")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(outDir, "db.go")); err == nil {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	var b strings.Builder
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package postgres\n\n")
	b.WriteString("import (\n")
	b.WriteString("\tbasedb \"github.com/irovee/starter-base/db\"\n")
	b.WriteString("\t\"gorm.io/gorm\"\n")
	b.WriteString(")\n\n")
	b.WriteString("func NewDB(dsn string, debug bool) (*gorm.DB, error) {\n")
	b.WriteString("\treturn basedb.OpenPostgres(dsn, debug, \"database DSN is required\")\n")
	b.WriteString("}\n")
	return os.WriteFile(filepath.Join(outDir, "db.gen.go"), []byte(b.String()), 0o644)
}

type resourceDefinitionPackage struct {
	Name string
}

type resourceDefinitionExport struct {
	PackageName string                      `json:"packageName"`
	Resource    basemetadata.ResourceDefinition `json:"resource"`
}

type resourceDefinitionFieldgenInput struct {
	PackageName string                      `json:"PackageName"`
	ModulePath  string                      `json:"ModulePath"`
	Resource    basemetadata.ResourceDefinition `json:"Resource"`
}
