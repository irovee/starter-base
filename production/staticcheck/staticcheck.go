// Package staticcheck validates source-level base production contracts.
package staticcheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/swaggercontract"
	basevalidation "github.com/irovee/starter-base/validation"
)

type Report struct {
	ModuleDir  string      `json:"module_dir"`
	Status     string      `json:"status"`
	Violations []Violation `json:"violations"`
}

type Violation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (v Violation) String() string {
	location := v.File
	if v.Line > 0 {
		location = fmt.Sprintf("%s:%d", v.File, v.Line)
	}
	return location + ": " + v.Message
}

func ValidateModule(moduleDir, migrationsDir string) (Report, error) {
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return Report{}, err
	}
	baseModule := isBaseModule(absModuleDir)
	report := Report{
		ModuleDir:  absModuleDir,
		Status:     "passed",
		Violations: []Violation{},
	}
	migrationPath := filepath.Join(absModuleDir, migrationsDir)
	if info, err := os.Stat(migrationPath); err == nil && info.IsDir() {
		errs, err := migration.ValidateDir(migrationPath)
		if err != nil {
			return Report{}, err
		}
		for _, validationErr := range errs {
			report.Violations = append(report.Violations, Violation{
				File:    filepath.Join("migration", validationErr.File),
				Code:    basevalidation.CodeMigrationPolicy,
				Message: validationErr.Message,
			})
		}
	}
	report.Violations = append(report.Violations, validateSwaggerArtifacts(absModuleDir)...)
	report.Violations = append(report.Violations, validateGeneratedCRUDRouteSurface(absModuleDir)...)
	report.Violations = append(report.Violations, validateStandardPostgresRuntimeConfigEmbedding(absModuleDir)...)
	report.Violations = append(report.Violations, validateStandardHTTPRuntimeConfigEmbedding(absModuleDir)...)
	report.Violations = append(report.Violations, validateStandardRouteMetadataModuleContractHelpers(absModuleDir)...)
	report.Violations = append(report.Violations, validateSwaggerOnlyRouteMetadataModuleContractHelpers(absModuleDir)...)
	report.Violations = append(report.Violations, validateStandardRouteRuntimeModuleContractHelpers(absModuleDir)...)
	report.Violations = append(report.Violations, validateBootstrappedModuleServerHelper(absModuleDir)...)
	report.Violations = append(report.Violations, validateStandardRuntimeEnvHelperDup(absModuleDir)...)
	report.Violations = append(report.Violations, validateDiscardedRuntimeConfigHelper(absModuleDir)...)
	report.Violations = append(report.Violations, validateNestedPrepareWithoutConfigReadinessHelper(absModuleDir)...)
	report.Violations = append(report.Violations, validateSpecCheckedRepositorySlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateGlobalServiceFactoryMutationInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateSlotValueMutatorCallsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateDirectRepoConstructionInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateCheckedValueSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateValueSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateLiftedRepoBackedServiceSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateSpecCheckedCRUDResourceSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateAdaptedValueSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateCapturedValueSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateCapturedSlotLoadersInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateHandlerConstructionInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateCapturedCheckedValueSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateLiftedOrBoundSecondArgSlotsInCmdServer(absModuleDir)...)
	report.Violations = append(report.Violations, validateAdaptedBoundFirstArgSlotsInCmdServer(absModuleDir)...)
	dtoTypes, err := productionDTOTypeNames(absModuleDir)
	if err != nil {
		return Report{}, err
	}
	scanErr := filepath.WalkDir(absModuleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != absModuleDir {
				name := d.Name()
				if name == ".git" || name == "docs" || name == "node_modules" || name == "vendor" || isRootInactiveProductionDirectory(absModuleDir, path) {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(absModuleDir, path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, ".gen_test.go") {
			headerSrc, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			report.Violations = append(report.Violations, validateGeneratedGoHeader(rel, headerSrc)...)
		}
		violations, err := validateProductionGoFile(path, rel, dtoTypes, baseModule)
		if err != nil {
			return err
		}
		report.Violations = append(report.Violations, violations...)
		return nil
	})
	if scanErr != nil {
		return Report{}, scanErr
	}
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	return report, nil
}

func isRootInactiveProductionDirectory(moduleDir, path string) bool {
	rel, err := filepath.Rel(moduleDir, path)
	if err != nil {
		return false
	}
	switch filepath.ToSlash(rel) {
	case ".development_archive", ".worktrees", "archive":
		return true
	default:
		return false
	}
}

func isBaseModule(moduleDir string) bool {
	data, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "module github.com/irovee/starter-base" {
			return true
		}
	}
	return false
}

func validateSwaggerArtifacts(moduleDir string) []Violation {
	var violations []Violation
	_ = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != moduleDir {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "vendor" || isRootInactiveProductionDirectory(moduleDir, path) {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !swaggercontract.ArtifactPath(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, contractViolation := range swaggercontract.ValidateArtifact(rel, data) {
			validationRule := swaggerRuleForCode(contractViolation.Code)
			violations = append(violations, Violation{
				File:    rel,
				Code:    validationRule.code,
				Message: contractViolation.Message,
			})
		}
		return nil
	})
	return violations
}

func validateGeneratedCRUDRouteSurface(moduleDir string) []Violation {
	generatedPath := filepath.Join(moduleDir, "internal", "api", "httpapi", "crud_routes.gen.go")
	data, err := os.ReadFile(generatedPath)
	if err != nil {
		return nil
	}
	src := string(data)
	if !strings.Contains(src, "type GeneratedCRUDRegistrar func(gin.IRoutes) error") {
		return nil
	}
	if strings.Contains(src, "type GeneratedCRUDHandlers struct") &&
		strings.Contains(src, "func RegisterGeneratedCRUDHandlers(v1 gin.IRoutes, handlers GeneratedCRUDHandlers) error") {
		return nil
	}
	validationRule := mustProductionRule("generated_crud_route_surface_stale")
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("internal", "api", "httpapi", "crud_routes.gen.go")),
		Code:    validationRule.code,
		Message: validationRule.message,
	}}
}

func validateStandardPostgresRuntimeConfigEmbedding(moduleDir string) []Violation {
	bootstrapData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "bootstrap", "app.go"))
	if err != nil {
		return nil
	}
	bootstrapSrc := string(bootstrapData)
	if !strings.Contains(bootstrapSrc, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
		!strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") {
		return nil
	}
	configData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "config", "config.go"))
	if err == nil &&
		strings.Contains(string(configData), "StandardPostgresRuntimeSettings") &&
		strings.Contains(string(configData), "LoadStandardPostgresRuntimeSettings(") {
		return nil
	}
	validationRule := mustProductionRule("standard_postgres_runtime_config_duplicate")
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("internal", "config", "config.go")),
		Code:    validationRule.code,
		Message: validationRule.message,
	}}
}

func validateStandardHTTPRuntimeConfigEmbedding(moduleDir string) []Violation {
	serverData, err := os.ReadFile(filepath.Join(moduleDir, "cmd", "server", "main.go"))
	if err != nil {
		return nil
	}
	serverSrc := string(serverData)
	if !strings.Contains(serverSrc, "RunLoadedStandardRegisteredHTTPModule(") &&
		!strings.Contains(serverSrc, "RunLoadedRegisteredHTTPModule(") {
		return nil
	}
	configData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "config", "config.go"))
	if err == nil {
		configSrc := string(configData)
		if strings.Contains(serverSrc, "RunLoadedRegisteredHTTPModule(") &&
			strings.Contains(configSrc, "StandardHTTPRuntimeSettings") &&
			strings.Contains(configSrc, "LoadStandardHTTPRuntimeSettings(") {
			validationRule := mustProductionRule("standard_http_runtime_helper_duplicate")
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
				Code:    validationRule.code,
				Message: validationRule.message,
			}}
		}
		if strings.Contains(serverSrc, "RunLoadedStandardRegisteredHTTPModule(") &&
			strings.Contains(configSrc, "StandardHTTPRuntimeSettings") &&
			strings.Contains(configSrc, "LoadStandardHTTPRuntimeSettings(") {
			return nil
		}
	}
	validationRule := mustProductionRule("standard_http_runtime_config_duplicate")
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("internal", "config", "config.go")),
		Code:    validationRule.code,
		Message: validationRule.message,
	}}
}

func validateBootstrappedModuleServerHelper(moduleDir string) []Violation {
	serverData, err := os.ReadFile(filepath.Join(moduleDir, "cmd", "server", "main.go"))
	if err != nil {
		return nil
	}
	serverSrc := string(serverData)
	if strings.Contains(serverSrc, "base.RunHostedRuntime(") {
		bootstrapData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "bootstrap", "app.go"))
		if err == nil && strings.Contains(string(bootstrapData), "basedb.NewHostedPostgresRuntime(") {
			return nil
		}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard Postgres router modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithRouter from cmd/server instead of open-coding NewLoadedStandardModulePostgresRuntimeWithRouter plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered Postgres router modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter from cmd/server instead of open-coding NewLoadedStandardRegisteredPostgresRuntimeWithRouter plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated-CRUD Postgres modules without router config coupling must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated-CRUD Postgres modules without router config coupling must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard prepared generated validated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard prepared generated validated-CRUD Postgres HTTP modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated validated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated validated-CRUD Postgres HTTP modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	if strings.Contains(serverSrc, "base.RunModuleRuntime(") && strings.Contains(serverSrc, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "standard registered prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
		}}
	}
	bootstrapData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "bootstrap", "app.go"))
	if err == nil {
		bootstrapSrc := string(bootstrapData)
		if strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(") &&
			(strings.Contains(serverSrc, "RunBootstrappedModule(") || strings.Contains(serverSrc, "bootstrap.NewApp()")) &&
			!strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(serverSrc, "RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough",
			}}
		}
		if strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") ||
			strings.Contains(serverSrc, "RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("internal", "bootstrap", "app.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "pure generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go",
			}}
		}
		if strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
			(strings.Contains(serverSrc, "RunBootstrappedModule(") || strings.Contains(serverSrc, "bootstrap.NewApp()")) &&
			!strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough",
			}}
		}
		if strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("internal", "bootstrap", "app.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go",
			}}
		}
		if strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
			(strings.Contains(serverSrc, "RunBootstrappedModule(") || strings.Contains(serverSrc, "bootstrap.NewApp()")) &&
			!strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules with router-error constructors must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough",
			}}
		}
		if strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("internal", "bootstrap", "app.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule must not keep internal/bootstrap/app.go",
			}}
		}
		if strings.Contains(bootstrapSrc, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") &&
			(strings.Contains(serverSrc, "RunBootstrappedModule(") || strings.Contains(serverSrc, "bootstrap.NewApp()")) &&
			!strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") &&
			!strings.Contains(serverSrc, "RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough",
			}}
		}
		if strings.Contains(serverSrc, "RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") ||
			strings.Contains(serverSrc, "RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") {
			return []Violation{{
				File:    filepath.ToSlash(filepath.Join("internal", "bootstrap", "app.go")),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated hooked-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule must not keep internal/bootstrap/app.go",
			}}
		}
		return nil
	}
	if strings.Contains(serverSrc, "RunBootstrappedModule(") {
		return []Violation{{
			File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "module server entrypoint must construct bootstrap.NewApp explicitly and pass the runtime to base.RunModuleRuntime",
		}}
	}
	return nil
}

func validateDiscardedRuntimeConfigHelper(moduleDir string) []Violation {
	serverData, err := os.ReadFile(filepath.Join(moduleDir, "cmd", "server", "main.go"))
	if err != nil {
		return nil
	}
	serverSrc := string(serverData)
	if !unusedRuntimeConfigCallbackInServerEntrypoint(serverSrc) {
		return nil
	}
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "cmd/server runtime prep callbacks that ignore loaded config must use basedb.PrepareWithoutConfig or basedb.PrepareWithoutConfigValue instead of keeping an unused cfg parameter",
	}}
}

func validateNestedPrepareWithoutConfigReadinessHelper(moduleDir string) []Violation {
	serverData, err := os.ReadFile(filepath.Join(moduleDir, "cmd", "server", "main.go"))
	if err != nil {
		return nil
	}
	serverSrc := string(serverData)
	if !strings.Contains(serverSrc, "basedb.PrepareWithPostgresReadiness(basedb.PrepareWithoutConfig[") &&
		!strings.Contains(serverSrc, "basedb.PrepareWithPostgresReadinessValue(basedb.PrepareWithoutConfigValue[") {
		return nil
	}
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("cmd", "server", "main.go")),
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "db-only cmd/server runtime prep with standard Postgres readiness must use basedb.PrepareWithoutConfigWithPostgresReadiness or basedb.PrepareWithoutConfigValueWithPostgresReadiness instead of nesting basedb.PrepareWithPostgresReadiness over basedb.PrepareWithoutConfig",
	}}
}

func directCheckedValueConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*,\s*err\s*:=\s*postgres\.New[A-Za-z0-9_]+(?:Repository|Store)\(db\)`).FindAllString(sourceText, -1))
}

func directRepoConstructorCallCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`postgres\.New[A-Za-z0-9_]+(?:Repository|Store|Sink)\(db\)`).FindAllString(sourceText, -1))
}

func directRepoStructLiteralCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`&postgres\.[A-Za-z0-9_]+(?:Repository|Store|Sink)\s*\{\s*DB:\s*db\s*\}`).FindAllString(sourceText, -1))
}

func directValueConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*:=\s*postgres\.New[A-Za-z0-9_]+(?:Repository|Store)\(db\)`).FindAllString(sourceText, -1))
}

func directRepoBackedServiceLiteralCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`service\.[A-Za-z0-9_]+Service\s*\{\s*Repo:\s*postgres\.New[A-Za-z0-9_]+(?:Repository|Store)\(db\)\s*\}`).FindAllString(sourceText, -1))
}

func directSpecCheckedCRUDResourceConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*,\s*err\s*:=\s*baseusecase\.New(?:Validated)?PublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked\(`).FindAllString(sourceText, -1))
}

func directAdaptedValueConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*,\s*err\s*:=\s*basedb\.NewAdapted(?:Checked)?DBBackedValue(?:Value)?\[`).FindAllString(sourceText, -1))
}

func directCapturedValueConstructorCountInServer(sourceText string) int {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return 0
	}
	count := 0
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if capturedValueSlotCall(typed) {
				return false
			}
		case *ast.AssignStmt:
			if directCapturedValueAssign(typed) {
				count++
			}
		}
		return true
	})
	return count
}

func directHandlerConstructorCountInServer(sourceText string) int {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return 0
	}
	return countDirectHandlerConstructors(file, false)
}

func directCapturedCheckedValueConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*,\s*err\s*:=\s*(?:usecase|service)\.New[A-Za-z0-9_]+\(`).FindAllString(sourceText, -1))
}

func directLiftedOrBoundSecondArgValueConstructorCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`(?m)\b\w+\s*,\s*err\s*:=\s*basedb\.(?:NewLiftedDBBackedValue|NewBoundSecondArg(?:Checked)?DBBackedValue(?:Value)?)\(`).FindAllString(sourceText, -1))
}

func capturedSlotDBLoaderCountInServer(sourceText string) int {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return 0
	}
	capturedValues := map[string]struct{}{}
	capturedCheckedValues := map[string]struct{}{}
	ast.Inspect(file, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		name, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || name == nil {
			return true
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || exprIdentName(sel.X) != "basedb" {
			return true
		}
		switch sel.Sel.Name {
		case "NewCapturedValueSlot":
			capturedValues[name.Name] = struct{}{}
		case "NewCapturedCheckedValueSlot":
			capturedCheckedValues[name.Name] = struct{}{}
		}
		return true
	})
	count := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || exprIdentName(sel.X) != "basedb" {
			return true
		}
		if ident, ok := call.Args[0].(*ast.Ident); !ok || ident.Name != "db" {
			return true
		}
		switch sel.Sel.Name {
		case "LoadValues":
			for _, arg := range call.Args[1:] {
				ident, ok := arg.(*ast.Ident)
				if ok {
					if _, exists := capturedValues[ident.Name]; exists {
						count++
						return false
					}
				}
			}
		case "LoadCheckedValues":
			for _, arg := range call.Args[1:] {
				ident, ok := arg.(*ast.Ident)
				if ok {
					if _, exists := capturedCheckedValues[ident.Name]; exists {
						count++
						return false
					}
				}
			}
		}
		return true
	})
	return count
}

func slotValueMutatorCallCountInServer(sourceText string) int {
	return len(regexp.MustCompile(`\.Value\(\)\.Set[A-Za-z0-9_]+\(`).FindAllString(sourceText, -1))
}

func unusedRuntimeConfigCallbackInServerEntrypoint(sourceText string) bool {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return false
	}
	used := false
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncDecl:
			if runtimeConfigParamUnused(typed.Type, typed.Body) {
				used = true
				return false
			}
		case *ast.FuncLit:
			if runtimeConfigParamUnused(typed.Type, typed.Body) {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

func runtimeConfigParamUnused(fnType *ast.FuncType, body *ast.BlockStmt) bool {
	if fnType == nil || body == nil || fnType.Params == nil || len(fnType.Params.List) < 2 {
		return false
	}
	cfgField := fnType.Params.List[0]
	if len(cfgField.Names) != 1 || cfgField.Names[0] == nil || cfgField.Names[0].Name != "cfg" {
		return false
	}
	if !configSelectorType(cfgField.Type) || !gormDBPointerType(fnType.Params.List[1].Type) {
		return false
	}
	cfgPos := cfgField.Names[0].Pos()
	isUsed := false
	ast.Inspect(body, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if ok && ident.Name == "cfg" && ident.Pos() != cfgPos {
			isUsed = true
			return false
		}
		return true
	})
	return !isUsed
}

func configSelectorType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "Config"
}

func gormDBPointerType(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "DB"
}

func capturedValueSlotCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && exprIdentName(sel.X) == "basedb" &&
		(sel.Sel.Name == "NewCapturedValueSlot" || sel.Sel.Name == "NewCapturedCheckedValueSlot")
}

func directCapturedValueAssign(assign *ast.AssignStmt) bool {
	if assign == nil || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	return usecaseOrServiceNewCall(call)
}

func usecaseOrServiceNewCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && strings.HasPrefix(sel.Sel.Name, "New") &&
		(exprIdentName(sel.X) == "usecase" || exprIdentName(sel.X) == "service")
}

func exprIdentName(expr ast.Expr) string {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident == nil {
		return ""
	}
	return ident.Name
}

func countDirectHandlerConstructors(node ast.Node, insideSlot bool) int {
	if node == nil {
		return 0
	}
	count := 0
	if call, ok := node.(*ast.CallExpr); ok {
		if handlerConstructorCall(call) && !insideSlot {
			count++
		}
		if slotFactoryCall(call) {
			insideSlot = true
		}
	}
	ast.Inspect(node, func(child ast.Node) bool {
		if child == nil || child == node {
			return true
		}
		count += countDirectHandlerConstructors(child, insideSlot)
		return false
	})
	return count
}

func handlerConstructorCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && exprIdentName(sel.X) == "handlers" && strings.HasPrefix(sel.Sel.Name, "New")
}

func slotFactoryCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && exprIdentName(sel.X) == "basedb" && strings.HasSuffix(sel.Sel.Name, "Slot")
}

func validateStandardRuntimeEnvHelperDup(moduleDir string) []Violation {
	configData, err := os.ReadFile(filepath.Join(moduleDir, "internal", "config", "config.go"))
	if err != nil {
		return nil
	}
	configSrc := string(configData)
	if (!strings.Contains(configSrc, "StandardPostgresRuntimeSettings") ||
		!strings.Contains(configSrc, "LoadStandardPostgresRuntimeSettings(")) &&
		(!strings.Contains(configSrc, "StandardHTTPRuntimeSettings") ||
			!strings.Contains(configSrc, "LoadStandardHTTPRuntimeSettings(")) {
		return nil
	}
	if !regexp.MustCompile(`func\s+(getEnv|getBoolEnv|getDurationEnv|parseCSV|boolEnv|intEnv|durationEnv)\s*\(`).MatchString(configSrc) {
		return nil
	}
	validationRule := mustProductionRule("standard_runtime_env_helper_duplicate")
	return []Violation{{
		File:    filepath.ToSlash(filepath.Join("internal", "config", "config.go")),
		Code:    validationRule.code,
		Message: validationRule.message,
	}}
}

func validateStandardRouteRuntimeModuleContractHelpers(moduleDir string) []Violation {
	moduleData, err := os.ReadFile(filepath.Join(moduleDir, "module.go"))
	if err != nil {
		return nil
	}
	moduleSrc := string(moduleData)
	usesRuntime := strings.Contains(moduleSrc, "RegisterStandardRouteRuntime(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(")
	usesRuntimeWithSwagger := strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithSwagger(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(")
	if !usesRuntime && !usesRuntimeWithSwagger {
		return nil
	}

	testPath := filepath.Join(moduleDir, "module_contract_test.go")
	testData, err := os.ReadFile(testPath)
	if err != nil {
		return nil
	}
	testSrc := string(testData)

	var violations []Violation
	if !strings.Contains(testSrc, "basecontract.StandardRouteRuntimeSetNames(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardRuntimeModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRuntimeModuleContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteRuntimeContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeSetNames(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntime(...), app.RegisterStandardRouteRuntimeWithSwagger(...), or the default-readiness helper family",
		})
	}
	if usesRuntime && !strings.Contains(testSrc, "basecontract.StandardRouteRuntimeValidators(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardRuntimeModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.StandardRuntimeModuleContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteRuntimeContract(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeValidators(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntime(...), app.RegisterStandardRouteRuntimeWithDefaultReadiness(...), or app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(...)",
		})
	}
	if usesRuntimeWithSwagger && !strings.Contains(testSrc, "basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntimeWithSwagger(...), app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(...), app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...), or app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...)",
		})
	}
	return violations
}

func validateStandardRouteMetadataModuleContractHelpers(moduleDir string) []Violation {
	moduleData, err := os.ReadFile(filepath.Join(moduleDir, "module.go"))
	if err != nil {
		return nil
	}
	moduleSrc := string(moduleData)
	usesMetadata := regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(\)\s*\)`).MatchString(moduleSrc) ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadata(") ||
		regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*nil\s*\)`).MatchString(moduleSrc)
	usesMetadataWithSwagger := regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\s*\)`).MatchString(moduleSrc) ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadataWithSwagger(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadataWithDocsSwagger(") ||
		regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(moduleSrc)
	if !usesMetadata && !usesMetadataWithSwagger {
		return nil
	}

	testPath := filepath.Join(moduleDir, "module_contract_test.go")
	testData, err := os.ReadFile(testPath)
	if err != nil {
		return nil
	}
	testSrc := string(testData)

	var violations []Violation
	if !strings.Contains(testSrc, "basecontract.StandardRouteMetadataSetNames(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardMetadataModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardMetadataModuleContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteMetadataContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteMetadataContractWithDocsSwagger(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataSetNames(...) when Module.Register publishes standard route metadata through app.RegisterRouteMetadata(httpapi.Routes(), ...)",
		})
	}
	if usesMetadata && !strings.Contains(testSrc, "basecontract.StandardRouteMetadataValidators(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardMetadataModuleContracts(") &&
		!strings.Contains(testSrc, "basecontract.StandardMetadataModuleContract(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteMetadataContract(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataValidators(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(...) or app.RegisterRouteMetadata(httpapi.Routes(), nil)",
		})
	}
	if usesMetadataWithSwagger && !strings.Contains(testSrc, "basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") &&
		!strings.Contains(testSrc, "basecontract.StandardRouteMetadataContractWithDocsSwagger(") {
		violations = append(violations, Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(..., httpapi.SwaggerRoutes), app.RegisterStandardRouteMetadataWithSwagger(...), app.RegisterStandardRouteMetadataWithDocsSwagger(...), or app.RegisterRouteMetadata(httpapi.Routes(), ...)",
		})
	}
	return violations
}

func validateSwaggerOnlyRouteMetadataModuleContractHelpers(moduleDir string) []Violation {
	moduleData, err := os.ReadFile(filepath.Join(moduleDir, "module.go"))
	if err != nil {
		return nil
	}
	moduleSrc := string(moduleData)
	usesSwaggerOnly := strings.Contains(moduleSrc, "RegisterSwaggerRouteMetadata(") || strings.Contains(moduleSrc, `RegisterRouteSet("swagger-route-metadata"`)
	if !usesSwaggerOnly {
		return nil
	}
	if strings.Contains(moduleSrc, "RegisterRouteMetadata(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteMetadata(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadata(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadataWithSwagger(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteMetadataWithDocsSwagger(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntime(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithSwagger(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
		strings.Contains(moduleSrc, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(") {
		return nil
	}

	testPath := filepath.Join(moduleDir, "module_contract_test.go")
	testData, err := os.ReadFile(testPath)
	if err != nil {
		return nil
	}
	testSrc := string(testData)
	if strings.Contains(testSrc, "basecontract.SwaggerRouteSetNames(") {
		return nil
	}
	return []Violation{{
		File:    "module_contract_test.go",
		Code:    basevalidation.CodeModuleContractTestMissing,
		Message: "module_contract_test.go must use basecontract.SwaggerRouteSetNames(...) when Module.Register publishes Swagger-only route metadata through app.RegisterSwaggerRouteMetadata(...) or App.RegisterRouteSet(\"swagger-route-metadata\", ...)",
	}}
}

func swaggerRuleForCode(code string) staticRule {
	switch code {
	case swaggercontract.CodeListQueryContract:
		return mustProductionRule("swagger_contract_list_query")
	case swaggercontract.CodeParseFailed:
		return mustProductionRule("swagger_contract_parse_failed")
	default:
		return mustProductionRule("swagger_contract_removed_search")
	}
}

type staticRule struct {
	code    string
	message string
	allow   string
}

func rules() []staticRule {
	return []staticRule{
		{code: basevalidation.CodeGinLogger, message: "use httpx.LoggingGin or httpx.NewGinRouter"},
		{code: basevalidation.CodeGinRecovery, message: "use httpx.RecoveryGin or httpx.NewGinRouter"},
		{code: basevalidation.CodeGinNew, message: "use httpx.NewGinRouter", allow: "base:allow-gin-new"},
		{code: basevalidation.CodeRouterSecurityDisabled, message: "httpx.NewGinRouter requires EnableSecurity: true", allow: "base:allow-insecure-router"},
		{code: basevalidation.CodeRouterAccessLogsDisabled, message: "httpx.NewGinRouter requires AccessLogs: true", allow: "base:allow-no-access-logs"},
		{code: basevalidation.CodeRouterReadinessMissing, message: "httpx.NewGinRouter requires non-nil Readiness checks", allow: "base:allow-missing-readiness"},
		{code: basevalidation.CodeServerConfigIncomplete, message: "httpx.ServerConfig literal requires explicit timeouts and body/header limits", allow: "base:allow-incomplete-server-config"},
		{code: basevalidation.CodeProductionConfigIncomplete, message: "httpx.ProductionConfig literal requires explicit HTTP and Router contracts", allow: "base:allow-incomplete-production-config"},
		{code: basevalidation.CodeNilReadiness, message: "wire real readiness checks"},
		{code: basevalidation.CodeDirectJSONError, message: "use httpx.WriteError for error responses", allow: "base:allow-direct-json-error"},
		{code: basevalidation.CodeDirectJSONSuccess, message: "use httpx.WriteOK, httpx.WriteCreated, or httpx.WriteNoContent for success responses", allow: "base:allow-direct-json-success"},
		{code: basevalidation.CodeDirectTransaction, message: "use base db transaction manager", allow: "base:allow-direct-transaction"},
		{code: basevalidation.CodeDeprecatedServerConfig, message: "use httpx.LoadServerConfigStrict"},
		{code: basevalidation.CodeLegacySearchField, message: "use FilterField naming"},
		{code: basevalidation.CodeRawSQL, message: "use base SQL builders or repository query APIs instead of ad hoc raw SQL", allow: "base:allow-raw-sql"},
		{code: basevalidation.CodeCRUDAuthorizationMissing, message: "CRUDUseCaseConfig requires PublicResource: true or a complete Policy", allow: "base:allow-missing-crud-policy"},
		{code: basevalidation.CodeEmptyGoFile, message: "remove empty Go files or generate a valid package declaration"},
		{code: basevalidation.CodeInvalidGoFile, message: "Go source must parse before production validation"},
		{code: basevalidation.CodeStaleRepositoryConstructor, message: "use repository.NewRepositoryFromSpecChecked and handle the error"},
		{code: basevalidation.CodeMissingDTOType, message: "referenced dto type is not declared in internal/api/httpapi/dto"},
		{code: basevalidation.CodeSwaggerContractMissingType, message: "Swagger route doc references a type that is not declared in generated Swagger types or DTOs"},
		{code: basevalidation.CodeSwaggerContractMissingRouter, message: "Swagger route doc function must include an @Router annotation"},
		{code: basevalidation.CodeSwaggerContractInvalidRouter, message: "Swagger @Router annotation must include an absolute path and HTTP method"},
		{code: basevalidation.CodeSwaggerContractDuplicateRouter, message: "Swagger @Router annotation duplicates another method/path"},
		{code: basevalidation.CodeSwaggerContractRemovedSearch, message: "Swagger list docs must use q/filter and must not expose the removed search query parameter"},
		{code: basevalidation.CodeSwaggerContractListQuery, message: "Swagger generated list docs must expose q, filter, fields, limit, and offset"},
		{code: basevalidation.CodeSwaggerContractParseFailed, message: "Swagger JSON/YAML artifacts must parse"},
		{code: basevalidation.CodeGORMBoundaryImport, message: "GORM may be imported only by repository, persistence, bootstrap, db, tooling, migrations, or tests"},
		{code: basevalidation.CodeSQLBoundaryImport, message: "database/sql may be imported only by repository, persistence, bootstrap, db, tooling, migrations, or tests"},
		{code: basevalidation.CodeGORMBoundaryCall, message: "direct GORM-style persistence calls must stay inside repository or persistence ownership"},
		{code: basevalidation.CodeHandlerRepositoryImport, message: "HTTP handlers must call services/use cases, not repositories or database clients"},
		{code: basevalidation.CodeUsecaseRepositoryImport, message: "use cases must depend on domain/base repository contracts, not concrete repository packages"},
		{code: basevalidation.CodeRepositoryUsecaseImport, message: "repositories must depend on domain workflow contracts, not usecase packages"},
		{code: basevalidation.CodeRepositoryAPIImport, message: "repositories must not depend on HTTP handlers, DTOs, or API packages"},
		{code: basevalidation.CodeUsecaseHTTPImport, message: "net/http belongs in HTTP handlers or provider adapters, not usecase or service code"},
		{code: basevalidation.CodeUsecaseHTTPStatusConstant, message: "use base usecase result status constants instead of net/http status constants in usecase or service code"},
		{code: basevalidation.CodeRuntimeToolingImport, message: "runtime packages must not import base generator, validation, Swagger contract, or production tooling packages"},
		{code: basevalidation.CodeDomainHTTPDTOImport, message: "domain packages must not own HTTP DTO contracts; keep DTO-facing ports in usecase or HTTP packages"},
		{code: basevalidation.CodeTenantRequestableField, message: "tenant_id is persistence metadata and must not be requestable, creatable, updatable, or patchable"},
		{code: basevalidation.CodeWorkflowHTTPHelperDuplicate, message: "custom workflow HTTP handlers must use base workflow bind/write helpers"},
		{code: basevalidation.CodeMetadataFieldBuilderDuplicate, message: "resource definitions must compose base metadata field builders directly", allow: "base:allow-local-metadata-builder"},
		{code: basevalidation.CodeModuleLocalDBBootstrapDuplicate, message: "authored module-local Postgres DB bootstrap must delegate to base db helpers"},
		{code: basevalidation.CodeDBDependencyChainDuplicate, message: "trivial DB-backed dependency chains must use basedb.NewDBBackedValue / basedb.NewCheckedDBBackedValue directly, the combined basedb.NewAdapted* helpers for interface-adapter-only assembly, or basedb.NewAdaptedBoundFirstArg* when one stable first argument is required"},
		{code: basevalidation.CodeBootstrapAuxWrapperDuplicate, message: "bootstrap-local named Aux wrapper structs must use httpapi.Deps for carried route deps or anonymous struct{} when no aux state is needed"},
		{code: basevalidation.CodeEmptyBootstrapAuxDuplicate, message: "empty bootstrap aux placeholder structs must use anonymous struct{} instead of named module-local wrapper types"},
		{code: basevalidation.CodeRouterRuntimeHelperDuplicate, message: "bootstrap-local deps-to-router handoff must use base loaded router runtime helpers"},
		{code: basevalidation.CodeStandardPostgresRuntimeConfigDuplicate, message: "standard Postgres runtime config modules must use basedb.LoadStandardPostgresRuntimeSettings and embed basedb.StandardPostgresRuntimeSettings in internal/config/config.go"},
		{code: basevalidation.CodeStandardHTTPRuntimeConfigDuplicate, message: "standard HTTP runtime config modules must use base.LoadStandardHTTPRuntimeSettings and embed base.StandardHTTPRuntimeSettings in internal/config/config.go"},
		{code: basevalidation.CodeStandardHTTPRuntimeHelperDuplicate, message: "standard HTTP runtime modules must call base.RunLoadedStandardRegisteredHTTPModule instead of base.RunLoadedRegisteredHTTPModule"},
		{code: basevalidation.CodeStandardRuntimeEnvHelperDuplicate, message: "standard runtime config modules must use baseenv helpers directly instead of local env helper wrappers in internal/config/config.go"},
		{code: basevalidation.CodeSpecCheckedRepositoryBootstrapDuplicate, message: "bootstrap-local spec-checked repository construction must use basedb.NewSpecCheckedRepository"},
		{code: basevalidation.CodeCRUDAuditLifecycleDuplicate, message: "authored CRUD constructors must use base standard ID/audit lifecycle helpers"},
		{code: basevalidation.CodeCRUDConstructorWrapperDuplicate, message: "authored CRUD constructors must use base standard CRUD helper constructors"},
		{code: basevalidation.CodeRepositoryConstructorWrapperDuplicate, message: "authored repository constructors must use base repository ports directly instead of module-local BaseRepository wrapper types"},
		{code: basevalidation.CodeGeneratedCRUDHandlerBootstrapDuplicate, message: "module bootstrap must use generated CRUD handler sets instead of hand-feeding spec-backed CRUD repositories into HTTP deps"},
		{code: basevalidation.CodeGeneratedCRUDRouteSurfaceStale, message: "generated CRUD route artifacts must be regenerated onto the GeneratedCRUDHandlers / RegisterGeneratedCRUDHandlers surface"},
		{code: basevalidation.CodeGeneratedValidatedCRUDHandlerConstructorDuplicate, message: "authored validated CRUD constructors must use generated helpers instead of restating generated metadata and mapper wiring"},
		{code: basevalidation.CodeGeneratedValidatedCRUDHandlerBootstrapDuplicate, message: "module bootstrap must use the generated validated CRUD handler-set path when generated validated CRUD handlers already exist"},
		{code: basevalidation.CodeGeneratedHookedCRUDHandlerBootstrapDuplicate, message: "module bootstrap must use the generated hook-aware CRUD handler-set path when generated hook-aware CRUD handlers already exist"},
		{code: basevalidation.CodeGeneratedHookedCRUDHandlerConstructorDuplicate, message: "authored hook-aware CRUD constructors must use generated helpers instead of restating generated metadata, mapper, and hook wiring"},
		{code: basevalidation.CodeCRUDHTTPHandlerWrapperDuplicate, message: "authored CRUD HTTP handlers must return httpx.CRUDHandler directly instead of wrapping *httpx.Resource"},
		{code: basevalidation.CodeHTTPPatchFieldHelperDuplicate, message: "module-local DTO patch field reflection helpers must use httpx.PatchFieldsFromDTO"},
		{code: basevalidation.CodeHTTPTenantHelperDuplicate, message: "module-local tenant-required HTTP helpers must use httpx.RequireTenantID"},
		{code: basevalidation.CodeHTTPAuthContextHelperDuplicate, message: "authored HTTP handlers must use base auth-context helpers instead of auth.ClaimsFromContext directly"},
		{code: basevalidation.CodeHTTPPermissionHelperDuplicate, message: "authored HTTP permission parsing/matching helpers must use base auth/httpx helpers"},
		{code: basevalidation.CodeHTTPCRUDRoutePolicyHelperDuplicate, message: "authored HTTP CRUD route-policy helpers must use base httpx CRUD route expansion helpers"},
		{code: basevalidation.CodeHTTPCRUDRouteRegistrarDuplicate, message: "authored HTTP CRUD route registrars must use base httpx.RegisterCRUDRoutes"},
		{code: basevalidation.CodeHTTPExactRoutePolicyHelperDuplicate, message: "authored HTTP exact route-policy helpers must use base httpx exact route append helpers"},
		{code: basevalidation.CodeHTTPMappedCRUDResourceConstructorDuplicate, message: "authored HTTP CRUD resource constructors with mapper-only closures must use base mapped httpx CRUD resource helpers"},
		{code: basevalidation.CodeHTTPRouteHandlerConstructionDuplicate, message: "typed route metadata must bind prebuilt handler deps instead of rebuilding custom handlers at request time"},
		{code: basevalidation.CodeHTTPTenantGuardedCRUDHandlerDuplicate, message: "authored tenant-guarded CRUD HTTP handlers must use base httpx.TenantGuardedListCRUDHandler"},
		{code: basevalidation.CodeHTTPSwaggerUIRegistrationDuplicate, message: "authored HTTP routers must use httpx.RegisterSwaggerUI instead of mounting Swagger UI directly"},
		{code: basevalidation.CodeHTTPCRUDRouteBindingDuplicate, message: "authored HTTP routers must use httpx.RegisterCRUDRouteBindings instead of per-resource nil-check CRUD route wiring"},
		{code: basevalidation.CodeWorkflowAuditLifecycleDuplicate, message: "authored workflow constructors must use base standard ID/audit lifecycle helpers"},
		{code: basevalidation.CodeGeneratedArtifactHeader, message: "generated Go artifacts must include monkgen header and generator metadata"},
	}
}

func validateGeneratedGoHeader(rel string, src []byte) []Violation {
	lines := strings.Split(string(src), "\n")
	headerLine := ""
	if len(lines) > 0 {
		headerLine = strings.TrimSpace(lines[0])
	}
	if headerLine != "// Code generated by monkgen. DO NOT EDIT." {
		return []Violation{{
			File:    rel,
			Line:    1,
			Code:    basevalidation.CodeGeneratedArtifactHeader,
			Message: "generated file must start with '// Code generated by monkgen. DO NOT EDIT.'",
		}}
	}
	foundGenerator := false
	for i := 0; i < len(lines) && i < 10; i++ {
		if strings.Contains(lines[i], "Generator: monkgen base.v1") {
			foundGenerator = true
			break
		}
	}
	if !foundGenerator {
		return []Violation{{
			File:    rel,
			Line:    1,
			Code:    basevalidation.CodeGeneratedArtifactHeader,
			Message: "generated file must include '// Generator: monkgen base.v1'",
		}}
	}
	return nil
}

func validateProductionGoFile(path string, rel string, dtoTypes map[string]struct{}, baseModule bool) ([]Violation, error) {
	fset := token.NewFileSet()
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(src)) == "" {
		validationRule := mustProductionRule("empty_go_file")
		return []Violation{{
			File:    rel,
			Code:    validationRule.code,
			Message: validationRule.message,
		}}, nil
	}
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		validationRule := mustProductionRule("invalid_go_file")
		return []Violation{{
			File:    rel,
			Code:    validationRule.code,
			Message: validationRule.message + ": " + err.Error(),
		}}, nil
	}
	allowances := productionAllowances(file, fset, src)
	var violations []Violation
	add := func(node ast.Node, code string, message string) {
		validationRule, ok := productionRuleByCode(code)
		line := 0
		if node != nil {
			line = fset.Position(node.Pos()).Line
		}
		if ok && validationRule.allow != "" && allowances.allowed(validationRule.allow, line) {
			return
		}
		violations = append(violations, Violation{
			File:    rel,
			Line:    line,
			Code:    code,
			Message: message,
		})
	}
	for _, violation := range importBoundaryViolations(file, rel, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, spec := range duplicateMetadataFieldBuilderVars(rel, file) {
		validationRule := mustProductionRule("metadata_field_builder_duplicate")
		add(spec, validationRule.code, validationRule.message)
	}
	for _, violation := range moduleLocalDBBootstrapViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateDBDependencyChainViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateBootstrapAuxWrapperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateEmptyBootstrapAuxViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateRouterRuntimeHelperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range standardRouteRuntimeHelperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range standardRouteMetadataHelperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range standardCRUDHookBindingHelperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateSpecCheckedRepositoryBootstrapViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateCRUDAuditLifecycleViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateCRUDConstructorWrapperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateGeneratedCRUDHandlerBootstrapViolations(path, rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateGeneratedValidatedCRUDHandlerConstructorViolations(path, rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateGeneratedValidatedCRUDHandlerBootstrapViolations(path, rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateGeneratedHookedCRUDHandlerBootstrapViolations(path, rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateGeneratedHookedCRUDHandlerConstructorViolations(path, rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateRepositoryConstructorWrapperViolations(rel, file, baseModule) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateCRUDHTTPHandlerWrapperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPPatchFieldHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPTenantHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPAuthContextHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPPermissionHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPCRUDRoutePolicyHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPCRUDRouteRegistrarViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPExactRoutePolicyHelperViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPMappedCRUDResourceConstructorViolations(path, rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPRouteHandlerConstructionViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPTenantGuardedCRUDHandlerViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPSwaggerUIRegistrationViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateHTTPCRUDRouteBindingViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	for _, violation := range duplicateWorkflowAuditLifecycleViolations(rel, file) {
		add(violation.node, violation.code, violation.message)
	}
	dtoAliases := dtoImportAliases(file)
	httpAliases := httpImportAliases(file)
	ioAliases := ioImportAliases(file)
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.CallExpr:
			code, message, ok := classifyProductionCall(n, rel, baseModule)
			if ok {
				add(n, code, message)
			}
			if isRepositoryNewRepositoryFromSpecCall(n) {
				validationRule := mustProductionRule("stale_repository_constructor")
				add(n, validationRule.code, validationRule.message)
			}
			if !rawSQLAllowedFile(rel) {
				for _, violation := range rawSQLViolations(n) {
					add(n, violation.code, violation.message)
				}
			}
			if !persistenceBoundaryAllowedFile(rel, baseModule) && directGORMCall(n) {
				validationRule := mustProductionRule("gorm_boundary_call")
				add(n, validationRule.code, validationRule.message)
			}
			for _, violation := range routerPolicyViolations(n) {
				add(n, violation.code, violation.message)
			}
			if moduleHTTPBodyReadGuard(rel, n, ioAliases) {
				validationRule := mustProductionRule("workflow_http_helper_duplicate")
				add(n, validationRule.code, validationRule.message)
			}
			if moduleHTTPDirectGinBind(rel, n, baseModule) {
				validationRule := mustProductionRule("workflow_http_helper_duplicate")
				add(n, validationRule.code, validationRule.message)
			}
		case *ast.CompositeLit:
			if serverConfigIncomplete(n) {
				validationRule, _ := productionRuleByCode("server_config_incomplete")
				add(n, validationRule.code, validationRule.message)
			}
			if productionConfigIncomplete(n) {
				validationRule, _ := productionRuleByCode("production_config_incomplete")
				add(n, validationRule.code, validationRule.message)
			}
			if crudAuthorizationMissing(n) {
				validationRule, _ := productionRuleByCode("crud_authorization_missing")
				add(n, validationRule.code, validationRule.message)
			}
			if tenantFieldClientWritable(n) {
				validationRule, _ := productionRuleByCode("tenant_requestable_field")
				add(n, validationRule.code, validationRule.message)
			}
		case *ast.Ident:
			if n.Name == "SearchField" {
				validationRule, _ := productionRuleByCode("legacy_search_field")
				add(n, validationRule.code, validationRule.message)
			}
		case *ast.SelectorExpr:
			if missingDTOType(n, dtoAliases, dtoTypes) {
				validationRule := mustProductionRule("missing_dto_type")
				add(n, validationRule.code, fmt.Sprintf("%s: %s", validationRule.message, n.Sel.Name))
			}
			if usecaseHTTPStatusConstant(rel, n, httpAliases) {
				validationRule := mustProductionRule("usecase_http_status_constant")
				add(n, validationRule.code, validationRule.message)
			}
		case *ast.FuncDecl:
			if duplicateWorkflowHTTPHelper(rel, n) {
				validationRule := mustProductionRule("workflow_http_helper_duplicate")
				add(n, validationRule.code, validationRule.message)
			}
			if duplicateMetadataFieldBuilder(rel, n) {
				validationRule := mustProductionRule("metadata_field_builder_duplicate")
				add(n, validationRule.code, validationRule.message)
			}
		}
		return true
	})
	if strings.HasSuffix(filepath.ToSlash(rel), ".swagger.gen.go") {
		violations = append(violations, validateSwaggerContract(file, fset, rel, dtoTypes)...)
	}
	return violations, nil
}

func duplicateMetadataFieldBuilder(rel string, fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil || fn.Body == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/domain/") {
		return false
	}
	if !strings.HasSuffix(fn.Name.Name, "Field") && !strings.HasSuffix(fn.Name.Name, "field") && fn.Name.Name != "BaseResource" && !returnsMetadataFieldDefinition(fn) {
		return false
	}
	for _, stmt := range fn.Body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok {
			continue
		}
		for _, result := range ret.Results {
			call, ok := result.(*ast.CallExpr)
			if !ok {
				continue
			}
			if metadataSelectorCall(call.Fun) {
				return true
			}
			if metadataCompositeLiteral(result) {
				return true
			}
		}
	}
	return false
}

func duplicateMetadataFieldBuilderVars(rel string, file *ast.File) []ast.Node {
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/domain/") || !strings.HasSuffix(rel, "resource_definition.go") || file == nil {
		return nil
	}
	var out []ast.Node
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok || len(valueSpec.Names) == 0 {
				continue
			}
			if metadataFieldBuilderValueSpec(valueSpec) {
				out = append(out, valueSpec)
			}
		}
	}
	return out
}

func moduleLocalDBBootstrapViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/repository/postgres/db.go" {
		return nil
	}
	driverImport := false
	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "gorm.io/driver/postgres" {
			driverImport = true
			break
		}
	}
	var violations []sourceViolation
	if driverImport {
		validationRule := mustProductionRule("module_local_db_bootstrap_duplicate")
		violations = append(violations, sourceViolation{
			node:    file,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return violations
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if directModuleLocalGORMOpen(call) {
			validationRule := mustProductionRule("module_local_db_bootstrap_duplicate")
			violations = append(violations, sourceViolation{
				node:    call,
				code:    validationRule.code,
				message: validationRule.message,
			})
			return false
		}
		return true
	})
	return violations
}

func duplicateDBDependencyChainViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" && rel != "cmd/server/main.go" {
		return nil
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		for _, node := range duplicateDBDependencyChainNodes(fn) {
			validationRule := mustProductionRule("db_dependency_chain_duplicate")
			violations = append(violations, sourceViolation{
				node:    node,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
	}
	return violations
}

func duplicateRouterRuntimeHelperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !duplicatesRouterRuntimeHelperAssembly(fn) {
			continue
		}
		validationRule := mustProductionRule("router_runtime_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
	}
	return violations
}

func standardRouteMetadataHelperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "module.go" {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if directDefaultDocsStandardRouteMetadataCall(call) {
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: "standard typed-plus-swagger route metadata publication on the default docs path must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes)",
			})
		}
		if directStandardRouteMetadataCall(call) {
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: "standard typed route metadata publication must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes())",
			})
		}
		return true
	})
	return violations
}

func standardRouteRuntimeHelperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "module.go" {
		return nil
	}
	hasSwaggerHelper := moduleUsesSwaggerRouteMetadataHelper(file)
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if directNoopStandardRouteRuntimeCall(call) {
			message := "standard zero-dependency typed route runtime publication without module-specific readiness must use app.RegisterStandardRouteRuntimeWithDefaultReadiness(...)"
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel != nil && selector.Sel.Name == "RegisterStandardRouteRuntimeWithSwagger" {
				message = "standard zero-dependency typed-plus-swagger route runtime publication without module-specific readiness must use app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(...)"
			}
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: message,
			})
		}
		if directStandardRouteRuntimeCall(call) {
			message := "standard zero-dependency typed route runtime publication must use app.RegisterStandardRouteRuntime(...)"
			if hasSwaggerHelper {
				message = "standard zero-dependency typed-plus-swagger route runtime publication must use app.RegisterStandardRouteRuntimeWithSwagger(...)"
			}
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: message,
			})
		}
		if defaultDocsStandardRouteRuntimeHelperCall(call) {
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: "standard zero-dependency typed-plus-swagger route runtime publication on the default docs path must use app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...)",
			})
		}
		if publishedDefaultReadinessStandardRouteRuntimeHelperCall(call) {
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: "standard zero-dependency typed route runtime publication without custom runtime naming must use app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(httpapi.Routes())",
			})
		}
		if publishedDefaultDocsStandardRouteRuntimeHelperCall(call) {
			violations = append(violations, sourceViolation{
				node:    call,
				code:    basevalidation.CodeModuleContractMissing,
				message: "standard zero-dependency typed-plus-swagger route runtime publication on the default docs path without custom runtime naming must use app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes)",
			})
		}
		return true
	})
	return violations
}

func standardCRUDHookBindingHelperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "module.go" {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return true
		}
		switch sel.Sel.Name {
		case "RegisterHookBinding":
			if len(call.Args) >= 1 && conventionalCRUDHookNameLiteral(call.Args[0]) {
				violations = append(violations, sourceViolation{
					node:    call,
					code:    basevalidation.CodeModuleContractMissing,
					message: "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)",
				})
			}
		case "RegisterHookBindings":
			if registerHookBindingsContainsConventionalCRUDName(call.Args) {
				violations = append(violations, sourceViolation{
					node:    call,
					code:    basevalidation.CodeModuleContractMissing,
					message: "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)",
				})
			}
		}
		return true
	})
	return violations
}

func conventionalCRUDHookNameLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	value := strings.Trim(lit.Value, `"`)
	return regexp.MustCompile(`^[a-z0-9_]+\.(before_create|before_update|before_patch|business_rule|after_create|after_update|after_patch)$`).MatchString(value)
}

func registerHookBindingsContainsConventionalCRUDName(args []ast.Expr) bool {
	for _, arg := range args {
		switch node := arg.(type) {
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "NamedHook" || len(node.Args) == 0 {
				continue
			}
			if conventionalCRUDHookNameLiteral(node.Args[0]) {
				return true
			}
		case *ast.CompositeLit:
			if exprSource(node.Type) != "base.NamedHook" {
				continue
			}
			for _, elt := range node.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok || exprSource(kv.Key) != "Name" {
					continue
				}
				if conventionalCRUDHookNameLiteral(kv.Value) {
					return true
				}
			}
		}
	}
	return false
}

func directDefaultDocsStandardRouteMetadataCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 2 {
		return false
	}
	if exprSource(call.Args[0]) != "httpapi.Routes()" {
		return false
	}
	if sel.Sel.Name == "RegisterStandardRouteMetadataWithDocsSwagger" {
		return exprSource(call.Args[1]) == "httpapi.SwaggerRoutes"
	}
	if sel.Sel.Name != "RegisterStandardRouteMetadataWithSwagger" {
		return false
	}
	swaggerCall, ok := call.Args[1].(*ast.CallExpr)
	if !ok {
		return false
	}
	swaggerSel, ok := swaggerCall.Fun.(*ast.SelectorExpr)
	if !ok || swaggerSel.Sel == nil || swaggerSel.Sel.Name != "SwaggerRoutes" {
		return false
	}
	swaggerPkg, ok := swaggerSel.X.(*ast.Ident)
	if !ok || swaggerPkg.Name != "httpapi" || len(swaggerCall.Args) != 1 {
		return false
	}
	lit, ok := swaggerCall.Args[0].(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && strings.Trim(lit.Value, `"`) == "docs"
}

func directStandardRouteMetadataCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	if sel.Sel.Name == "RegisterStandardRouteMetadata" {
		appIdent, ok := sel.X.(*ast.Ident)
		return ok && appIdent.Name == "app" && len(call.Args) == 1 && exprSource(call.Args[0]) == "httpapi.Routes()"
	}
	if sel.Sel.Name != "RegisterRouteMetadata" {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 2 {
		return false
	}
	first := exprSource(call.Args[0])
	second := exprSource(call.Args[1])
	switch {
	case first == "httpapi.Routes()" && second == "nil":
		return true
	case strings.HasPrefix(first, "httpapi.Routes(") && strings.HasPrefix(second, "httpapi.SwaggerRoutes("):
		return true
	case first == "nil" && strings.HasPrefix(second, "httpapi.SwaggerRoutes("):
		return true
	default:
		return false
	}
}

func defaultDocsStandardRouteRuntimeHelperCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness" {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 3 {
		return false
	}
	if exprSource(call.Args[1]) != "httpapi.Routes()" {
		return false
	}
	swaggerCall, ok := call.Args[2].(*ast.CallExpr)
	if !ok {
		return false
	}
	swaggerSel, ok := swaggerCall.Fun.(*ast.SelectorExpr)
	if !ok || swaggerSel.Sel == nil || swaggerSel.Sel.Name != "SwaggerRoutes" {
		return false
	}
	swaggerPkg, ok := swaggerSel.X.(*ast.Ident)
	if !ok || swaggerPkg.Name != "httpapi" || len(swaggerCall.Args) != 1 {
		return false
	}
	lit, ok := swaggerCall.Args[0].(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && strings.Trim(lit.Value, `"`) == "docs"
}

func publishedDefaultReadinessStandardRouteRuntimeHelperCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterStandardRouteRuntimeWithDefaultReadiness" {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 2 {
		return false
	}
	if _, ok := call.Args[0].(*ast.BasicLit); !ok {
		return false
	}
	return exprSource(call.Args[1]) == "httpapi.Routes()"
}

func publishedDefaultDocsStandardRouteRuntimeHelperCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness" {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 3 {
		return false
	}
	if _, ok := call.Args[0].(*ast.BasicLit); !ok {
		return false
	}
	return exprSource(call.Args[1]) == "httpapi.Routes()" && exprSource(call.Args[2]) == "httpapi.SwaggerRoutes"
}

func directStandardRouteRuntimeCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterRouteRuntime" {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" || len(call.Args) != 3 {
		return false
	}
	if exprSource(call.Args[2]) != "httpapi.Routes()" {
		return false
	}
	lit, ok := call.Args[1].(*ast.CompositeLit)
	if !ok || exprSource(lit.Type) != "base.RouteRuntimeConfig" {
		return false
	}
	hasEnableSecurity := false
	hasAccessLogs := false
	hasHealth := false
	hasReadiness := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		switch exprSource(kv.Key) {
		case "EnableSecurity":
			hasEnableSecurity = exprSource(kv.Value) == "true"
		case "AccessLogs":
			hasAccessLogs = exprSource(kv.Value) == "true"
		case "Health":
			hasHealth = exprSource(kv.Value) == "true"
		case "Readiness":
			hasReadiness = strings.HasPrefix(exprSource(kv.Value), "map[string]base.HealthCheck{")
		}
	}
	return hasEnableSecurity && hasAccessLogs && hasHealth && hasReadiness
}

func directNoopStandardRouteRuntimeCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	appIdent, ok := sel.X.(*ast.Ident)
	if !ok || appIdent.Name != "app" {
		return false
	}
	switch sel.Sel.Name {
	case "RegisterStandardRouteRuntime":
		return len(call.Args) == 4 &&
			isNoopReadinessFuncLiteral(call.Args[2]) &&
			exprSource(call.Args[3]) == "httpapi.Routes()"
	case "RegisterStandardRouteRuntimeWithSwagger":
		return len(call.Args) == 5 &&
			isNoopReadinessFuncLiteral(call.Args[2]) &&
			exprSource(call.Args[3]) == "httpapi.Routes()"
	default:
		return false
	}
}

func isNoopReadinessFuncLiteral(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Type == nil || fn.Type.Params == nil || fn.Type.Results == nil || fn.Body == nil {
		return false
	}
	if len(fn.Type.Params.List) != 1 || len(fn.Type.Results.List) != 1 {
		return false
	}
	if exprSource(fn.Type.Params.List[0].Type) != "context.Context" || exprSource(fn.Type.Results.List[0].Type) != "error" {
		return false
	}
	if len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	ident, ok := ret.Results[0].(*ast.Ident)
	return ok && ident.Name == "nil"
}

func moduleUsesSwaggerRouteMetadataHelper(file *ast.File) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterSwaggerRouteMetadata" || len(call.Args) != 1 {
			return true
		}
		if strings.HasPrefix(exprSource(call.Args[0]), "httpapi.SwaggerRoutes(") {
			found = true
			return false
		}
		return true
	})
	return found
}

func exprSource(expr ast.Expr) string {
	var b strings.Builder
	_ = printer.Fprint(&b, token.NewFileSet(), expr)
	return strings.TrimSpace(b.String())
}

func duplicateEmptyBootstrapAuxViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || !emptyBootstrapAuxType(typeSpec) {
				continue
			}
			validationRule := mustProductionRule("empty_bootstrap_aux_duplicate")
			violations = append(violations, sourceViolation{
				node:    typeSpec,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
	}
	return violations
}

func duplicateBootstrapAuxWrapperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || !bootstrapAuxWrapperType(typeSpec) {
				continue
			}
			validationRule := mustProductionRule("bootstrap_aux_wrapper_duplicate")
			violations = append(violations, sourceViolation{
				node:    typeSpec,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
	}
	return violations
}

func duplicateCRUDAuditLifecycleViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") && !strings.Contains(rel, "internal/usecase/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		kv, ok := node.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return true
		}
		fn, ok := kv.Value.(*ast.FuncLit)
		if !ok || fn.Body == nil {
			return true
		}
		switch key.Name {
		case "BeforeAdd":
			if duplicatesStandardBeforeAddLifecycle(fn) {
				validationRule := mustProductionRule("crud_audit_lifecycle_duplicate")
				violations = append(violations, sourceViolation{
					node:    kv,
					code:    validationRule.code,
					message: validationRule.message,
				})
			}
		case "BeforeWrite":
			if duplicatesStandardBeforeWriteLifecycle(fn) {
				validationRule := mustProductionRule("crud_audit_lifecycle_duplicate")
				violations = append(violations, sourceViolation{
					node:    kv,
					code:    validationRule.code,
					message: validationRule.message,
				})
			}
		}
		return true
	})
	return violations
}

func duplicateCRUDConstructorWrapperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/usecase/") && !strings.Contains(rel, "internal/bootstrap/") && !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !duplicatesCRUDConstructorWrapper(call) {
			return true
		}
		validationRule := mustProductionRule("crud_constructor_wrapper_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || (!duplicatesCRUDConstructorWrapperFunc(rel, fn) &&
			!duplicatesCRUDUseCaseWrapperFunc(rel, fn) &&
			!duplicatesSpecCheckedCRUDAssemblyFunc(rel, fn)) {
			return true
		}
		validationRule := mustProductionRule("crud_constructor_wrapper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateGeneratedCRUDHandlerBootstrapViolations(path, rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	if !moduleHasGeneratedCRUDHandlers(path, rel) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || !duplicatesGeneratedCRUDHandlerBootstrapAssembly(fn) {
			return true
		}
		validationRule := mustProductionRule("generated_crud_handler_bootstrap_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateGeneratedValidatedCRUDHandlerConstructorViolations(path, rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	if !moduleHasGeneratedValidatedCRUDHandlers(path, rel) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !generatedValidatedCRUDHandlerConstructorCall(call.Fun) &&
			!(generatedValidatedCRUDHandlerHelperConstructorCall(call.Fun) && !strings.Contains(rel, "internal/api/httpapi/handlers/")) {
			return true
		}
		validationRule := mustProductionRule("generated_validated_crud_handler_constructor_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateGeneratedValidatedCRUDHandlerBootstrapViolations(path, rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	if !moduleHasGeneratedValidatedCRUDHandlerSet(path, rel) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || !duplicatesGeneratedValidatedCRUDHandlerBootstrapAssembly(fn) {
			return true
		}
		validationRule := mustProductionRule("generated_validated_crud_handler_bootstrap_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateGeneratedHookedCRUDHandlerConstructorViolations(path, rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	if !moduleHasGeneratedHookedCRUDHandlers(path, rel) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !generatedHookedCRUDHandlerConstructorCall(call.Fun) &&
			!(generatedHookedCRUDHandlerHelperConstructorCall(call.Fun) && !strings.Contains(rel, "internal/api/httpapi/handlers/")) {
			return true
		}
		validationRule := mustProductionRule("generated_hooked_crud_handler_constructor_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateGeneratedHookedCRUDHandlerBootstrapViolations(path, rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	if !moduleHasGeneratedHookedCRUDHandlerSet(path, rel) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || !duplicatesGeneratedHookedCRUDHandlerBootstrapAssembly(fn) {
			return true
		}
		validationRule := mustProductionRule("generated_hooked_crud_handler_bootstrap_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateSpecCheckedRepositoryBootstrapViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/bootstrap/app.go" {
		return nil
	}
	importsBaseRepository := false
	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "github.com/irovee/starter-base/repository" {
			importsBaseRepository = true
			break
		}
	}
	if !importsBaseRepository {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !specCheckedRepositoryFactoryCall(call.Fun) {
			return true
		}
		validationRule := mustProductionRule("spec_checked_repository_bootstrap_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func validateSpecCheckedRepositorySlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeSpecCheckedRepositoryBootstrapDuplicate,
			Message: err.Error(),
		}}
	}
	if !strings.Contains(string(data), "basedb.NewSpecCheckedRepository(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeSpecCheckedRepositoryBootstrapDuplicate,
		Message: "spec-checked repository construction in cmd/server must use basedb.NewSpecCheckedRepositorySlot plus basedb.LoadSpecCheckedRepositories",
	}}
}

func validateGlobalServiceFactoryMutationInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	if !regexp.MustCompile(`service\.Set[A-Za-z0-9_]+Factory\(`).Match(data) {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "cmd/server must not mutate process-global service factories; inject providers or clients through module deps instead",
	}}
}

func validateSlotValueMutatorCallsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	if slotValueMutatorCallCountInServer(string(data)) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "slot-loaded runtime values in cmd/server must be fully configured inside their constructor slot; do not call mutator setters on .Value() results",
	}}
}

func validateCheckedValueSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directCheckedValueConstructorCountInServer(serverSrc) < 2 || strings.Contains(serverSrc, "basedb.LoadCheckedValues(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "batch checked repository/store construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues",
	}}
}

func validateDirectRepoConstructionInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directRepoConstructorCallCountInServer(serverSrc) < 1 && directRepoStructLiteralCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "repository/store construction in cmd/server must use basedb.NewValueSlot or basedb.NewCheckedValueSlot plus basedb.LoadValues or basedb.LoadCheckedValues instead of direct postgres constructors or repo literals",
	}}
}

func validateValueSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directValueConstructorCountInServer(serverSrc) < 2 || strings.Contains(serverSrc, "basedb.LoadValues(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "batch repository/store construction in cmd/server must use basedb.NewValueSlot plus basedb.LoadValues",
	}}
}

func validateLiftedRepoBackedServiceSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directRepoBackedServiceLiteralCountInServer(serverSrc) < 2 || strings.Contains(serverSrc, "basedb.NewLiftedDBBackedValueSlot(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "batch repo-backed service construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot plus basedb.LoadValues",
	}}
}

func validateSpecCheckedCRUDResourceSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directSpecCheckedCRUDResourceConstructorCountInServer(serverSrc) < 2 || strings.Contains(serverSrc, "basedb.LoadCheckedValues(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "batch spec-checked CRUD resource construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues",
	}}
}

func validateAdaptedValueSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directAdaptedValueConstructorCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "adapted repository/store construction in cmd/server must use basedb.NewAdapted*Slot helpers plus basedb.LoadCheckedValues",
	}}
}

func validateCapturedValueSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directCapturedValueConstructorCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "usecase/service construction in cmd/server must use basedb.NewCapturedValueSlot plus basedb.LoadCapturedValues",
	}}
}

func validateCapturedSlotLoadersInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if capturedSlotDBLoaderCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "captured slot loading in cmd/server must use basedb.LoadCapturedValues or basedb.LoadCapturedCheckedValues instead of DB-oriented slot loaders",
	}}
}

func validateHandlerConstructionInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directHandlerConstructorCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "handler construction in cmd/server must use basedb.NewCapturedValueSlot or basedb.NewAdapted*Slot plus the standard slot loaders",
	}}
}

func validateCapturedCheckedValueSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directCapturedCheckedValueConstructorCountInServer(serverSrc) < 1 {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "checked usecase/service construction in cmd/server must use basedb.NewCapturedCheckedValueSlot plus basedb.LoadCapturedCheckedValues",
	}}
}

func validateLiftedOrBoundSecondArgSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if directLiftedOrBoundSecondArgValueConstructorCountInServer(serverSrc) < 2 ||
		strings.Contains(serverSrc, "basedb.NewLiftedDBBackedValueSlot(") ||
		strings.Contains(serverSrc, "basedb.NewBoundSecondArgDBBackedValueSlot(") ||
		strings.Contains(serverSrc, "basedb.NewBoundSecondArgCheckedDBBackedValueSlot(") ||
		strings.Contains(serverSrc, "basedb.NewBoundSecondArgDBBackedValueValueSlot(") ||
		strings.Contains(serverSrc, "basedb.NewBoundSecondArgCheckedDBBackedValueValueSlot(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "batch lifted or bound-second DB-backed construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot or basedb.NewBoundSecondArg*Slot helpers plus basedb.LoadValues or basedb.LoadCheckedValues",
	}}
}

func validateAdaptedBoundFirstArgSlotsInCmdServer(moduleDir string) []Violation {
	if isBaseModule(moduleDir) {
		return nil
	}
	path := filepath.Join(moduleDir, "cmd", "server", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Violation{{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: err.Error(),
		}}
	}
	serverSrc := string(data)
	if !strings.Contains(serverSrc, "basedb.NewAdaptedBoundFirstArgCheckedDBBackedValue(") {
		return nil
	}
	return []Violation{{
		File:    "cmd/server/main.go",
		Code:    basevalidation.CodeModuleContractMissing,
		Message: "adapted bound-first DB-backed construction in cmd/server must use basedb.NewAdaptedBoundFirstArgCheckedDBBackedValueSlot plus basedb.LoadCheckedValues",
	}}
}

func duplicateRepositoryConstructorWrapperViolations(rel string, file *ast.File, baseModule bool) []sourceViolation {
	if baseModule || file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/repository/postgres/") || !strings.HasSuffix(rel, "_repo.go") {
		return nil
	}
	methodsByType := map[string]int{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil {
			continue
		}
		typeName, ok := receiverTypeName(fn)
		if !ok {
			continue
		}
		methodsByType[typeName]++
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !duplicatesRepositoryConstructorWrapper(fn) {
			continue
		}
		repoType, ok := constructorRepositoryTypeName(fn)
		if ok && methodsByType[repoType] > 0 {
			continue
		}
		validationRule := mustProductionRule("repository_constructor_wrapper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
	}
	return violations
}

func constructorRepositoryTypeName(fn *ast.FuncDecl) (string, bool) {
	if fn == nil || fn.Type == nil || fn.Type.Results == nil || len(fn.Type.Results.List) == 0 {
		return "", false
	}
	result := fn.Type.Results.List[0]
	star, ok := result.Type.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	ident, ok := star.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	return ident.Name, true
}

func duplicateWorkflowAuditLifecycleViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/usecase/") && !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		lit, ok := node.(*ast.CompositeLit)
		if !ok || (!duplicatesEmbeddedBaseModelWorkflowLifecycle(lit) &&
			!duplicatesDirectWorkflowLifecycle(lit) &&
			!duplicatesDirectWorkflowNowCommand(lit)) {
			return true
		}
		validationRule := mustProductionRule("workflow_audit_lifecycle_duplicate")
		violations = append(violations, sourceViolation{
			node:    lit,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateCRUDHTTPHandlerWrapperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/handlers/") {
		return nil
	}
	typeSpecs := map[string]*ast.TypeSpec{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || !plainCRUDHTTPHandlerWrapperType(typeSpec) {
				continue
			}
			typeSpecs[typeSpec.Name.Name] = typeSpec
		}
	}
	if len(typeSpecs) == 0 {
		return nil
	}
	methodsByType := map[string]map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil {
			continue
		}
		typeName, ok := receiverTypeName(fn)
		if !ok {
			continue
		}
		if _, exists := typeSpecs[typeName]; !exists || !plainCRUDHTTPHandlerMethod(fn) {
			continue
		}
		if methodsByType[typeName] == nil {
			methodsByType[typeName] = map[string]bool{}
		}
		methodsByType[typeName][fn.Name.Name] = true
	}
	required := []string{"Create", "GetByID", "List", "Update", "Patch", "Delete"}
	var violations []sourceViolation
	for typeName, typeSpec := range typeSpecs {
		methods := methodsByType[typeName]
		if len(methods) == 0 {
			continue
		}
		complete := true
		for _, name := range required {
			if !methods[name] {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		validationRule := mustProductionRule("crud_http_handler_wrapper_duplicate")
		violations = append(violations, sourceViolation{
			node:    typeSpec,
			code:    validationRule.code,
			message: validationRule.message,
		})
	}
	return violations
}

func duplicateHTTPPatchFieldHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/handlers/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != "patchFieldsFromDTO" {
			return true
		}
		validationRule := mustProductionRule("http_patch_field_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPTenantHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			return true
		}
		switch fn.Name.Name {
		case "requireTenant", "tenantFromClaimsOrHeader", "tenantFromHeader":
		default:
			return true
		}
		validationRule := mustProductionRule("http_tenant_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPAuthContextHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	authAliases := authImportAliases(file)
	if len(authAliases) == 0 {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "ClaimsFromContext" {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if _, ok := authAliases[pkg.Name]; !ok {
			return true
		}
		validationRule := mustProductionRule("http_auth_context_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPPermissionHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			return true
		}
		switch fn.Name.Name {
		case "hasPermission", "hasEducationPermission", "permissionInList", "permissionInScope", "splitPermissionHeader":
			validationRule := mustProductionRule("http_permission_helper_duplicate")
			violations = append(violations, sourceViolation{
				node:    fn,
				code:    validationRule.code,
				message: validationRule.message,
			})
			return true
		default:
			if !duplicatesRouteRuleHeaderPermissionWrapper(fn) &&
				!duplicatesWorkflowPermissionGuardWrapper(fn) &&
				!duplicatesExactRouteAnyPermissionWrapper(fn) {
				return true
			}
		}
		validationRule := mustProductionRule("http_permission_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicatesRouteRuleHeaderPermissionWrapper(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasMatchRouteRule := false
	hasPermissionInHeader := false
	hasWriteError := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selectorMatches(call.Fun, "httpx", "MatchRouteRule") {
			hasMatchRouteRule = true
		}
		if selectorMatches(call.Fun, "auth", "PermissionInHeader") {
			hasPermissionInHeader = true
		}
		if selectorMatches(call.Fun, "httpx", "WriteError") {
			hasWriteError = true
		}
		return !(hasMatchRouteRule && hasPermissionInHeader && hasWriteError)
	})
	return hasMatchRouteRule && hasPermissionInHeader && hasWriteError
}

func duplicatesWorkflowPermissionGuardWrapper(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	switch fn.Name.Name {
	case "requirePermission", "requireAnyPermission":
	default:
		return false
	}
	hasWriteError := false
	hasNext := false
	hasAbort := false
	hasPermissionGuard := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.CallExpr:
			if selectorMatches(n.Fun, "httpx", "WriteError") {
				hasWriteError = true
			}
			if selectorMatches(n.Fun, "c", "Next") {
				hasNext = true
			}
			if selectorMatches(n.Fun, "c", "Abort") {
				hasAbort = true
			}
			if ident, ok := n.Fun.(*ast.Ident); ok && ident.Name == "requestHasPermission" {
				hasPermissionGuard = true
			}
		case *ast.RangeStmt:
			if _, ok := n.X.(*ast.Ident); ok {
				hasPermissionGuard = true
			}
		}
		return !(hasWriteError && hasNext && hasAbort && hasPermissionGuard)
	})
	return hasWriteError && hasNext && hasAbort && hasPermissionGuard
}

func duplicatesExactRouteAnyPermissionWrapper(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasRequireExactRouteRule := false
	hasRequestHasPermission := false
	hasWriteError := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selectorMatches(call.Fun, "httpx", "RequireExactRouteRule") {
			hasRequireExactRouteRule = true
		}
		if selectorMatches(call.Fun, "httpx", "WriteError") {
			hasWriteError = true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "requestHasPermission" {
			hasRequestHasPermission = true
		}
		return !(hasRequireExactRouteRule && hasRequestHasPermission && hasWriteError)
	})
	return hasRequireExactRouteRule && hasRequestHasPermission && hasWriteError
}

func selectorMatches(fun ast.Expr, pkg string, name string) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != name {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == pkg
}

func duplicateHTTPCRUDRoutePolicyHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Body == nil {
			return true
		}
		switch {
		case fn.Name.Name == "addCRUDPolicy":
		case fn.Name.Name == "appendCRUDPolicy":
		case strings.Contains(fn.Name.Name, "GeneratedWrite"):
		case strings.Contains(fn.Name.Name, "DirectPatch"):
		default:
			return true
		}
		validationRule := mustProductionRule("http_crud_route_policy_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPCRUDRouteRegistrarViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			return true
		}
		if fn.Name.Name != "RegisterCRUD" {
			return true
		}
		validationRule := mustProductionRule("http_crud_route_registrar_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	if strings.HasSuffix(rel, "/router.go") {
		violations = append(violations, duplicateHTTPCRUDRouteWiringViolations(file)...)
	}
	return violations
}

type crudRouteCall struct {
	node        ast.Node
	handlerBase string
	pathBase    string
	op          string
}

func duplicateHTTPCRUDRouteWiringViolations(file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	groups := map[string][]crudRouteCall{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		info, ok := directCRUDRouteCall(call)
		if !ok {
			return true
		}
		key := info.handlerBase + "|" + info.pathBase
		groups[key] = append(groups[key], info)
		return true
	})

	var violations []sourceViolation
	validationRule := mustProductionRule("http_crud_route_registrar_duplicate")
	for _, calls := range groups {
		if !formsDirectCRUDRouteSet(calls) {
			continue
		}
		for _, call := range calls {
			violations = append(violations, sourceViolation{
				node:    call.node,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
	}
	return violations
}

func directCRUDRouteCall(call *ast.CallExpr) (crudRouteCall, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || len(call.Args) < 2 {
		return crudRouteCall{}, false
	}
	httpMethod := sel.Sel.Name
	switch httpMethod {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return crudRouteCall{}, false
	}
	path, ok := stringLiteralValue(call.Args[0])
	if !ok {
		return crudRouteCall{}, false
	}
	handlerSel, ok := call.Args[1].(*ast.SelectorExpr)
	if !ok || handlerSel.Sel == nil {
		return crudRouteCall{}, false
	}
	handlerBase := selectorExprString(handlerSel.X)
	if handlerBase == "" {
		return crudRouteCall{}, false
	}
	op, pathBase, ok := crudRouteOperation(httpMethod, path, handlerSel.Sel.Name)
	if !ok {
		return crudRouteCall{}, false
	}
	return crudRouteCall{
		node:        call,
		handlerBase: handlerBase,
		pathBase:    pathBase,
		op:          op,
	}, true
}

func crudRouteOperation(httpMethod, path, handlerMethod string) (string, string, bool) {
	switch {
	case httpMethod == "GET" && handlerMethod == "List":
		return "list", path, true
	case httpMethod == "POST" && handlerMethod == "Create":
		return "create", path, true
	case httpMethod == "GET" && handlerMethod == "GetByID" && strings.HasSuffix(path, "/:id"):
		return "get", strings.TrimSuffix(path, "/:id"), true
	case httpMethod == "PUT" && handlerMethod == "Update" && strings.HasSuffix(path, "/:id"):
		return "update", strings.TrimSuffix(path, "/:id"), true
	case httpMethod == "PATCH" && handlerMethod == "Patch" && strings.HasSuffix(path, "/:id"):
		return "patch", strings.TrimSuffix(path, "/:id"), true
	case httpMethod == "DELETE" && handlerMethod == "Delete" && strings.HasSuffix(path, "/:id"):
		return "delete", strings.TrimSuffix(path, "/:id"), true
	default:
		return "", "", false
	}
}

func formsDirectCRUDRouteSet(calls []crudRouteCall) bool {
	if len(calls) < 4 {
		return false
	}
	ops := map[string]bool{}
	for _, call := range calls {
		ops[call.op] = true
	}
	if ops["list"] && ops["create"] && ops["get"] && ops["patch"] && ops["delete"] {
		return true
	}
	if ops["list"] && ops["create"] && ops["get"] && ops["update"] && ops["patch"] {
		return true
	}
	if ops["list"] && ops["create"] && ops["get"] && ops["update"] && ops["patch"] && ops["delete"] {
		return true
	}
	return false
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return value, true
}

func selectorExprString(expr ast.Expr) string {
	switch n := expr.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.SelectorExpr:
		left := selectorExprString(n.X)
		if left == "" || n.Sel == nil {
			return ""
		}
		return left + "." + n.Sel.Name
	default:
		return ""
	}
}

func duplicateHTTPExactRoutePolicyHelperViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			return true
		}
		switch fn.Name.Name {
		case "addPolicy", "appendPolicy":
		default:
			return true
		}
		validationRule := mustProductionRule("http_exact_route_policy_helper_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPMappedCRUDResourceConstructorViolations(path, rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	inHandlers := strings.Contains(rel, "internal/api/httpapi/handlers/")
	inHTTP := strings.Contains(rel, "internal/api/httpapi/")
	if !inHandlers && !inHTTP {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if mapperOnlyHTTPCRUDResourceConstructor(call) {
			validationRule := mustProductionRule("http_mapped_crud_resource_constructor_duplicate")
			violations = append(violations, sourceViolation{
				node:    call,
				code:    validationRule.code,
				message: validationRule.message,
			})
			return true
		}
		if inHandlers {
			if mappedPublicHTTPCRUDResourceConstructor(call) {
				validationRule := mustProductionRule("http_mapped_crud_resource_constructor_duplicate")
				violations = append(violations, sourceViolation{
					node:    call,
					code:    validationRule.code,
					message: validationRule.message,
				})
				return true
			}
			if moduleHasGeneratedCRUDHandlers(path, rel) && directPublicHTTPCRUDResourceConstructor(call) {
				validationRule := mustProductionRule("http_mapped_crud_resource_constructor_duplicate")
				violations = append(violations, sourceViolation{
					node:    call,
					code:    validationRule.code,
					message: validationRule.message,
				})
				return true
			}
		}
		return true
	})
	return violations
}

func duplicateHTTPRouteHandlerConstructionViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !(strings.HasSuffix(rel, "internal/api/httpapi/routes.go") || strings.HasSuffix(rel, "internal/api/httpapi/runtime_routes.go")) {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !typedRouteHandlerConstructionCall(call) {
			return true
		}
		validationRule := mustProductionRule("http_route_handler_construction_duplicate")
		violations = append(violations, sourceViolation{
			node:    call,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func duplicateHTTPTenantGuardedCRUDHandlerViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if !strings.Contains(rel, "internal/api/httpapi/handlers/") {
		return nil
	}
	if !fileContainsCall(file, isHTTPXNewResourceFromDomainConfigCall) ||
		!fileContainsIdentCall(file, "ensureTenantMember") ||
		!fileContainsIdentCall(file, "resolveTenantForRecord") ||
		!fileContainsSelectorCall(file, "ListByUser") {
		return nil
	}
	var violations []sourceViolation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Body == nil {
			continue
		}
		if !strings.HasPrefix(fn.Name.Name, "New") || !strings.HasSuffix(fn.Name.Name, "Handler") {
			continue
		}
		if !funcContainsCall(fn.Body, isHTTPXNewResourceFromDomainConfigCall) {
			continue
		}
		validationRule := mustProductionRule("http_tenant_guarded_crud_handler_duplicate")
		violations = append(violations, sourceViolation{
			node:    fn,
			code:    validationRule.code,
			message: validationRule.message,
		})
	}
	return violations
}

func duplicateHTTPSwaggerUIRegistrationViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	if rel != "internal/api/httpapi/router.go" {
		return nil
	}
	hasSwaggerImport := false
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "github.com/swaggo/files" || path == "github.com/swaggo/gin-swagger" {
			hasSwaggerImport = true
			break
		}
	}
	if !hasSwaggerImport {
		return nil
	}
	validationRule := mustProductionRule("http_swagger_ui_registration_duplicate")
	return []sourceViolation{{
		node:    file,
		code:    validationRule.code,
		message: validationRule.message,
	}}
}

func typedRouteHandlerConstructionCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == "buildCustomHandlers"
	case *ast.SelectorExpr:
		if fun.Sel == nil {
			return false
		}
		name := fun.Sel.Name
		return strings.HasPrefix(name, "New") && strings.HasSuffix(name, "Handler")
	default:
		return false
	}
}

func mapperOnlyHTTPCRUDResourceConstructor(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewStringIDAuditCRUDDomainResource", "NewCRUDDomainResource":
	default:
		return false
	}
	if len(call.Args) != 1 {
		return false
	}
	composite, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		return false
	}
	foundCreate := false
	foundUpdate := false
	foundPatch := false
	foundResponse := false
	for _, elt := range composite.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Create":
			foundCreate = trivialCreateMapperFunc(kv.Value)
		case "Update":
			foundUpdate = trivialMutatingMapperFunc(kv.Value)
		case "Patch":
			foundPatch = trivialMutatingMapperFunc(kv.Value)
		case "Response":
			foundResponse = trivialResponseMapperFunc(kv.Value)
		}
	}
	return foundCreate && foundUpdate && foundPatch && foundResponse
}

func mappedPublicHTTPCRUDResourceConstructor(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewMappedStringIDAuditCRUDDomainResource", "NewMappedCRUDDomainResource":
	default:
		return false
	}
	if len(call.Args) != 1 {
		return false
	}
	composite, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		return false
	}
	foundCreate := false
	foundUpdate := false
	foundPatch := false
	foundResponse := false
	foundPublic := false
	for _, elt := range composite.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "CreateMapper":
			foundCreate = true
		case "UpdateMapper":
			foundUpdate = true
		case "PatchMapper":
			foundPatch = true
		case "ToResponse", "ToResponseWithContext":
			foundResponse = true
		case "Public":
			foundPublic = isTrueIdent(kv.Value)
		}
	}
	return foundPublic && foundCreate && foundUpdate && foundPatch && foundResponse
}

func directPublicHTTPCRUDResourceConstructor(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewPublicMappedStringIDAuditCRUDDomainResource"
}

func isTrueIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "true"
}

func trivialCreateMapperFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Type == nil || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 2 {
		return false
	}
	if !isNilIdent(ret.Results[1]) {
		return false
	}
	return simpleSingleArgCall(ret.Results[0], "req")
}

func trivialMutatingMapperFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Type == nil || fn.Body == nil || len(fn.Body.List) != 2 {
		return false
	}
	exprStmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok || !simpleTwoArgCall(exprStmt.X, "entity", "req") {
		return false
	}
	ret, ok := fn.Body.List[1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	return isNilIdent(ret.Results[0])
}

func trivialResponseMapperFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Type == nil || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	return simpleSingleArgCall(ret.Results[0], "entity")
}

func simpleSingleArgCall(expr ast.Expr, argName string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	return identName(call.Args[0]) == argName
}

func simpleTwoArgCall(expr ast.Expr, firstArg, secondArg string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	return identName(call.Args[0]) == firstArg && identName(call.Args[1]) == secondArg
}

func identName(expr ast.Expr) string {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return ""
	}
	return ident.Name
}

func keyValueFieldName(expr *ast.KeyValueExpr) string {
	if expr == nil {
		return ""
	}
	switch key := expr.Key.(type) {
	case *ast.Ident:
		return key.Name
	case *ast.SelectorExpr:
		if key.Sel != nil {
			return key.Sel.Name
		}
	}
	return ""
}

func isNilIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

func duplicatesStandardBeforeAddLifecycle(fn *ast.FuncLit) bool {
	nowAliases := lifecycleNowAliases(fn)
	hasID := false
	hasCreatedAt := false
	hasUpdatedAt := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assign.Lhs {
			sel, ok := lhs.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil {
				continue
			}
			var rhs ast.Expr
			if len(assign.Rhs) == len(assign.Lhs) {
				rhs = assign.Rhs[i]
			} else if len(assign.Rhs) == 1 {
				rhs = assign.Rhs[0]
			}
			switch sel.Sel.Name {
			case "ID":
				if exprUsesDefaultIDGenerator(rhs) {
					hasID = true
				}
			case "CreatedAt":
				if exprIsNowUTC(rhs, nowAliases) {
					hasCreatedAt = true
				}
			case "UpdatedAt":
				if exprIsNowUTC(rhs, nowAliases) {
					hasUpdatedAt = true
				}
			}
		}
		return !(hasID && hasCreatedAt && hasUpdatedAt)
	})
	return hasID && hasCreatedAt && hasUpdatedAt
}

func duplicatesStandardBeforeWriteLifecycle(fn *ast.FuncLit) bool {
	nowAliases := lifecycleNowAliases(fn)
	hasUpdatedAt := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assign.Lhs {
			sel, ok := lhs.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "UpdatedAt" {
				continue
			}
			var rhs ast.Expr
			if len(assign.Rhs) == len(assign.Lhs) {
				rhs = assign.Rhs[i]
			} else if len(assign.Rhs) == 1 {
				rhs = assign.Rhs[0]
			}
			if exprIsNowUTC(rhs, nowAliases) {
				hasUpdatedAt = true
				return false
			}
		}
		return true
	})
	return hasUpdatedAt
}

func lifecycleNowAliases(fn *ast.FuncLit) map[string]struct{} {
	aliases := map[string]struct{}{}
	if fn == nil || fn.Body == nil {
		return aliases
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || ident.Name == "" {
			return true
		}
		if exprIsDirectNowUTC(assign.Rhs[0]) {
			aliases[ident.Name] = struct{}{}
		}
		return true
	})
	return aliases
}

func exprUsesDefaultIDGenerator(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "DefaultIDGenerator" {
		return false
	}
	return true
}

func duplicatesCRUDConstructorWrapper(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	if registeredPlainPublicMappedCRUDConstructorCall(call.Fun) {
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.CompositeLit)
			if !ok {
				continue
			}
			if compositeLitUsesPlainPublicMappedCRUDConfig(lit) {
				return true
			}
		}
		return false
	}
	if plainPublicMappedCRUDConstructorCall(call.Fun) {
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.CompositeLit)
			if !ok {
				continue
			}
			if compositeLitUsesPlainPublicMappedCRUDConfig(lit) {
				return true
			}
		}
		return false
	}
	if mappedCRUDConstructorFactoryCall(call.Fun) {
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.CompositeLit)
			if !ok {
				continue
			}
			if compositeLitUsesTrivialCRUDMapperWrappers(lit) {
				return true
			}
		}
		return false
	}
	if crudConstructorFactoryCall(call.Fun) {
		for _, arg := range call.Args {
			wrappedCall, ok := arg.(*ast.CallExpr)
			if !ok {
				continue
			}
			if wrappedLifecycleCall(wrappedCall.Fun) {
				return true
			}
		}
		return false
	}
	if !crudResourceConstructorFactoryCall(call.Fun) {
		return false
	}
	for _, arg := range call.Args {
		lit, ok := arg.(*ast.CompositeLit)
		if !ok {
			continue
		}
		if compositeLitUsesStringIDAuditLifecycle(lit) {
			return true
		}
	}
	return false
}

func duplicatesRepositoryConstructorWrapper(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "New") || !strings.HasSuffix(fn.Name.Name, "Repository") {
		return false
	}
	if len(fn.Body.List) < 3 {
		return false
	}
	assign, ok := fn.Body.List[0].(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
		return false
	}
	if identName(assign.Lhs[0]) != "base" || identName(assign.Lhs[1]) != "err" {
		return false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !(isSelectorCall(call, "repository", "NewRepositoryFromSpecChecked") || isSelectorCall(call, "repository", "NewRepositoryFromDomain")) {
		return false
	}
	ifStmt, ok := fn.Body.List[1].(*ast.IfStmt)
	if !ok || ifStmt.Cond == nil || ifStmt.Body == nil || len(ifStmt.Body.List) != 1 {
		return false
	}
	cond, ok := ifStmt.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ || identName(cond.X) != "err" || !isNilIdent(cond.Y) {
		return false
	}
	retErr, ok := ifStmt.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(retErr.Results) != 2 || !isNilIdent(retErr.Results[0]) || identName(retErr.Results[1]) != "err" {
		return false
	}
	ret, ok := fn.Body.List[2].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 2 || !isNilIdent(ret.Results[1]) {
		return false
	}
	unary, ok := ret.Results[0].(*ast.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return false
	}
	lit, ok := unary.X.(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 1 {
		return false
	}
	elt, ok := lit.Elts[0].(*ast.KeyValueExpr)
	if !ok || identName(elt.Key) != "BaseRepository" || identName(elt.Value) != "base" {
		return false
	}
	return true
}

func mappedCRUDConstructorFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewStringIDAuditDomainCRUDUseCase", "NewRegisteredStringIDAuditDomainCRUDUseCase":
		return true
	default:
		return false
	}
}

func plainPublicMappedCRUDConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewMappedStringIDAuditDomainCRUDUseCase"
}

func registeredPlainPublicMappedCRUDConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewRegisteredMappedStringIDAuditDomainCRUDUseCase"
}

func crudConstructorFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewDomainCRUDUseCase", "NewRegisteredDomainCRUDUseCase":
		return true
	default:
		return false
	}
}

func wrappedLifecycleCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "WithStringIDAuditLifecycle"
}

func crudResourceConstructorFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "NewCRUDDomainResource"
}

func compositeLitUsesStringIDAuditLifecycle(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "UseStringIDAuditLifecycle" {
			continue
		}
		ident, ok := kv.Value.(*ast.Ident)
		return ok && ident.Name == "true"
	}
	return false
}

func compositeLitUsesTrivialCRUDMapperWrappers(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	hasCreate := false
	hasUpdate := false
	hasPatch := false
	hasResponse := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Create":
			hasCreate = trivialCreateMapperWrapper(kv.Value)
		case "Update":
			hasUpdate = trivialMutationMapperWrapper(kv.Value)
		case "Patch":
			hasPatch = trivialMutationMapperWrapper(kv.Value)
		case "Response":
			hasResponse = trivialResponseMapperWrapper(kv.Value)
		}
	}
	return hasCreate && hasUpdate && hasPatch && hasResponse
}

func compositeLitUsesPlainPublicMappedCRUDConfig(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	hasRepo := false
	hasCreate := false
	hasUpdate := false
	hasPatch := false
	hasResponse := false
	hasPublic := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Repo":
			hasRepo = true
		case "CreateMapper":
			hasCreate = true
		case "UpdateMapper":
			hasUpdate = true
		case "PatchMapper":
			hasPatch = true
		case "ToResponse":
			hasResponse = true
		case "Public":
			ident, ok := kv.Value.(*ast.Ident)
			hasPublic = ok && ident.Name == "true"
		}
	}
	return hasRepo && hasCreate && hasUpdate && hasPatch && hasResponse && hasPublic
}

func duplicatesCRUDConstructorWrapperFunc(rel string, fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil || fn.Body == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/bootstrap/") {
		return false
	}
	name := fn.Name.Name
	if !strings.HasPrefix(name, "new") || !strings.HasSuffix(name, "Service") {
		return false
	}
	if len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) == 0 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	if bootstrapCRUDServiceFactoryCall(call.Fun) {
		return true
	}
	if !crudConstructorFactoryCall(call.Fun) {
		return false
	}
	for _, arg := range call.Args {
		wrappedCall, ok := arg.(*ast.CallExpr)
		if ok && wrappedLifecycleCall(wrappedCall.Fun) {
			return true
		}
	}
	return false
}

func duplicatesCRUDUseCaseWrapperFunc(rel string, fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil || fn.Body == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/usecase/") {
		return false
	}
	if strings.HasSuffix(rel, ".gen.go") || strings.HasSuffix(rel, "_test.go") {
		return false
	}
	if !strings.HasPrefix(fn.Name.Name, "New") {
		return false
	}
	hasBaseCRUDFactoryCall := false
	returnsWrappedBaseCRUD := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if embeddedCRUDUseCaseFactoryCall(typed.Fun) {
				hasBaseCRUDFactoryCall = true
			}
		case *ast.ReturnStmt:
			if len(typed.Results) == 0 {
				return true
			}
			unary, ok := typed.Results[0].(*ast.UnaryExpr)
			if !ok || unary.Op != token.AND {
				return true
			}
			lit, ok := unary.X.(*ast.CompositeLit)
			if !ok || !returnsEmbeddedBaseCRUDUseCase(lit) {
				return true
			}
			returnsWrappedBaseCRUD = true
		}
		return true
	})
	return hasBaseCRUDFactoryCall && returnsWrappedBaseCRUD
}

func duplicatesSpecCheckedCRUDAssemblyFunc(rel string, fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/bootstrap/") {
		return false
	}
	specCheckedRepos := map[string]struct{}{}
	duplicates := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Rhs) != 1 {
				return true
			}
			call, ok := typed.Rhs[0].(*ast.CallExpr)
			if !ok || !specCheckedRepositoryFactoryCall(call.Fun) {
				return true
			}
			for _, lhs := range typed.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name == "_" {
					continue
				}
				specCheckedRepos[ident.Name] = struct{}{}
			}
		case *ast.CallExpr:
			if !specCheckedCRUDUseCaseFactoryCall(typed.Fun) || len(typed.Args) == 0 {
				return true
			}
			repoIdent, ok := typed.Args[0].(*ast.Ident)
			if !ok {
				return true
			}
			if _, exists := specCheckedRepos[repoIdent.Name]; exists {
				duplicates = true
				return false
			}
		}
		return true
	})
	return duplicates
}

func duplicatesGeneratedCRUDHandlerBootstrapAssembly(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasOldRuntimeHelper := false
	specCheckedRepos := map[string]struct{}{}
	hasGeneratedHandlers := false
	specCheckedRouterRepos := 0
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Rhs) != 1 {
				return true
			}
			call, ok := typed.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			if generatedCRUDRuntimeHelperCall(call.Fun) {
				hasOldRuntimeHelper = true
			}
			if generatedCRUDHandlersFactoryCall(call.Fun) {
				hasGeneratedHandlers = true
				return true
			}
			if !specCheckedRepositoryFactoryCall(call.Fun) {
				return true
			}
			for _, lhs := range typed.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name == "_" {
					continue
				}
				specCheckedRepos[ident.Name] = struct{}{}
			}
		case *ast.CallExpr:
			if generatedCRUDRuntimeHelperCall(typed.Fun) {
				hasOldRuntimeHelper = true
			}
			if !httpapiNewRouterCall(typed.Fun) || len(typed.Args) == 0 {
				return true
			}
			lit, ok := typed.Args[0].(*ast.CompositeLit)
			if !ok {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				if key.Name == "GeneratedCRUDHandlers" {
					hasGeneratedHandlers = true
					continue
				}
				if !strings.HasSuffix(key.Name, "Repository") {
					continue
				}
				ident, ok := kv.Value.(*ast.Ident)
				if !ok {
					continue
				}
				if _, exists := specCheckedRepos[ident.Name]; exists {
					specCheckedRouterRepos++
				}
			}
		}
		return true
	})
	if hasOldRuntimeHelper && specCheckedRouterRepos == 0 {
		return true
	}
	return !hasGeneratedHandlers && specCheckedRouterRepos >= 3
}

func duplicatesGeneratedValidatedCRUDHandlerBootstrapAssembly(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasOldRuntimeHelper := false
	specCheckedRepos := map[string]struct{}{}
	validatedHandlerCount := 0
	directGeneratedValidatedHelper := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Rhs) != 1 {
				return true
			}
			call, ok := typed.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			if generatedValidatedCRUDRuntimeHelperCall(call.Fun) {
				hasOldRuntimeHelper = true
			}
			if generatedValidatedCRUDHandlersFactoryCall(call.Fun) {
				validatedHandlerCount = 3
				return false
			}
			if specCheckedRepositoryFactoryCall(call.Fun) {
				for _, lhs := range typed.Lhs {
					ident, ok := lhs.(*ast.Ident)
					if !ok || ident.Name == "_" {
						continue
					}
					specCheckedRepos[ident.Name] = struct{}{}
				}
				return true
			}
			if !validatedCRUDWrapperFactoryCall(call.Fun) || len(call.Args) == 0 {
				if !generatedValidatedCRUDHandlerHelperConstructorCall(call.Fun) || len(call.Args) == 0 {
					return true
				}
			}
		case *ast.CallExpr:
			if generatedValidatedCRUDRuntimeHelperCall(typed.Fun) {
				hasOldRuntimeHelper = true
			}
			if len(typed.Args) == 0 {
				return true
			}
			if !validatedCRUDWrapperFactoryCall(typed.Fun) &&
				!generatedValidatedCRUDHandlerHelperConstructorCall(typed.Fun) &&
				!httpapiNewRouterCall(typed.Fun) &&
				!httpapiNewRouterWithOptionsCall(typed.Fun) {
				return true
			}
			if httpapiNewRouterCall(typed.Fun) || httpapiNewRouterWithOptionsCall(typed.Fun) {
				if hasOldRuntimeHelper {
					directGeneratedValidatedHelper = true
				}
				return false
			}
			ident, ok := typed.Args[0].(*ast.Ident)
			if !ok {
				return true
			}
			if _, exists := specCheckedRepos[ident.Name]; !exists {
				return true
			}
			if generatedValidatedCRUDHandlerHelperConstructorCall(typed.Fun) {
				directGeneratedValidatedHelper = true
				return false
			}
			validatedHandlerCount++
		}
		return true
	})
	return (hasOldRuntimeHelper && directGeneratedValidatedHelper) || directGeneratedValidatedHelper || validatedHandlerCount >= 3
}

func duplicatesGeneratedHookedCRUDHandlerBootstrapAssembly(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasOldRuntimeHelper := false
	specCheckedRepos := map[string]struct{}{}
	hookedHandlerCount := 0
	directGeneratedHookedHelper := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Rhs) != 1 {
				return true
			}
			call, ok := typed.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			if generatedHookedCRUDRuntimeHelperCall(call.Fun) {
				hasOldRuntimeHelper = true
			}
			if generatedHookedCRUDHandlersFactoryCall(call.Fun) {
				hookedHandlerCount = 3
				return false
			}
			if specCheckedRepositoryFactoryCall(call.Fun) {
				for _, lhs := range typed.Lhs {
					ident, ok := lhs.(*ast.Ident)
					if !ok || ident.Name == "_" {
						continue
					}
					specCheckedRepos[ident.Name] = struct{}{}
				}
				return true
			}
			if !hookedCRUDWrapperFactoryCall(call.Fun) || len(call.Args) == 0 {
				if !generatedHookedCRUDHandlerHelperConstructorCall(call.Fun) || len(call.Args) == 0 {
					return true
				}
			}
		case *ast.CallExpr:
			if generatedHookedCRUDRuntimeHelperCall(typed.Fun) {
				hasOldRuntimeHelper = true
			}
			if len(typed.Args) == 0 {
				return true
			}
			if !hookedCRUDWrapperFactoryCall(typed.Fun) &&
				!generatedHookedCRUDHandlerHelperConstructorCall(typed.Fun) &&
				!httpapiNewRouterCall(typed.Fun) &&
				!httpapiNewRouterWithOptionsCall(typed.Fun) {
				return true
			}
			if httpapiNewRouterCall(typed.Fun) || httpapiNewRouterWithOptionsCall(typed.Fun) {
				if hasOldRuntimeHelper {
					directGeneratedHookedHelper = true
				}
				return false
			}
			ident, ok := typed.Args[0].(*ast.Ident)
			if !ok {
				return true
			}
			if _, exists := specCheckedRepos[ident.Name]; !exists {
				return true
			}
			if generatedHookedCRUDHandlerHelperConstructorCall(typed.Fun) {
				directGeneratedHookedHelper = true
				return false
			}
			hookedHandlerCount++
		}
		return true
	})
	return (hasOldRuntimeHelper && directGeneratedHookedHelper) || directGeneratedHookedHelper || hookedHandlerCount >= 3
}

func duplicateDBDependencyChainNodes(fn *ast.FuncDecl) []ast.Node {
	if fn == nil || fn.Body == nil {
		return nil
	}
	return duplicateDBDependencyChainNodesInBlock(fn.Body)
}

func duplicateDBDependencyChainNodesInBlock(block *ast.BlockStmt) []ast.Node {
	if block == nil {
		return nil
	}
	declPos := map[string]token.Pos{}
	for _, stmt := range block.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 {
			continue
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok || !dbDependencyChainSourceFactoryCall(call.Fun) {
			continue
		}
		for _, lhs := range assign.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok || ident.Name == "_" {
				continue
			}
			declPos[ident.Name] = ident.Pos()
		}
	}
	var helperWrapperViolations []ast.Node
	var nestedViolations []ast.Node
	ast.Inspect(block, func(node ast.Node) bool {
		if lit, ok := node.(*ast.FuncLit); ok && lit.Body != nil {
			nestedViolations = append(nestedViolations, duplicateDBDependencyChainNodesInBlock(lit.Body)...)
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok || !duplicatesDBDependencyChainHelperWrapper(call) {
			return true
		}
		helperWrapperViolations = append(helperWrapperViolations, call)
		return true
	})
	useCount := map[string]int{}
	targetUse := map[string]ast.Node{}
	directTargetUse := []ast.Node{}
	ast.Inspect(block, func(node ast.Node) bool {
		if lit, ok := node.(*ast.FuncLit); ok && lit.Body != nil {
			return false
		}
		switch typed := node.(type) {
		case *ast.Ident:
			if pos, ok := declPos[typed.Name]; ok && typed.Pos() != pos {
				useCount[typed.Name]++
			}
		case *ast.CallExpr:
			if len(typed.Args) != 1 || !dbDependencyChainTargetFactoryCall(typed.Fun) {
				return true
			}
			ident, ok := typed.Args[0].(*ast.Ident)
			if !ok {
				argCall, ok := typed.Args[0].(*ast.CallExpr)
				if ok && dbDependencyChainSourceFactoryCall(argCall.Fun) {
					directTargetUse = append(directTargetUse, typed)
				}
				return true
			}
			if _, exists := declPos[ident.Name]; exists {
				targetUse[ident.Name] = typed
			}
		}
		return true
	})

	var violations []ast.Node
	for name, pos := range declPos {
		if useCount[name] == 1 && targetUse[name] != nil {
			violations = append(violations, positionOrNode(targetUse[name], pos))
		}
	}
	violations = append(violations, directTargetUse...)
	violations = append(violations, helperWrapperViolations...)
	return append(violations, nestedViolations...)
}

func duplicatesRouterRuntimeHelperAssembly(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	hasOldRuntimeHelper := false
	hasOldGeneratedCRUDRouterHelper := false
	hasOldGeneratedValidatedRouterHelper := false
	hasOldGeneratedHookedRouterHelper := false
	hasOldRegisteredGeneratedCRUDRouterHelper := false
	hasConfigAwareRegisteredGeneratedCRUDRouterHelper := false
	hasRouterHelper := false
	hasRouterHandlerWrapper := false
	hasRouterConfigDepsWrapper := false
	hasStandardRuntimeConfigSelectors := false
	hasStandardGeneratedBinderWrapper := false
	hasStandardReadinessBinding := false
	hasStandardPostgresReadinessWrapper := false
	hasGeneratedProjectionWrapper := false
	hasGeneratedCRUDCarrierComposite := false
	hasGeneratedValidatedCarrierComposite := false
	hasGeneratedHookedCarrierComposite := false
	hasGeneratedHelper := false
	hasRouterCall := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			if duplicatesHTTPHandlerValueFactoryWrapper(typed) {
				hasRouterHandlerWrapper = true
			}
			if duplicatesRegisteredRouterConfigDepsWrapper(typed) {
				hasRouterConfigDepsWrapper = true
			}
			if duplicatesStandardGeneratedBinderWrapper(typed) {
				hasStandardGeneratedBinderWrapper = true
			}
			if duplicatesStandardReadinessBinding(typed) {
				hasStandardReadinessBinding = true
			}
			if duplicatesGeneratedProjectionWrapper(typed) {
				hasGeneratedProjectionWrapper = true
			}
			return true
		case *ast.CallExpr:
			call := typed
			if loadedModuleRuntimeHelperCall(call.Fun) {
				hasOldRuntimeHelper = true
			}
			if duplicatesStandardPostgresRuntimeConfigSelectors(call) {
				hasStandardRuntimeConfigSelectors = true
			}
			if standardPostgresReadinessWrapperCall(call) {
				hasStandardPostgresReadinessWrapper = true
			}
			if loadedModuleGeneratedCRUDRouterRuntimeHelperCall(call.Fun) ||
				loadedRegisteredGeneratedCRUDRouterRuntimeHelperCall(call.Fun) ||
				loadedRegisteredGeneratedCRUDRouterWithConfigRuntimeHelperCall(call.Fun) {
				hasOldGeneratedCRUDRouterHelper = true
			}
			if loadedModuleGeneratedValidatedRouterRuntimeHelperCall(call.Fun) {
				hasOldGeneratedValidatedRouterHelper = true
			}
			if loadedModuleGeneratedHookedRouterRuntimeHelperCall(call.Fun) {
				hasOldGeneratedHookedRouterHelper = true
			}
			if loadedRegisteredGeneratedCRUDRouterRuntimeHelperCall(call.Fun) {
				hasOldRegisteredGeneratedCRUDRouterHelper = true
			}
			if loadedRegisteredGeneratedCRUDRouterWithConfigRuntimeHelperCall(call.Fun) {
				hasConfigAwareRegisteredGeneratedCRUDRouterHelper = true
			}
			if anyLoadedRouterRuntimeHelperCall(call.Fun) {
				hasRouterHelper = true
			}
			if generatedCRUDRuntimeHelperCall(call.Fun) ||
				generatedValidatedCRUDRuntimeHelperCall(call.Fun) ||
				generatedHookedCRUDRuntimeHelperCall(call.Fun) ||
				generatedCRUDHandlersFactoryCall(call.Fun) ||
				generatedValidatedCRUDHandlersFactoryCall(call.Fun) ||
				generatedHookedCRUDHandlersFactoryCall(call.Fun) {
				hasGeneratedHelper = true
			}
			if httpapiNewRouterCall(call.Fun) || httpapiNewRouterWithOptionsCall(call.Fun) {
				hasRouterCall = true
			}
			return true
		case *ast.KeyValueExpr:
			key := keyValueFieldName(typed)
			if (key == "GeneratedCRUDHandlers" || key == "GeneratedCRUD") && identName(typed.Value) == "generatedHandlers" {
				hasGeneratedCRUDCarrierComposite = true
			}
			if (key == "GeneratedValidatedHandlers" || key == "GeneratedValidated") && identName(typed.Value) == "generatedValidatedHandlers" {
				hasGeneratedValidatedCarrierComposite = true
			}
			if (key == "GeneratedHookedHandlers" || key == "GeneratedHooked") && identName(typed.Value) == "generatedHookedHandlers" {
				hasGeneratedHookedCarrierComposite = true
			}
			return true
		}
		return true
	})
	return (hasOldRuntimeHelper && !hasRouterHelper && !hasGeneratedHelper && hasRouterCall) ||
		(hasOldGeneratedCRUDRouterHelper && hasGeneratedCRUDCarrierComposite) ||
		(hasOldGeneratedValidatedRouterHelper && hasGeneratedValidatedCarrierComposite) ||
		(hasOldGeneratedHookedRouterHelper && hasGeneratedHookedCarrierComposite) ||
		hasStandardRuntimeConfigSelectors ||
		(hasRouterHelper && hasRouterHandlerWrapper) ||
		(hasRouterHelper && hasStandardGeneratedBinderWrapper) ||
		(hasRouterHelper && hasStandardReadinessBinding) ||
		(hasRouterHelper && hasStandardPostgresReadinessWrapper) ||
		(hasRouterHelper && hasGeneratedProjectionWrapper) ||
		(hasOldRegisteredGeneratedCRUDRouterHelper && !hasConfigAwareRegisteredGeneratedCRUDRouterHelper && hasRouterConfigDepsWrapper)
}

func duplicatesStandardPostgresRuntimeConfigSelectors(call *ast.CallExpr) bool {
	if call == nil || !oldLoadedRouterRuntimeHelperCall(call.Fun) || len(call.Args) < 5 {
		return false
	}
	return standardServerConfigSelectorFunc(call.Args[2]) &&
		standardPostgresDSNSelectorFunc(call.Args[3]) &&
		standardPostgresDebugSelectorFunc(call.Args[4])
}

func positionOrNode(node ast.Node, fallback token.Pos) ast.Node {
	if node != nil {
		return node
	}
	return &ast.Ident{NamePos: fallback}
}

func embeddedCRUDUseCaseFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewCRUDUseCase",
		"NewDomainCRUDUseCase",
		"NewMappedDomainCRUDUseCase",
		"NewMappedStringIDAuditDomainCRUDUseCase",
		"NewPublicMappedStringIDAuditDomainCRUDUseCase",
		"NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase",
		"NewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks":
		return true
	default:
		return false
	}
}

func specCheckedRepositoryFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewRepositoryPortFromSpecChecked"
}

func dbDependencyChainSourceFactoryCall(fun ast.Expr) bool {
	if specCheckedRepositoryFactoryCall(fun) {
		return true
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	name := sel.Sel.Name
	return strings.HasPrefix(name, "New") &&
		(strings.HasSuffix(name, "Repository") || strings.HasSuffix(name, "Store"))
}

func dbDependencyChainTargetFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	name := sel.Sel.Name
	if !strings.HasPrefix(name, "New") {
		return false
	}
	return strings.HasSuffix(name, "UseCase") ||
		strings.HasSuffix(name, "Service") ||
		strings.HasSuffix(name, "Handler")
}

func duplicatesDBDependencyChainHelperWrapper(call *ast.CallExpr) bool {
	if call == nil || len(call.Args) != 3 || !dbDependencyChainHelperCall(call.Fun) {
		return false
	}
	return duplicatesDBDependencyChainBuilderWrapper(call.Args[2])
}

func dbDependencyChainHelperCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewDBBackedValue",
		"NewCheckedDBBackedValue",
		"NewAdaptedDBBackedValue",
		"NewAdaptedCheckedDBBackedValue",
		"NewAdaptedDBBackedValueValue",
		"NewAdaptedCheckedDBBackedValueValue":
		return true
	default:
		return false
	}
}

func duplicatesDBDependencyChainBuilderWrapper(expr ast.Expr) bool {
	switch typed := expr.(type) {
	case *ast.FuncLit:
		return trivialDBDependencyChainBuilderFunc(typed)
	case *ast.CallExpr:
		if adaptValueBuilderCall(typed.Fun) || adaptValueBuilderValueCall(typed.Fun) || liftValueBuilderCall(typed.Fun) || bindFirstArgCall(typed.Fun) || bindSecondArgCall(typed.Fun) || bindSecondArgValueCall(typed.Fun) {
			return true
		}
		if !liftValueBuilderCall(typed.Fun) || len(typed.Args) != 1 {
			return false
		}
		lit, ok := typed.Args[0].(*ast.FuncLit)
		if !ok {
			return false
		}
		return trivialDBDependencyChainBuilderValueFunc(lit)
	default:
		return false
	}
}

func adaptValueBuilderCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "AdaptValueBuilder"
}

func adaptValueBuilderValueCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "AdaptValueBuilderValue"
}

func bindSecondArgCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "BindSecondArg"
}

func bindFirstArgCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "BindFirstArg"
}

func bindSecondArgValueCall(fun ast.Expr) bool {
	sel, ok := selectorExpr(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "BindSecondArgValue"
}

func selectorExpr(expr ast.Expr) (*ast.SelectorExpr, bool) {
	switch typed := expr.(type) {
	case *ast.SelectorExpr:
		return typed, true
	case *ast.IndexExpr:
		return selectorExpr(typed.X)
	case *ast.IndexListExpr:
		return selectorExpr(typed.X)
	default:
		return nil, false
	}
}

func liftValueBuilderCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "LiftValueBuilder"
}

func trivialDBDependencyChainBuilderFunc(fn *ast.FuncLit) bool {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) == 0 || len(ret.Results) > 2 {
		return false
	}
	if len(ret.Results) == 2 && !isNilIdentExpr(ret.Results[1]) {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !dbDependencyChainTargetFactoryCall(call.Fun) {
		return false
	}
	param := funcParamIdentName(fn)
	return param != "" && isIdentName(call.Args[0], param)
}

func trivialDBDependencyChainBuilderValueFunc(fn *ast.FuncLit) bool {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !dbDependencyChainTargetFactoryCall(call.Fun) {
		return false
	}
	param := funcParamIdentName(fn)
	return param != "" && isIdentName(call.Args[0], param)
}

func funcParamIdentName(fn *ast.FuncLit) string {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return ""
	}
	field := fn.Type.Params.List[0]
	if len(field.Names) != 1 || field.Names[0] == nil {
		return ""
	}
	return field.Names[0].Name
}

func isNilIdentExpr(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

func isIdentName(expr ast.Expr, want string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == want
}

func specCheckedCRUDUseCaseFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewPublicMappedStringIDAuditDomainCRUDUseCase",
		"NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase",
		"NewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks":
		return true
	default:
		return false
	}
}

func returnsEmbeddedBaseCRUDUseCase(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if ok && key.Name == "CRUDUseCase" {
			return true
		}
	}
	return false
}

func plainCRUDHTTPHandlerWrapperType(typeSpec *ast.TypeSpec) bool {
	if typeSpec == nil {
		return false
	}
	structType, ok := typeSpec.Type.(*ast.StructType)
	if !ok || structType.Fields == nil {
		return false
	}
	for _, field := range structType.Fields.List {
		if len(field.Names) != 1 || field.Names[0] == nil || field.Names[0].Name != "resource" {
			continue
		}
		if isHTTPXResourcePointerType(field.Type) {
			return true
		}
	}
	return false
}

func emptyBootstrapAuxType(typeSpec *ast.TypeSpec) bool {
	if typeSpec == nil || typeSpec.Name == nil || !strings.HasSuffix(typeSpec.Name.Name, "Aux") {
		return false
	}
	structType, ok := typeSpec.Type.(*ast.StructType)
	if !ok || structType.Fields == nil {
		return false
	}
	return len(structType.Fields.List) == 0
}

func bootstrapAuxWrapperType(typeSpec *ast.TypeSpec) bool {
	if typeSpec == nil || typeSpec.Name == nil || !strings.HasSuffix(typeSpec.Name.Name, "Aux") {
		return false
	}
	structType, ok := typeSpec.Type.(*ast.StructType)
	if !ok || structType.Fields == nil {
		return false
	}
	return len(structType.Fields.List) > 0
}

func isHTTPXResourcePointerType(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch v := star.X.(type) {
	case *ast.IndexExpr:
		return isHTTPXResourceSelector(v.X)
	case *ast.IndexListExpr:
		return isHTTPXResourceSelector(v.X)
	case *ast.SelectorExpr:
		return isHTTPXResourceSelector(v)
	default:
		return false
	}
}

func isHTTPXResourceSelector(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Resource" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "httpx"
}

func receiverTypeName(fn *ast.FuncDecl) (string, bool) {
	if fn == nil || fn.Recv == nil || len(fn.Recv.List) != 1 {
		return "", false
	}
	switch recv := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		ident, ok := recv.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		return ident.Name, true
	case *ast.Ident:
		return recv.Name, true
	default:
		return "", false
	}
}

func plainCRUDHTTPHandlerMethod(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	switch fn.Name.Name {
	case "Create", "GetByID", "List", "Update", "Patch", "Delete":
	default:
		return false
	}
	exprStmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	arg, ok := call.Args[0].(*ast.Ident)
	if !ok || arg.Name != "c" {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != fn.Name.Name {
		return false
	}
	resourceSel, ok := sel.X.(*ast.SelectorExpr)
	if !ok || resourceSel.Sel == nil || resourceSel.Sel.Name != "resource" {
		return false
	}
	recv, ok := resourceSel.X.(*ast.Ident)
	return ok && recv.Name == "h"
}

func bootstrapCRUDServiceFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewStringIDAuditDomainCRUDUseCase",
		"NewRegisteredStringIDAuditDomainCRUDUseCase",
		"NewMappedStringIDAuditDomainCRUDUseCase",
		"NewMappedStringIDAuditDomainCRUDUseCaseWithContextResponse",
		"NewRegisteredMappedStringIDAuditDomainCRUDUseCase":
		return true
	default:
		return false
	}
}

func generatedCRUDHandlersFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "NewGeneratedCRUDHandlers"
}

func httpapiNewRouterCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "NewRouter"
}

func moduleHasGeneratedCRUDHandlers(path, rel string) bool {
	moduleDir := strings.TrimSuffix(path, rel)
	generatedPath := filepath.Join(moduleDir, "internal", "api", "httpapi", "crud_routes.gen.go")
	data, err := os.ReadFile(generatedPath)
	if err != nil {
		return false
	}
	src := string(data)
	return strings.Contains(src, "type GeneratedCRUDHandlers struct") &&
		strings.Contains(src, "func NewGeneratedCRUDHandlers(db *gorm.DB)")
}

func moduleHasGeneratedValidatedCRUDHandlers(path, rel string) bool {
	moduleDir := strings.TrimSuffix(path, rel)
	candidates := []string{
		filepath.Join(moduleDir, "internal", "api", "httpapi", "crud_routes.gen.go"),
		filepath.Join(moduleDir, "internal", "api", "httpapi", "handlers", "validated_handlers.gen.go"),
	}
	if strings.Contains(filepath.ToSlash(rel), "internal/api/httpapi/handlers/") {
		candidates = []string{candidates[1]}
	}
	for _, generatedPath := range candidates {
		data, err := os.ReadFile(generatedPath)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "ValidatedCRUDHandler(") {
			return true
		}
	}
	return false
}

func moduleHasGeneratedValidatedCRUDHandlerSet(path, rel string) bool {
	moduleDir := strings.TrimSuffix(path, rel)
	generatedPath := filepath.Join(moduleDir, "internal", "api", "httpapi", "crud_routes.gen.go")
	data, err := os.ReadFile(generatedPath)
	if err != nil {
		return false
	}
	src := string(data)
	return strings.Contains(src, "type GeneratedValidatedCRUDHandlers struct") &&
		strings.Contains(src, "func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators)")
}

func moduleHasGeneratedHookedCRUDHandlerSet(path, rel string) bool {
	moduleDir := strings.TrimSuffix(path, rel)
	generatedPath := filepath.Join(moduleDir, "internal", "api", "httpapi", "crud_routes.gen.go")
	data, err := os.ReadFile(generatedPath)
	if err != nil {
		return false
	}
	src := string(data)
	return strings.Contains(src, "type GeneratedHookedCRUDHandlers struct") &&
		strings.Contains(src, "func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks)")
}

func moduleHasGeneratedHookedCRUDHandlers(path, rel string) bool {
	moduleDir := strings.TrimSuffix(path, rel)
	generatedPath := filepath.Join(moduleDir, "internal", "api", "httpapi", "handlers", "hooked_handlers.gen.go")
	data, err := os.ReadFile(generatedPath)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "HookedCRUDHandler(")
}

func generatedValidatedCRUDHandlerConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewValidatedPublicMappedStringIDAuditCRUDHandler", "NewValidatedPublicMappedStringIDAuditCRUDDomainResource":
		return true
	default:
		return false
	}
}

func generatedCRUDRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers",
		"NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers":
		return true
	default:
		return false
	}
}

func loadedModuleRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntime"
}

func loadedModuleRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithRouter" ||
		sel.Sel.Name == "NewLoadedStandardRegisteredPostgresRuntimeWithRouter" ||
		sel.Sel.Name == "NewLoadedStandardModulePostgresRuntimeWithRouter"
}

func anyLoadedRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter",
		"NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig",
		"NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig",
		"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig",
		"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig",
		"NewLoadedModulePostgresRuntimeWithRouter",
		"NewLoadedStandardRegisteredPostgresRuntimeWithRouter",
		"NewLoadedStandardModulePostgresRuntimeWithRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue",
		"NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter",
		"NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter",
		"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter",
		"NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter":
		return true
	default:
		return false
	}
}

func loadedRegisteredGeneratedCRUDRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter"
}

func loadedModuleGeneratedCRUDRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter"
}

func loadedModuleGeneratedValidatedRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter"
}

func loadedModuleGeneratedHookedRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter"
}

func loadedRegisteredGeneratedCRUDRouterWithConfigRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig"
}

func oldLoadedRouterRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig",
		"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig",
		"NewLoadedModulePostgresRuntimeWithRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter",
		"NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter":
		return true
	default:
		return false
	}
}

func generatedValidatedCRUDRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers"
}

func generatedHookedCRUDRuntimeHelperCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers"
}

func httpapiNewRouterWithOptionsCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "NewRouterWithOptions" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "httpapi"
}

func duplicatesHTTPHandlerValueFactoryWrapper(fn *ast.FuncLit) bool {
	if fn == nil || fn.Body == nil || fn.Type == nil || fn.Type.Results == nil {
		return false
	}
	if len(fn.Type.Results.List) != 2 {
		return false
	}
	if !httpHandlerType(fn.Type.Results.List[0].Type) || !errorType(fn.Type.Results.List[1].Type) {
		return false
	}
	if len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if len(ret.Results) != 1 && len(ret.Results) != 2 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	if len(ret.Results) == 2 {
		nilIdent, ok := ret.Results[1].(*ast.Ident)
		if !ok || nilIdent.Name != "nil" {
			return false
		}
	}
	return httpapiNewRouterCall(call.Fun) || httpapiNewRouterWithOptionsCall(call.Fun)
}

func duplicatesRegisteredRouterConfigDepsWrapper(fn *ast.FuncLit) bool {
	if fn == nil || fn.Body == nil || fn.Type == nil || fn.Type.Results == nil {
		return false
	}
	if len(fn.Type.Results.List) != 1 {
		return false
	}
	if !httpHandlerType(fn.Type.Results.List[0].Type) {
		return false
	}
	if len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok || !httpapiNewRouterCall(call.Fun) || len(call.Args) != 2 {
		return false
	}
	depsSel, ok := call.Args[0].(*ast.SelectorExpr)
	if !ok || depsSel.Sel == nil || depsSel.Sel.Name != "Deps" {
		return false
	}
	cfgSel, ok := call.Args[1].(*ast.SelectorExpr)
	if !ok || cfgSel.Sel == nil || cfgSel.Sel.Name != "Config" {
		return false
	}
	depsRoot, ok := depsSel.X.(*ast.Ident)
	if !ok {
		return false
	}
	cfgRoot, ok := cfgSel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return depsRoot.Name == cfgRoot.Name
}

func duplicatesStandardGeneratedBinderWrapper(fn *ast.FuncLit) bool {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || fn.Body == nil {
		return false
	}
	params := fn.Type.Params.List
	if len(params) < 2 || len(params) > 3 || len(fn.Body.List) == 0 || len(fn.Body.List) > 2 {
		return false
	}
	depsName, ok := funcParamNameAt(fn, 0)
	if !ok || !funcParamIsPointer(fn, 0) {
		return false
	}
	crudName, ok := funcParamNameAt(fn, 1)
	if !ok {
		return false
	}
	if len(params) == 2 {
		return len(fn.Body.List) == 1 &&
			assignsNamedField(fn.Body.List[0], depsName, []string{"GeneratedCRUDHandlers", "GeneratedCRUD", "Generated"}, crudName)
	}
	thirdName, ok := funcParamNameAt(fn, 2)
	if !ok || len(fn.Body.List) != 2 {
		return false
	}
	return assignsNamedField(fn.Body.List[0], depsName, []string{"GeneratedCRUDHandlers", "GeneratedCRUD", "Generated"}, crudName) &&
		(assignsNamedField(fn.Body.List[1], depsName, []string{"GeneratedValidatedHandlers", "GeneratedValidated"}, thirdName) ||
			assignsNamedField(fn.Body.List[1], depsName, []string{"GeneratedHookedHandlers", "GeneratedHooked"}, thirdName))
}

func funcParamNameAt(fn *ast.FuncLit, idx int) (string, bool) {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || idx < 0 || idx >= len(fn.Type.Params.List) {
		return "", false
	}
	field := fn.Type.Params.List[idx]
	if len(field.Names) != 1 || field.Names[0] == nil {
		return "", false
	}
	return field.Names[0].Name, true
}

func funcParamIsPointer(fn *ast.FuncLit, idx int) bool {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || idx < 0 || idx >= len(fn.Type.Params.List) {
		return false
	}
	_, ok := fn.Type.Params.List[idx].Type.(*ast.StarExpr)
	return ok
}

func assignsNamedField(stmt ast.Stmt, root string, fields []string, value string) bool {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || !isIdentName(sel.X, root) {
		return false
	}
	fieldOK := false
	for _, field := range fields {
		if sel.Sel.Name == field {
			fieldOK = true
			break
		}
	}
	return fieldOK && isIdentName(assign.Rhs[0], value)
}

func duplicatesStandardReadinessBinding(fn *ast.FuncLit) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.KeyValueExpr:
			if keyValueFieldName(typed) == "Readiness" && gormReadinessCall(typed.Value) {
				found = true
				return false
			}
		case *ast.AssignStmt:
			if len(typed.Lhs) == 1 && len(typed.Rhs) == 1 && typed.Tok == token.ASSIGN {
				sel, ok := typed.Lhs[0].(*ast.SelectorExpr)
				if ok && sel.Sel != nil && sel.Sel.Name == "Readiness" && gormReadinessCall(typed.Rhs[0]) {
					found = true
					return false
				}
			}
		case *ast.CallExpr:
			if bindReadinessCall(typed) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func gormReadinessCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "GORMReadiness" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "basedb"
}

func duplicatesGeneratedProjectionWrapper(fn *ast.FuncLit) bool {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil || fn.Body == nil {
		return false
	}
	if len(fn.Type.Params.List) != 3 || len(fn.Body.List) == 0 {
		return false
	}
	targetName, ok := funcParamNameAt(fn, 0)
	if !ok || !funcParamIsPointer(fn, 0) {
		return false
	}
	crudName, ok := funcParamNameAt(fn, 1)
	if !ok {
		return false
	}
	projectedName, ok := funcParamNameAt(fn, 2)
	if !ok {
		return false
	}
	for i, stmt := range fn.Body.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return false
		}
		sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || !isIdentName(sel.X, targetName) {
			return false
		}
		if i == 0 {
			if !isIdentName(assign.Rhs[0], crudName) {
				return false
			}
			continue
		}
		rhsSel, ok := assign.Rhs[0].(*ast.SelectorExpr)
		if !ok || rhsSel.Sel == nil {
			return false
		}
		root, ok := rhsSel.X.(*ast.Ident)
		if !ok {
			return false
		}
		if root.Name != projectedName {
			return false
		}
	}
	return len(fn.Body.List) >= 2
}

func httpHandlerType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Handler" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "http"
}

func errorType(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "error"
}

func generatedValidatedCRUDHandlersFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "NewGeneratedValidatedCRUDHandlers"
}

func generatedValidatedCRUDHandlerHelperConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return strings.HasPrefix(sel.Sel.Name, "NewGenerated") && strings.HasSuffix(sel.Sel.Name, "ValidatedCRUDHandler")
}

func generatedHookedCRUDHandlersFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "NewGeneratedHookedCRUDHandlers"
}

func generatedHookedCRUDHandlerHelperConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return strings.HasPrefix(sel.Sel.Name, "NewGenerated") && strings.HasSuffix(sel.Sel.Name, "HookedCRUDHandler")
}

func validatedCRUDWrapperFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return strings.HasPrefix(sel.Sel.Name, "NewValidated") && strings.HasSuffix(sel.Sel.Name, "CRUDHandler")
}

func hookedCRUDWrapperFactoryCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	return strings.HasPrefix(sel.Sel.Name, "New") && strings.HasSuffix(sel.Sel.Name, "HookedCRUDHandler")
}

func generatedHookedCRUDHandlerConstructorCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewPublicMappedStringIDAuditCRUDHandlerWithHooks", "NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks":
		return true
	default:
		return false
	}
}

func trivialCreateMapperWrapper(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 2 || !isNilLiteral(ret.Results[1]) {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	return ok && len(call.Args) == 1
}

func trivialMutationMapperWrapper(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 2 {
		return false
	}
	callStmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := callStmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	ret, ok := fn.Body.List[1].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 1 && isNilLiteral(ret.Results[0])
}

func trivialResponseMapperWrapper(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	return ok && len(call.Args) == 1
}

func isNilLiteral(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

func exprIsNowUTC(expr ast.Expr, aliases map[string]struct{}) bool {
	if exprIsDirectNowUTC(expr) {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = aliases[ident.Name]
	return ok
}

func exprIsDirectNowUTC(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	utcSel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || utcSel.Sel == nil || utcSel.Sel.Name != "UTC" {
		return false
	}
	nowCall, ok := utcSel.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	nowSel, ok := nowCall.Fun.(*ast.SelectorExpr)
	if !ok || nowSel.Sel == nil || nowSel.Sel.Name != "Now" {
		return false
	}
	pkg, ok := nowSel.X.(*ast.Ident)
	return ok && pkg.Name == "time"
}

func duplicatesEmbeddedBaseModelWorkflowLifecycle(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	hasID := false
	hasCreatedAt := false
	hasUpdatedAt := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "ID":
			if exprUsesWorkflowIDGenerator(kv.Value) {
				hasID = true
			}
		case "BaseModel":
			baseModelLit, ok := kv.Value.(*ast.CompositeLit)
			if !ok {
				continue
			}
			createdAt, updatedAt := embeddedBaseModelAuditFields(baseModelLit)
			hasCreatedAt = hasCreatedAt || createdAt
			hasUpdatedAt = hasUpdatedAt || updatedAt
		}
	}
	return hasID && hasCreatedAt && hasUpdatedAt
}

func duplicatesDirectWorkflowLifecycle(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	hasID := false
	hasCreatedAt := false
	hasUpdatedAt := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "ID":
			if exprUsesWorkflowIDGenerator(kv.Value) {
				hasID = true
			}
		case "CreatedAt":
			if exprIsWorkflowNowLike(kv.Value) {
				hasCreatedAt = true
			}
		case "UpdatedAt":
			if exprIsWorkflowNowLike(kv.Value) {
				hasUpdatedAt = true
			}
		}
	}
	return hasID && hasCreatedAt && hasUpdatedAt
}

func duplicatesDirectWorkflowNowCommand(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	hasID := false
	hasNow := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "ID":
			if exprUsesWorkflowIDGenerator(kv.Value) {
				hasID = true
			}
		case "Now":
			if exprIsWorkflowNowLike(kv.Value) {
				hasNow = true
			}
		}
	}
	return hasID && hasNow
}

func embeddedBaseModelAuditFields(lit *ast.CompositeLit) (bool, bool) {
	hasCreatedAt := false
	hasUpdatedAt := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "CreatedAt":
			if exprIsWorkflowNowLike(kv.Value) {
				hasCreatedAt = true
			}
		case "UpdatedAt":
			if exprIsWorkflowNowLike(kv.Value) {
				hasUpdatedAt = true
			}
		}
	}
	return hasCreatedAt, hasUpdatedAt
}

func exprIsWorkflowNowLike(expr ast.Expr) bool {
	if exprIsDirectNowUTC(expr) {
		return true
	}
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name == "now"
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return false
		}
		return sel.Sel.Name == "now"
	}
	return false
}

func exprUsesWorkflowIDGenerator(expr ast.Expr) bool {
	if exprUsesDefaultIDGenerator(expr) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if fun.Sel == nil || fun.Sel.Name != "NewString" {
			return false
		}
		pkg, ok := fun.X.(*ast.Ident)
		return ok && pkg.Name == "uuid"
	case *ast.Ident:
		return fun.Name == "uuidString"
	}
	return false
}

func directModuleLocalGORMOpen(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Open" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "gorm"
}

func metadataFieldBuilderValueSpec(spec *ast.ValueSpec) bool {
	if spec == nil {
		return false
	}
	for _, name := range spec.Names {
		if name == nil {
			continue
		}
		if name.Name == "ResourceDefinition" || strings.HasSuffix(name.Name, "ResourceDefinition") {
			return false
		}
	}
	if metadataFieldDefinitionTypeDeep(spec.Type) {
		return true
	}
	for _, value := range spec.Values {
		if metadataCompositeLiteral(value) || metadataFieldBuilderCall(value) || metadataFieldDefinitionMapLiteral(value) {
			return true
		}
	}
	return false
}

func metadataFieldDefinitionTypeDeep(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		return metadataFieldDefinitionType(t)
	case *ast.MapType:
		return metadataFieldDefinitionTypeDeep(t.Value)
	case *ast.ArrayType:
		return metadataFieldDefinitionTypeDeep(t.Elt)
	}
	return false
}

func metadataFieldDefinitionMapLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	return metadataFieldDefinitionTypeDeep(lit.Type)
}

func metadataFieldBuilderCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !metadataSelectorCall(call.Fun) {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return strings.HasSuffix(sel.Sel.Name, "Field")
}

func returnsMetadataFieldDefinition(fn *ast.FuncDecl) bool {
	if fn.Type == nil || fn.Type.Results == nil {
		return false
	}
	for _, result := range fn.Type.Results.List {
		if metadataFieldDefinitionType(result.Type) {
			return true
		}
	}
	return false
}

func metadataFieldDefinitionType(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel == nil || selector.Sel.Name != "FieldDefinition" {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && (pkg.Name == "metadata" || pkg.Name == "basemetadata")
}

func metadataCompositeLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	return metadataFieldDefinitionType(lit.Type)
}

func metadataSelectorCall(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel == nil {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && (pkg.Name == "metadata" || pkg.Name == "basemetadata")
}

func duplicateWorkflowHTTPHelper(rel string, fn *ast.FuncDecl) bool {
	if fn == nil || fn.Name == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return false
	}
	name := fn.Name.Name
	if strings.HasPrefix(name, "bind") && strings.HasSuffix(name, "JSON") {
		return true
	}
	if name == "bindStrict" {
		return true
	}
	if strings.HasPrefix(name, "write") && strings.HasSuffix(name, "Response") {
		return true
	}
	if strings.HasPrefix(name, "write") && strings.HasSuffix(name, "Error") {
		return true
	}
	return false
}

func moduleHTTPBodyReadGuard(rel string, call *ast.CallExpr, ioAliases map[string]struct{}) bool {
	if call == nil || len(ioAliases) == 0 {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "ReadAll" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if _, ok := ioAliases[pkg.Name]; !ok || len(call.Args) != 1 {
		return false
	}
	return isRequestBodySelector(call.Args[0])
}

func isRequestBodySelector(expr ast.Expr) bool {
	body, ok := expr.(*ast.SelectorExpr)
	if !ok || body.Sel == nil || body.Sel.Name != "Body" {
		return false
	}
	request, ok := body.X.(*ast.SelectorExpr)
	if !ok || request.Sel == nil || request.Sel.Name != "Request" {
		return false
	}
	return true
}

func bindReadinessCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "BindReadiness" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "basedb"
}

func standardPostgresReadinessWrapperCall(call *ast.CallExpr) bool {
	if call == nil || len(call.Args) == 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "basedb" {
		return false
	}
	switch sel.Sel.Name {
	case "PrepareWithReadiness", "PrepareWithReadinessValue":
		return true
	default:
		return false
	}
}

func exprStringLiteral(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return value
}

func standardServerConfigSelectorFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	param, ok := funcParamNameAt(fn, 0)
	if !ok {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	sel, ok := ret.Results[0].(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "HTTP" && isIdentName(sel.X, param)
}

func standardPostgresDSNSelectorFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	param, ok := funcParamNameAt(fn, 0)
	if !ok {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	outer, ok := ret.Results[0].(*ast.SelectorExpr)
	if !ok || outer.Sel == nil || outer.Sel.Name != "DSN" {
		return false
	}
	inner, ok := outer.X.(*ast.SelectorExpr)
	return ok && inner.Sel != nil && inner.Sel.Name == "DB" && isIdentName(inner.X, param)
}

func standardPostgresDebugSelectorFunc(expr ast.Expr) bool {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	param, ok := funcParamNameAt(fn, 0)
	if !ok {
		return false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	bin, ok := ret.Results[0].(*ast.BinaryExpr)
	if !ok || bin.Op != token.EQL {
		return false
	}
	sel, ok := bin.X.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Env" || !isIdentName(sel.X, param) {
		return false
	}
	lit, ok := bin.Y.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && lit.Value == "\"dev\""
}

func httpImportAliases(file *ast.File) map[string]struct{} {
	aliases := map[string]struct{}{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "net/http" {
			continue
		}
		if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "." && imp.Name.Name != "_" {
			aliases[imp.Name.Name] = struct{}{}
			continue
		}
		aliases["http"] = struct{}{}
	}
	return aliases
}

func authImportAliases(file *ast.File) map[string]struct{} {
	aliases := map[string]struct{}{}
	for _, spec := range file.Imports {
		if strings.Trim(spec.Path.Value, `"`) != "github.com/irovee/starter-base/auth" {
			continue
		}
		name := "auth"
		if spec.Name != nil && spec.Name.Name != "" {
			name = spec.Name.Name
		}
		aliases[name] = struct{}{}
	}
	return aliases
}

func ioImportAliases(file *ast.File) map[string]struct{} {
	aliases := map[string]struct{}{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "io" {
			continue
		}
		if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "." && imp.Name.Name != "_" {
			aliases[imp.Name.Name] = struct{}{}
			continue
		}
		aliases["io"] = struct{}{}
	}
	return aliases
}

func usecaseHTTPStatusConstant(rel string, expr *ast.SelectorExpr, httpAliases map[string]struct{}) bool {
	if !applicationLayerFile(rel) || len(httpAliases) == 0 {
		return false
	}
	if !strings.HasPrefix(expr.Sel.Name, "Status") {
		return false
	}
	ident, ok := expr.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = httpAliases[ident.Name]
	return ok
}

func applicationLayerFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/usecase/") ||
		strings.Contains("/"+rel, "/internal/service/")
}

type sourceViolation struct {
	node    ast.Node
	code    string
	message string
}

func importBoundaryViolations(file *ast.File, rel string, baseModule bool) []sourceViolation {
	var violations []sourceViolation
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "gorm.io/gorm" && !persistenceBoundaryAllowedFile(rel, baseModule) && !generatedGORMRouteRegistrationFile(rel) && !generatedRuntimeBindingFile(rel) {
			validationRule := mustProductionRule("gorm_boundary_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if path == "database/sql" && !persistenceBoundaryAllowedFile(rel, baseModule) {
			validationRule := mustProductionRule("sql_boundary_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if httpAPIBoundaryFile(rel) && !generatedGORMRouteRegistrationFile(rel) && repositoryImportPath(path) {
			validationRule := mustProductionRule("handler_repository_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if repositoryBoundaryFile(rel) && strings.Contains(path, "/internal/usecase") {
			validationRule := mustProductionRule("repository_usecase_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if repositoryBoundaryFile(rel) && apiImportPath(path) {
			validationRule := mustProductionRule("repository_api_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if usecaseBoundaryFile(rel) && strings.Contains(path, "/internal/repository") {
			validationRule := mustProductionRule("usecase_repository_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if serviceBoundaryFile(rel) && strings.Contains(path, "/internal/repository") {
			validationRule := mustProductionRule("usecase_repository_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if path == "net/http" && applicationLayerFile(rel) {
			validationRule := mustProductionRule("usecase_http_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if domainLayerFile(rel) && httpDTOImportPath(path) && !generatedDomainDTOBridgeFile(rel) {
			validationRule := mustProductionRule("domain_http_dto_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
		if runtimeToolingImportPath(path) && !toolingBoundaryAllowedFile(rel, baseModule) {
			validationRule := mustProductionRule("runtime_tooling_import")
			violations = append(violations, sourceViolation{
				node:    imp,
				code:    validationRule.code,
				message: validationRule.message,
			})
		}
	}
	return violations
}

func duplicateHTTPCRUDRouteBindingViolations(rel string, file *ast.File) []sourceViolation {
	if file == nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel != "internal/api/httpapi/router.go" {
		return nil
	}
	var violations []sourceViolation
	ast.Inspect(file, func(node ast.Node) bool {
		ifStmt, ok := node.(*ast.IfStmt)
		if !ok || ifStmt.Body == nil || len(ifStmt.Body.List) != 1 || ifStmt.Else != nil {
			return true
		}
		exprStmt, ok := ifStmt.Body.List[0].(*ast.ExprStmt)
		if !ok {
			return true
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok || !isHTTPXRegisterCRUDRoutesCall(call) {
			return true
		}
		if len(call.Args) < 3 || !isAdaptedCRUDHandlerCall(call.Args[2]) {
			return true
		}
		validationRule := mustProductionRule("http_crud_route_binding_duplicate")
		violations = append(violations, sourceViolation{
			node:    ifStmt,
			code:    validationRule.code,
			message: validationRule.message,
		})
		return true
	})
	return violations
}

func isHTTPXRegisterCRUDRoutesCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "RegisterCRUDRoutes" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "httpx"
}

func isAdaptedCRUDHandlerCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "AdaptCRUDHandler", "AdaptCRUDHandlerNoUpdate", "AdaptCRUDHandlerNoDelete", "AdaptCRUDHandlerCreateListGetByID":
	default:
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "httpx"
}

func runtimeToolingImportPath(path string) bool {
	if strings.HasPrefix(path, "github.com/irovee/starter-base/cmd/") {
		return true
	}
	switch {
	case path == "github.com/irovee/starter-base/generated":
		return true
	case strings.HasPrefix(path, "github.com/irovee/starter-base/production"):
		return true
	case path == "github.com/irovee/starter-base/swaggercontract":
		return true
	case path == "github.com/irovee/starter-base/validation":
		return true
	default:
		return false
	}
}

func toolingBoundaryAllowedFile(rel string, baseModule bool) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	if filepath.Base(rel) == "generate.go" {
		return true
	}
	if baseModule {
		return strings.HasPrefix(rel, "basecontract/") ||
			strings.HasPrefix(rel, "cmd/") ||
			strings.HasPrefix(rel, "production/")
	}
	return strings.HasPrefix(rel, "cmd/")
}

func persistenceBoundaryAllowedFile(rel string, baseModule bool) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	if baseModule {
		if strings.HasPrefix(rel, "production/") ||
			strings.HasPrefix(rel, "query/") {
			return true
		}
		baseInfrastructureFiles := map[string]struct{}{
			"eav/repository.go":                        {},
			"eav/values.go":                            {},
			"moduleops/postgres/operations.go":         {},
			"moduleops/postgres/job_availability.go":   {},
			"moduleops/postgres/scheduler_fence.go":    {},
			"moduleops/postgres/published_replay.go":   {},
			"saga/postgres/inspection.go":              {},
			"moduleops/postgres/idempotency.go":        {},
			"moduleops/postgres/deadletter.go":         {},
			"moduleops/postgres/delivery_recovery.go":  {},
			"moduleops/postgres/entitytimeline.go":     {},
			"moduleops/postgres/inbox.go":              {},
			"moduleops/postgres/outbox.go":             {},
			"moduleops/postgres/purge.go":              {},
			"moduleops/postgres/purge_executor.go":     {},
			"moduleops/postgres/retention_planning.go": {},
			"moduleops/postgres/scheduler.go":          {},
			"moduleops/postgres/settings.go":           {},
			"moduleops/postgres/store.go":              {},
			"saga/postgres/entitylinks.go":             {},
			"saga/postgres/entitytimeline.go":          {},
			"saga/postgres/store.go":                   {},
		}
		if _, ok := baseInfrastructureFiles[rel]; ok {
			return true
		}
	}
	allowedParts := []string{
		"/internal/repository/",
		"/internal/persistence/",
	}
	for _, part := range allowedParts {
		if strings.Contains("/"+rel, part) {
			return true
		}
	}
	allowedPrefixes := []string{
		"repository/",
		"persistence/",
		"db/",
		"dbtest/",
		"migration/",
		"cmd/",
		"internal/bootstrap/",
	}
	for _, prefix := range allowedPrefixes {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

func httpAPIBoundaryFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/api/httpapi/")
}

func repositoryImportPath(path string) bool {
	if path == "github.com/irovee/starter-base/repository" {
		return false
	}
	return strings.Contains(path, "/internal/repository") ||
		strings.Contains(path, "/repository/postgres") ||
		strings.HasSuffix(path, "/repository")
}

func concreteRepositoryImportPath(path string) bool {
	return strings.Contains(path, "/internal/repository/postgres") ||
		strings.Contains(path, "/repository/postgres")
}

func apiImportPath(path string) bool {
	return strings.Contains(path, "/internal/api/")
}

func repositoryBoundaryFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/repository/") ||
		strings.HasPrefix(rel, "repository/")
}

func usecaseBoundaryFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/usecase/")
}

func serviceBoundaryFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/service/")
}

func domainLayerFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains("/"+rel, "/internal/domain/")
}

func httpDTOImportPath(path string) bool {
	return strings.Contains(path, "/internal/api/httpapi/dto")
}

func generatedDomainDTOBridgeFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	return strings.HasSuffix(base, ".gen.go") ||
		base == "generate.go" ||
		base == "resource_definition.go"
}

func generatedGORMRouteRegistrationFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	if !strings.Contains("/"+rel, "/internal/api/httpapi/") {
		return false
	}
	base := filepath.Base(rel)
	return base == "crud_routes.gen.go"
}

func generatedRuntimeBindingFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	return rel == "runtimebinding/runtime.gen.go"
}

func directGORMCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if _, ok := directGORMMethods()[sel.Sel.Name]; !ok {
		return false
	}
	return gormReceiver(sel.X)
}

func directGORMMethods() map[string]struct{} {
	return map[string]struct{}{
		"Where":       {},
		"First":       {},
		"Find":        {},
		"Raw":         {},
		"Exec":        {},
		"Create":      {},
		"Save":        {},
		"Updates":     {},
		"Update":      {},
		"Delete":      {},
		"WithContext": {},
		"Transaction": {},
	}
}

func gormReceiver(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "db" || e.Name == "tx" || e.Name == "gormDB"
	case *ast.SelectorExpr:
		if e.Sel.Name == "db" || e.Sel.Name == "DB" || e.Sel.Name == "tx" {
			return true
		}
		return gormReceiver(e.X)
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		return ok && directGORMCall(e) && gormReceiver(sel.X)
	case *ast.ParenExpr:
		return gormReceiver(e.X)
	default:
		return false
	}
}

func tenantFieldClientWritable(lit *ast.CompositeLit) bool {
	fields := keyedCompositeFields(lit)
	if !fieldStringEquals(fields["DBColumn"], "tenant_id") && !fieldStringEquals(fields["JSONName"], "tenant_id") && !fieldStringEquals(fields["Name"], "tenant_id") {
		return false
	}
	for _, name := range []string{"Requestable", "Creatable", "Updatable", "Patchable"} {
		if exprIsTrue(fields[name]) {
			return true
		}
	}
	return false
}

func validateSwaggerContract(file *ast.File, fset *token.FileSet, rel string, dtoTypes map[string]struct{}) []Violation {
	declaredTypes := declaredTypeNames(file)
	seenRouters := map[string]int{}
	var violations []Violation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !strings.HasSuffix(fn.Name.Name, "SwaggerDoc") {
			continue
		}
		if fn.Doc == nil {
			violations = append(violations, Violation{
				File:    rel,
				Line:    fset.Position(fn.Pos()).Line,
				Code:    basevalidation.CodeSwaggerContractMissingRouter,
				Message: mustProductionRule(basevalidation.CodeSwaggerContractMissingRouter).message,
			})
			continue
		}
		hasRouter := false
		for _, comment := range fn.Doc.List {
			line := fset.Position(comment.Pos()).Line
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(comment.Text), "//"))
			if ref, ok := swaggerReferencedType(text); ok && !swaggerTypeDeclared(ref, declaredTypes, dtoTypes) {
				validationRule := mustProductionRule("swagger_contract_missing_type")
				violations = append(violations, Violation{
					File:    rel,
					Line:    line,
					Code:    validationRule.code,
					Message: fmt.Sprintf("%s: %s", validationRule.message, ref),
				})
			}
			if swaggerRemovedSearchParam(text) {
				validationRule := mustProductionRule("swagger_contract_removed_search")
				violations = append(violations, Violation{
					File:    rel,
					Line:    line,
					Code:    validationRule.code,
					Message: validationRule.message,
				})
			}
			if strings.HasPrefix(text, "@Router ") {
				hasRouter = true
				key, ok := swaggerRouterKey(text)
				if !ok {
					validationRule := mustProductionRule("swagger_contract_invalid_router")
					violations = append(violations, Violation{
						File:    rel,
						Line:    line,
						Code:    validationRule.code,
						Message: validationRule.message,
					})
					continue
				}
				if firstLine, exists := seenRouters[key]; exists {
					validationRule := mustProductionRule("swagger_contract_duplicate_router")
					violations = append(violations, Violation{
						File:    rel,
						Line:    line,
						Code:    validationRule.code,
						Message: fmt.Sprintf("%s: %s first declared on line %d", validationRule.message, key, firstLine),
					})
					continue
				}
				seenRouters[key] = line
			}
		}
		if !hasRouter {
			validationRule := mustProductionRule("swagger_contract_missing_router")
			violations = append(violations, Violation{
				File:    rel,
				Line:    fset.Position(fn.Pos()).Line,
				Code:    validationRule.code,
				Message: validationRule.message,
			})
		}
	}
	return violations
}

func swaggerRemovedSearchParam(text string) bool {
	fields := strings.Fields(text)
	return len(fields) >= 4 && fields[0] == "@Param" && fields[1] == "search" && fields[2] == "query"
}

func declaredTypeNames(file *ast.File) map[string]struct{} {
	out := map[string]struct{}{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if ok {
				out[typeSpec.Name.Name] = struct{}{}
			}
		}
	}
	return out
}

func swaggerReferencedType(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", false
	}
	switch fields[0] {
	case "@Param":
		if len(fields) >= 4 && fields[2] == "body" {
			return fields[3], true
		}
	case "@Success":
		for i, field := range fields {
			if (strings.HasPrefix(field, "{object}") || strings.HasPrefix(field, "{array}")) && i+1 < len(fields) {
				return fields[i+1], true
			}
		}
	}
	return "", false
}

func swaggerRouterKey(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) < 3 || fields[0] != "@Router" {
		return "", false
	}
	path := fields[1]
	method := strings.Trim(fields[2], "[]")
	if !strings.HasPrefix(path, "/") || method == "" || strings.Contains(method, " ") {
		return "", false
	}
	return strings.ToUpper(method) + " " + path, true
}

func swaggerTypeDeclared(raw string, declaredTypes map[string]struct{}, dtoTypes map[string]struct{}) bool {
	name := normalizeSwaggerTypeName(raw)
	if name == "" || swaggerBuiltinType(name) {
		return true
	}
	if _, ok := declaredTypes[name]; ok {
		return true
	}
	if dtoTypes != nil {
		if _, ok := dtoTypes[name]; ok {
			return true
		}
	}
	return false
}

func normalizeSwaggerTypeName(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "[]")
	raw = strings.TrimPrefix(raw, "*")
	if idx := strings.LastIndex(raw, "."); idx >= 0 {
		raw = raw[idx+1:]
	}
	return strings.Trim(raw, "{}")
}

func swaggerBuiltinType(name string) bool {
	switch name {
	case "", "any", "interface{}", "string", "int", "int64", "float64", "bool", "map[string]string", "map[string]any":
		return true
	default:
		return false
	}
}

func productionDTOTypeNames(moduleDir string) (map[string]struct{}, error) {
	dtoDir := filepath.Join(moduleDir, "internal", "api", "httpapi", "dto")
	if info, err := os.Stat(dtoDir); err != nil || !info.IsDir() {
		return nil, nil
	}
	types := map[string]struct{}{}
	err := filepath.WalkDir(dtoDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if ok {
					types[typeSpec.Name.Name] = struct{}{}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return types, nil
}

func dtoImportAliases(file *ast.File) map[string]struct{} {
	aliases := map[string]struct{}{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if !strings.HasSuffix(path, "/internal/api/httpapi/dto") {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name == "." || imp.Name.Name == "_" {
				continue
			}
			aliases[imp.Name.Name] = struct{}{}
			continue
		}
		aliases["dto"] = struct{}{}
	}
	return aliases
}

func missingDTOType(sel *ast.SelectorExpr, aliases map[string]struct{}, dtoTypes map[string]struct{}) bool {
	if len(aliases) == 0 || dtoTypes == nil {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if _, ok := aliases[ident.Name]; !ok {
		return false
	}
	_, ok = dtoTypes[sel.Sel.Name]
	return !ok
}

func isRepositoryNewRepositoryFromSpecCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fun.Sel.Name == "NewRepositoryFromSpec"
	case *ast.IndexExpr:
		return isRepositoryNewRepositoryFromSpecExpr(fun.X)
	case *ast.IndexListExpr:
		return isRepositoryNewRepositoryFromSpecExpr(fun.X)
	default:
		return false
	}
}

func isRepositoryNewRepositoryFromSpecExpr(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "NewRepositoryFromSpec"
}

type productionAllowanceSet map[string]map[int]struct{}

func (s productionAllowanceSet) allowed(token string, line int) bool {
	if line == 0 {
		return false
	}
	lines := s[token]
	if lines == nil {
		return false
	}
	_, ok := lines[line]
	return ok
}

func (s productionAllowanceSet) add(token string, line int) {
	if line == 0 {
		return
	}
	if s[token] == nil {
		s[token] = map[int]struct{}{}
	}
	s[token][line] = struct{}{}
}

func productionAllowances(file *ast.File, fset *token.FileSet, src []byte) productionAllowanceSet {
	allowances := productionAllowanceSet{}
	lines := strings.Split(string(src), "\n")
	for _, group := range file.Comments {
		for _, comment := range group.List {
			line := fset.Position(comment.Pos()).Line
			for _, validationRule := range rules() {
				if validationRule.allow != "" && strings.Contains(comment.Text, validationRule.allow) {
					allowances.add(validationRule.allow, line)
					allowances.add(validationRule.allow, nextCodeLine(lines, line))
				}
			}
		}
	}
	return allowances
}

func nextCodeLine(lines []string, commentLine int) int {
	for i := commentLine; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "*/") {
			continue
		}
		return i + 1
	}
	return 0
}

func productionRuleByCode(code string) (staticRule, bool) {
	for _, validationRule := range rules() {
		if validationRule.code == code {
			return validationRule, true
		}
	}
	return staticRule{}, false
}

func classifyProductionCall(call *ast.CallExpr, rel string, baseModule bool) (code string, message string, ok bool) {
	if isSelectorCall(call, "gin", "Logger") {
		validationRule, _ := productionRuleByCode("gin_logger")
		return validationRule.code, validationRule.message, true
	}
	if isSelectorCall(call, "gin", "Recovery") {
		validationRule, _ := productionRuleByCode("gin_recovery")
		return validationRule.code, validationRule.message, true
	}
	if isSelectorCall(call, "gin", "New") {
		validationRule, _ := productionRuleByCode("gin_new")
		return validationRule.code, validationRule.message, true
	}
	if isNamedCall(call, "ReadinessHandler") && len(call.Args) > 0 && isNilIdent(call.Args[0]) {
		validationRule, _ := productionRuleByCode("nil_readiness")
		return validationRule.code, validationRule.message, true
	}
	if isSelectorMethod(call, "JSON") && (hasGinHErrorEnvelope(call) || hasResponseErrorPayload(call)) {
		validationRule, _ := productionRuleByCode("direct_json_error")
		return validationRule.code, validationRule.message, true
	}
	if isSelectorMethod(call, "JSON") {
		validationRule, _ := productionRuleByCode("direct_json_success")
		return validationRule.code, validationRule.message, true
	}
	if isSelectorMethod(call, "Transaction") && !persistenceBoundaryAllowedFile(rel, baseModule) {
		validationRule, _ := productionRuleByCode("direct_transaction")
		return validationRule.code, validationRule.message, true
	}
	if isNamedCall(call, "LoadServerConfig") {
		validationRule, _ := productionRuleByCode("deprecated_server_config")
		return validationRule.code, validationRule.message, true
	}
	return "", "", false
}

func moduleHTTPDirectGinBind(rel string, call *ast.CallExpr, baseModule bool) bool {
	if call == nil || baseModule {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !strings.Contains(rel, "internal/api/httpapi/") {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "httpx" {
		return sel.Sel.Name == "BindJSON"
	}
	switch sel.Sel.Name {
	case "ShouldBind", "ShouldBindJSON", "ShouldBindBodyWith", "Bind", "BindJSON":
		return true
	default:
		return false
	}
}

func rawSQLAllowedFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	allowedPrefixes := []string{
		"internal/repository/",
		"repository/",
		"query/",
		"dbtest/",
		"cmd/fieldgen/",
		"migration/",
	}
	for _, prefix := range allowedPrefixes {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	allowedFiles := map[string]struct{}{
		"cmd/uuidcutover/main.go":                  {},
		"db/health.go":                             {},
		"db/schema_policy.go":                      {},
		"eav/values.go":                            {},
		"moduleops/postgres/operations.go":         {},
		"moduleops/postgres/job_availability.go":   {},
		"moduleops/postgres/scheduler_fence.go":    {},
		"moduleops/postgres/published_replay.go":   {},
		"saga/postgres/inspection.go":              {},
		"moduleops/postgres/idempotency.go":        {},
		"moduleops/postgres/deadletter.go":         {},
		"moduleops/postgres/delivery_recovery.go":  {},
		"moduleops/postgres/entitytimeline.go":     {},
		"moduleops/postgres/inbox.go":              {},
		"moduleops/postgres/outbox.go":             {},
		"moduleops/postgres/purge.go":              {},
		"moduleops/postgres/purge_executor.go":     {},
		"moduleops/postgres/retention_planning.go": {},
		"moduleops/postgres/scheduler.go":          {},
		"moduleops/postgres/settings.go":           {},
		"saga/postgres/schema.go":                  {},
		"saga/postgres/entitytimeline.go":          {},
		"saga/postgres/store.go":                   {},
	}
	_, ok := allowedFiles[rel]
	return ok
}

func rawSQLViolations(call *ast.CallExpr) []staticRule {
	validationRule, _ := productionRuleByCode("raw_sql")
	if isSelectorMethodNamed(call, map[string]struct{}{
		"Raw":    {},
		"Exec":   {},
		"Where":  {},
		"Joins":  {},
		"Order":  {},
		"Select": {},
		"Group":  {},
		"Having": {},
	}) && len(call.Args) > 0 && exprContainsSQL(call.Args[0]) {
		return []staticRule{validationRule}
	}
	if isSelectorCall(call, "fmt", "Sprintf") && len(call.Args) > 0 && exprContainsSQL(call.Args[0]) {
		return []staticRule{validationRule}
	}
	return nil
}

func isSelectorMethodNamed(call *ast.CallExpr, names map[string]struct{}) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	_, ok = names[sel.Sel.Name]
	return ok
}

func exprContainsSQL(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return false
		}
		value, err := strconv.Unquote(e.Value)
		if err != nil {
			value = e.Value
		}
		return looksLikeSQL(value)
	case *ast.BinaryExpr:
		return exprContainsSQL(e.X) || exprContainsSQL(e.Y)
	case *ast.CallExpr:
		return rawSQLCallReturnsSQL(e)
	default:
		return false
	}
}

func rawSQLCallReturnsSQL(call *ast.CallExpr) bool {
	if isSelectorCall(call, "fmt", "Sprintf") && len(call.Args) > 0 {
		return exprContainsSQL(call.Args[0])
	}
	return false
}

func looksLikeSQL(value string) bool {
	upper := strings.ToUpper(value)
	needles := []string{
		"SELECT ",
		"INSERT ",
		"UPDATE ",
		"DELETE ",
		" WHERE ",
		" JOIN ",
		" ORDER BY ",
		" GROUP BY ",
		" HAVING ",
		" IN (SELECT ",
	}
	for _, needle := range needles {
		if strings.Contains(upper, needle) {
			return true
		}
	}
	return false
}

func routerPolicyViolations(call *ast.CallExpr) []staticRule {
	if !isNamedCall(call, "NewGinRouter") {
		return nil
	}
	if len(call.Args) == 0 {
		return rulesByCodes("router_security_disabled", "router_access_logs_disabled", "router_readiness_missing")
	}
	lit, ok := call.Args[0].(*ast.CompositeLit)
	if !ok || !typeNameIs(lit.Type, "RouterConfig") {
		return rulesByCodes("router_security_disabled", "router_access_logs_disabled", "router_readiness_missing")
	}
	fields := keyedCompositeFields(lit)
	var violations []staticRule
	if !exprIsTrue(fields["EnableSecurity"]) {
		violations = append(violations, mustProductionRule("router_security_disabled"))
	}
	if !exprIsTrue(fields["AccessLogs"]) {
		violations = append(violations, mustProductionRule("router_access_logs_disabled"))
	}
	if exprMissingOrNil(fields["Readiness"]) {
		violations = append(violations, mustProductionRule("router_readiness_missing"))
	}
	return violations
}

func serverConfigIncomplete(lit *ast.CompositeLit) bool {
	if !typeNameIs(lit.Type, "ServerConfig") {
		return false
	}
	if len(lit.Elts) == 0 {
		return false
	}
	fields := keyedCompositeFields(lit)
	required := []string{
		"ReadTimeout",
		"WriteTimeout",
		"IdleTimeout",
		"ShutdownTimeout",
		"MaxBodyBytes",
		"MaxHeaderBytes",
	}
	for _, name := range required {
		if exprMissingOrZero(fields[name]) {
			return true
		}
	}
	return false
}

func productionConfigIncomplete(lit *ast.CompositeLit) bool {
	if !typeNameIs(lit.Type, "ProductionConfig") {
		return false
	}
	if len(lit.Elts) == 0 {
		return false
	}
	fields := keyedCompositeFields(lit)
	if exprMissingOrNil(fields["HTTP"]) || exprMissingOrNil(fields["Router"]) {
		return true
	}
	return false
}

func crudAuthorizationMissing(lit *ast.CompositeLit) bool {
	if !typeNameIs(lit.Type, "CRUDUseCaseConfig") {
		return false
	}
	fields := keyedCompositeFields(lit)
	if exprIsTrue(fields["PublicResource"]) {
		return false
	}
	if !exprMissingOrNil(fields["Policy"]) {
		return false
	}
	return true
}

func rulesByCodes(codes ...string) []staticRule {
	rules := make([]staticRule, 0, len(codes))
	for _, code := range codes {
		rules = append(rules, mustProductionRule(code))
	}
	return rules
}

func mustProductionRule(code string) staticRule {
	validationRule, ok := productionRuleByCode(code)
	if !ok {
		panic("missing production validation validationRule: " + code)
	}
	return validationRule
}

func keyedCompositeFields(lit *ast.CompositeLit) map[string]ast.Expr {
	fields := map[string]ast.Expr{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		fields[key.Name] = kv.Value
	}
	return fields
}

func exprIsTrue(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "true"
}

func fieldStringEquals(expr ast.Expr, expected string) bool {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	return value == expected
}

func exprMissingOrNil(expr ast.Expr) bool {
	if expr == nil {
		return true
	}
	return isNilIdent(expr)
}

func exprMissingOrZero(expr ast.Expr) bool {
	if expr == nil {
		return true
	}
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Value == "0"
}

func typeNameIs(expr ast.Expr, name string) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == name
	case *ast.SelectorExpr:
		return t.Sel.Name == name
	case *ast.IndexExpr:
		return typeNameIs(t.X, name)
	case *ast.IndexListExpr:
		return typeNameIs(t.X, name)
	default:
		return false
	}
}

func isSelectorCall(call *ast.CallExpr, packageName string, selector string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != selector {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == packageName
}

func fileContainsCall(file *ast.File, match func(*ast.CallExpr) bool) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !match(call) {
			return true
		}
		found = true
		return false
	})
	return found
}

func funcContainsCall(body *ast.BlockStmt, match func(*ast.CallExpr) bool) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !match(call) {
			return true
		}
		found = true
		return false
	})
	return found
}

func fileContainsIdentCall(file *ast.File, name string) bool {
	return fileContainsCall(file, func(call *ast.CallExpr) bool {
		ident, ok := call.Fun.(*ast.Ident)
		return ok && ident.Name == name
	})
}

func fileContainsSelectorCall(file *ast.File, name string) bool {
	return fileContainsCall(file, func(call *ast.CallExpr) bool {
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel != nil && sel.Sel.Name == name
	})
}

func isHTTPXNewResourceFromDomainConfigCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return isHTTPXNewResourceFromDomainConfigExpr(fun)
	case *ast.IndexExpr:
		return isHTTPXNewResourceFromDomainConfigExpr(fun.X)
	case *ast.IndexListExpr:
		return isHTTPXNewResourceFromDomainConfigExpr(fun.X)
	default:
		return false
	}
}

func isHTTPXNewResourceFromDomainConfigExpr(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "NewResourceFromDomainConfig" {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == "httpx"
}

func isSelectorMethod(call *ast.CallExpr, selector string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == selector
}

func isNamedCall(call *ast.CallExpr, name string) bool {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == name
	case *ast.SelectorExpr:
		return fun.Sel.Name == name
	default:
		return false
	}
}

func hasGinHErrorEnvelope(call *ast.CallExpr) bool {
	if len(call.Args) < 2 {
		return false
	}
	lit, ok := call.Args[1].(*ast.CompositeLit)
	if !ok || !isGinHType(lit.Type) {
		return false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.BasicLit)
		if ok && (strings.Trim(key.Value, "`\"") == "error" || strings.Trim(key.Value, "`\"") == "code") {
			return true
		}
	}
	return false
}

func hasResponseErrorPayload(call *ast.CallExpr) bool {
	if len(call.Args) < 2 {
		return false
	}
	status, ok := call.Args[0].(*ast.Ident)
	if !ok || status.Name != "status" {
		return false
	}
	payload, ok := call.Args[1].(*ast.Ident)
	return ok && payload.Name == "payload"
}

func isGinHType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "H" {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == "gin"
}
