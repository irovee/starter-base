package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/irovee/starter-base/generated"
	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/production/boundary"
	"github.com/irovee/starter-base/production/staticcheck"
	basevalidation "github.com/irovee/starter-base/validation"
)

func runValidate(args []string) error {
	if len(args) == 0 {
		return errors.New(validateUsage())
	}
	switch args[0] {
	case "production":
		fs := flag.NewFlagSet("validate production", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		migrationsDir := fs.String("migrations-dir", "migrations", "migrations directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		profile := fs.String("profile", "strict", "production validation profile: strict, release, generated, legacy, http-only, migration-only")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateProductionWithOptions(*moduleDir, *migrationsDir, *jsonOutput, *profile)
	case "generated":
		fs := flag.NewFlagSet("validate generated", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateGeneratedWithOptions(*moduleDir, *jsonOutput)
	case "registries":
		fs := flag.NewFlagSet("validate registries", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateRegistriesWithOptions(*moduleDir, *jsonOutput)
	case "manifest":
		fs := flag.NewFlagSet("validate manifest", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateManifestWithOptions(*moduleDir, *jsonOutput)
	case "boundaries":
		fs := flag.NewFlagSet("validate boundaries", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateBoundariesWithOptions(*moduleDir, *jsonOutput)
	case "docs":
		fs := flag.NewFlagSet("validate docs", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateDocsWithOptions(*moduleDir, *jsonOutput)
	case "decisions":
		fs := flag.NewFlagSet("validate decisions", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateDecisionsWithOptions(*moduleDir, *jsonOutput)
	case "module-contract":
		fs := flag.NewFlagSet("validate module-contract", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateModuleContractWithOptions(*moduleDir, *jsonOutput)
	case "agent-contracts":
		fs := flag.NewFlagSet("validate agent-contracts", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "repository root or module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateAgentContractsWithOptions(*moduleDir, *jsonOutput)
	case "module-operations":
		fs := flag.NewFlagSet("validate module-operations", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		inventory := fs.String("inventory", "", "optional module operations adoption inventory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateModuleOperationsWithOptions(*moduleDir, *inventory, *jsonOutput)
	case "index-contract":
		fs := flag.NewFlagSet("validate index-contract", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		strict := fs.Bool("strict", false, "reject schema indexes without a workload or integrity role")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateQueryIndexCatalog(*moduleDir, *strict)
	case "resource-sources":
		fs := flag.NewFlagSet("validate resource-sources", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		baseline := fs.String("baseline", "", "optional YAML baseline of existing legacy entity-first resources")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateResourceSourcesWithOptions(*moduleDir, *baseline, *jsonOutput)
	case "openapi":
		fs := flag.NewFlagSet("validate openapi", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateOpenAPIWithOptions(*moduleDir, *jsonOutput)
	case "migration-metadata":
		fs := flag.NewFlagSet("validate migration-metadata", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		migrationsDir := fs.String("migrations-dir", "migrations", "migrations directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateMigrationMetadataWithOptions(*moduleDir, *migrationsDir, *jsonOutput)
	case "compatibility":
		fs := flag.NewFlagSet("validate compatibility", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateCompatibility(*moduleDir, *jsonOutput)
	case "idempotent":
		fs := flag.NewFlagSet("validate idempotent", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateIdempotentWithOptions(*moduleDir, *jsonOutput)
	case "production-grade":
		fs := flag.NewFlagSet("validate production-grade", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		migrationsDir := fs.String("migrations-dir", "migrations", "migrations directory")
		jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
		skipGenerated := fs.Bool("skip-generated", false, "skip generated drift validation")
		skipMigrations := fs.Bool("skip-migrations", false, "skip migration validation")
		migrationProfile := fs.String("migration-profile", "strict", "migration validation profile: strict, release, generated, legacy")
		profile := fs.String("profile", "strict", "production validation profile: strict, release, generated, legacy, http-only, migration-only")
		resourceSourceBaseline := fs.String("resource-source-baseline", "", "optional YAML baseline for legacy entity-first resources")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateProductionGrade(productionGradeOptions{
			ModuleDir:              *moduleDir,
			MigrationsDir:          *migrationsDir,
			JSONOutput:             *jsonOutput,
			SkipGenerated:          *skipGenerated,
			SkipMigrations:         *skipMigrations,
			MigrationProfile:       *migrationProfile,
			Profile:                *profile,
			ResourceSourceBaseline: *resourceSourceBaseline,
		})
	case "ci":
		fs := flag.NewFlagSet("validate ci", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		migrationsDir := fs.String("migrations-dir", "migrations", "migrations directory")
		testPattern := fs.String("test", "./...", "go test package pattern")
		vetPattern := fs.String("vet", "./...", "go vet package pattern")
		skipGenerated := fs.Bool("skip-generated", false, "skip generated drift validation")
		skipMigrations := fs.Bool("skip-migrations", false, "skip migration validation")
		skipTests := fs.Bool("skip-tests", false, "skip go test")
		skipVet := fs.Bool("skip-vet", false, "skip go vet")
		migrationProfile := fs.String("migration-profile", "strict", "migration validation profile: strict, release, generated, legacy")
		resourceSourceBaseline := fs.String("resource-source-baseline", "", "optional YAML baseline for legacy entity-first resources")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return validateCI(ciValidationOptions{
			ModuleDir:              *moduleDir,
			MigrationsDir:          *migrationsDir,
			TestPattern:            *testPattern,
			VetPattern:             *vetPattern,
			SkipGenerated:          *skipGenerated,
			SkipMigrations:         *skipMigrations,
			SkipTests:              *skipTests,
			SkipVet:                *skipVet,
			MigrationProfile:       *migrationProfile,
			ResourceSourceBaseline: *resourceSourceBaseline,
		})
	default:
		return errors.New(validateUsage())
	}
}

func validateUsage() string {
	return "usage: monkgen validate <production|generated|registries|manifest|boundaries|docs|decisions|module-contract|agent-contracts|module-operations|resource-sources|openapi|migration-metadata|compatibility|idempotent|production-grade|ci> -module-dir ."
}

type ciValidationOptions struct {
	ModuleDir              string
	MigrationsDir          string
	TestPattern            string
	VetPattern             string
	SkipGenerated          bool
	SkipMigrations         bool
	SkipTests              bool
	SkipVet                bool
	MigrationProfile       string
	ResourceSourceBaseline string
}

func validateCI(opts ciValidationOptions) error {
	if opts.ModuleDir == "" {
		opts.ModuleDir = "."
	}
	if opts.MigrationsDir == "" {
		opts.MigrationsDir = "migrations"
	}
	if opts.MigrationProfile == "" {
		opts.MigrationProfile = "strict"
	}
	if opts.TestPattern == "" {
		opts.TestPattern = "./..."
	}
	if opts.VetPattern == "" {
		opts.VetPattern = "./..."
	}
	absModuleDir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return err
	}
	resourceSourceBaseline := opts.ResourceSourceBaseline
	if resourceSourceBaseline == "" {
		resourceSourceBaseline = defaultResourceSourceBaseline(absModuleDir)
	}
	steps := []ciValidationStep{
		{
			Name: "compatibility validation",
			Run: func() error {
				return validateCompatibility(absModuleDir, false)
			},
		},
		{
			Name: "manifest validation",
			Run: func() error {
				return validateManifestWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "registry validation",
			Run: func() error {
				return validateRegistriesWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "production validation",
			Run: func() error {
				return validateProductionWithOptions(absModuleDir, opts.MigrationsDir, false, "strict")
			},
		},
		{
			Name: "boundary validation",
			Run: func() error {
				return validateBoundariesWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "openapi validation",
			Run: func() error {
				return validateOpenAPIWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "docs validation",
			Run: func() error {
				return validateDocsWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "decision validation",
			Run: func() error {
				return validateDecisionsWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "module contract validation",
			Run: func() error {
				return validateModuleContractWithOptions(absModuleDir, false)
			},
		},
		{
			Name: "coding-agent contract validation",
			Run: func() error {
				return validateAgentContractsWithOptions(absModuleDir, false)
			},
		},
	}
	repositoryRoot := repositoryRootForModule(absModuleDir)
	if absModuleDir == repositoryRoot && hasModuleOperationsInventory(repositoryRoot) {
		steps = append(steps, ciValidationStep{
			Name: "module operations adoption validation",
			Run: func() error {
				return validateModuleOperationsWithOptions(absModuleDir, "", false)
			},
		})
	}
	steps = append(steps, ciValidationStep{
		Name: "resource source validation",
		Run: func() error {
			return validateResourceSourcesWithOptions(absModuleDir, resourceSourceBaseline, false)
		},
	})
	if !opts.SkipGenerated {
		steps = append(steps, ciValidationStep{
			Name: "generated validation",
			Run: func() error {
				return validateGeneratedWithOptions(absModuleDir, false)
			},
		})
		steps = append(steps, ciValidationStep{
			Name: "idempotent validation",
			Run: func() error {
				return validateIdempotentWithOptions(absModuleDir, false)
			},
		})
	}
	if !opts.SkipMigrations {
		steps = append(steps, ciValidationStep{
			Name: "migration validation",
			Run: func() error {
				migrationDir := filepath.Join(absModuleDir, opts.MigrationsDir)
				routineErrs, err := migration.ValidateNoPersistentRoutines(absModuleDir)
				if err != nil {
					return err
				}
				errs, err := migration.ValidateDir(migrationDir)
				if err != nil {
					if os.IsNotExist(err) {
						errs = nil
					} else {
						return err
					}
				}
				errs = filterMigrationErrors(append(errs, routineErrs...), opts.MigrationProfile)
				if len(errs) == 0 {
					fmt.Fprintf(os.Stdout, "migration validation passed: %s\n", absModuleDir)
					return nil
				}
				for _, validationErr := range errs {
					fmt.Fprintf(os.Stderr, "%s: %s\n", validationErr.File, validationErr.Message)
				}
				return fmt.Errorf("migration validation failed: %d violation(s)", len(errs))
			},
		})
		steps = append(steps, ciValidationStep{
			Name: "migration metadata validation",
			Run: func() error {
				report, err := migrationMetadataValidationReport(absModuleDir, opts.MigrationsDir)
				if err != nil {
					return err
				}
				if err := emitValidationReport(report, false, fmt.Sprintf("migration metadata validation passed: %s", absModuleDir)); err != nil {
					return err
				}
				if len(report.Violations) > 0 {
					return fmt.Errorf("migration metadata validation failed: %d violation(s)", len(report.Violations))
				}
				return nil
			},
		})
	}
	steps = append(steps, ciValidationStep{
		Name: "production-grade validation",
		Run: func() error {
			return validateProductionGrade(productionGradeOptions{
				ModuleDir:              absModuleDir,
				MigrationsDir:          opts.MigrationsDir,
				SkipGenerated:          opts.SkipGenerated,
				SkipMigrations:         opts.SkipMigrations,
				MigrationProfile:       opts.MigrationProfile,
				Profile:                "strict",
				ResourceSourceBaseline: resourceSourceBaseline,
			})
		},
	})
	if !opts.SkipTests {
		steps = append(steps, ciValidationStep{
			Name: "go test",
			Run: func() error {
				patterns, err := activeGoPackagePatterns(absModuleDir, opts.TestPattern)
				if err != nil {
					return err
				}
				return runCmd(absModuleDir, append([]string{"go", "test"}, patterns...)...)
			},
		})
	}
	if !opts.SkipVet {
		steps = append(steps, ciValidationStep{
			Name: "go vet",
			Run: func() error {
				patterns, err := activeGoPackagePatterns(absModuleDir, opts.VetPattern)
				if err != nil {
					return err
				}
				return runCmd(absModuleDir, append([]string{"go", "vet"}, patterns...)...)
			},
		})
	}
	results := make([]ciValidationResult, 0, len(steps))
	for _, step := range steps {
		fmt.Fprintf(os.Stdout, "==> %s\n", step.Name)
		if err := step.Run(); err != nil {
			results = append(results, ciValidationResult{Name: step.Name, Status: "failed"})
			printCIValidationSummary(results)
			return fmt.Errorf("%s failed: %w", step.Name, err)
		}
		results = append(results, ciValidationResult{Name: step.Name, Status: "passed"})
	}
	printCIValidationSummary(results)
	fmt.Fprintf(os.Stdout, "ci validation passed: %s\n", absModuleDir)
	return nil
}

func activeGoPackagePatterns(moduleDir, requested string) ([]string, error) {
	if requested != "./..." || !samePath(moduleDir, repositoryRootForModule(moduleDir)) || !moduleDirHasBaseDocs(moduleDir) {
		return []string{requested}, nil
	}
	command := exec.Command("go", "list", "-e", "-f", "{{.ImportPath}}\t{{.Dir}}", "./...")
	command.Dir = moduleDir
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("list active Go packages: %w", err)
	}
	patterns := make([]string, 0)
	seen := map[string]struct{}{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 2 || strings.TrimSpace(fields[0]) == "" || strings.TrimSpace(fields[1]) == "" {
			return nil, fmt.Errorf("go list returned malformed package coordinate %q", line)
		}
		if isRootInactiveGoPackage(moduleDir, fields[1]) {
			continue
		}
		if _, duplicate := seen[fields[0]]; duplicate {
			continue
		}
		seen[fields[0]] = struct{}{}
		patterns = append(patterns, fields[0])
	}
	sort.Strings(patterns)
	if len(patterns) == 0 {
		return nil, fmt.Errorf("active Go package set is empty")
	}
	return patterns, nil
}

func isRootInactiveGoPackage(moduleDir, packageDir string) bool {
	rel, err := filepath.Rel(moduleDir, packageDir)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return false
	}
	first := strings.Split(filepath.ToSlash(rel), "/")[0]
	return first == "archive" || first == ".development_archive" || first == ".worktrees"
}

func defaultResourceSourceBaseline(moduleDir string) string {
	path := filepath.Join(repositoryRootForModule(moduleDir), "architecture", "base", "legacy_resource_sources.yaml")
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return ""
}

type ciValidationStep struct {
	Name string
	Run  func() error
}

type ciValidationResult struct {
	Name   string
	Status string
}

func printCIValidationSummary(results []ciValidationResult) {
	fmt.Fprintln(os.Stdout, "==> validation summary")
	for _, result := range results {
		fmt.Fprintf(os.Stdout, "%s: %s\n", result.Name, result.Status)
	}
}

type productionGradeOptions struct {
	ModuleDir              string
	MigrationsDir          string
	JSONOutput             bool
	SkipGenerated          bool
	SkipMigrations         bool
	MigrationProfile       string
	Profile                string
	ResourceSourceBaseline string
}

func newValidationReport(gate string, moduleDir string, violations []productionViolation) basevalidation.Report {
	return basevalidation.NewReport(gate, moduleDir, productionViolationsToValidationViolations(violations))
}

func emitValidationReport(report basevalidation.Report, jsonOutput bool, passedMessage string) error {
	if jsonOutput {
		return basevalidation.WriteJSON(os.Stdout, report)
	}
	if len(report.Violations) == 0 {
		fmt.Fprintln(os.Stdout, passedMessage)
		return nil
	}
	for _, violation := range report.Violations {
		fmt.Fprintln(os.Stderr, violation.String())
	}
	return nil
}

func productionViolationsToValidationViolations(violations []productionViolation) []basevalidation.Violation {
	out := make([]basevalidation.Violation, 0, len(violations))
	for _, violation := range violations {
		out = append(out, basevalidation.Violation{
			File:    violation.File,
			Line:    violation.Line,
			Code:    violation.Code,
			Message: violation.Message,
		})
	}
	return out
}

func validationViolationsToProductionViolations(violations []basevalidation.Violation) []productionViolation {
	out := make([]productionViolation, 0, len(violations))
	for _, violation := range violations {
		out = append(out, productionViolation{
			File:    violation.File,
			Line:    violation.Line,
			Code:    violation.Code,
			Message: violation.Message,
		})
	}
	return out
}

type productionGradeReport struct {
	ModuleDir        string                         `json:"module_dir"`
	Status           string                         `json:"status"`
	Profile          string                         `json:"profile"`
	Health           productionGradeHealth          `json:"health"`
	Production       productionValidationReportData `json:"production"`
	Generated        productionValidationReportData `json:"generated,omitempty"`
	Manifest         productionValidationReportData `json:"manifest"`
	Boundaries       basevalidation.Report          `json:"boundaries"`
	OpenAPI          basevalidation.Report          `json:"openapi"`
	Docs             basevalidation.Report          `json:"docs"`
	Decisions        basevalidation.Report          `json:"decisions"`
	ModuleContract   basevalidation.Report          `json:"module_contract"`
	ModuleOperations basevalidation.Report          `json:"module_operations"`
	ResourceSources  basevalidation.Report          `json:"resource_sources"`
	Migrations       migrationValidationReport      `json:"migrations"`
	MigrationMeta    basevalidation.Report          `json:"migration_metadata"`
	ViolationCounts  map[string]int                 `json:"violation_counts"`
	SkippedGates     []string                       `json:"skipped_gates,omitempty"`
}

type productionGradeHealth struct {
	DomainPackages          int `json:"domain_packages"`
	ResourceDefinitions     int `json:"resource_definitions"`
	ResourceRegistries      int `json:"resource_registries"`
	ResourceContractTests   int `json:"resource_contract_tests"`
	RepositorySpecs         int `json:"repository_specs"`
	RepositoryContractTests int `json:"repository_contract_tests"`
	EmptyGoFiles            int `json:"empty_go_files"`
}

type migrationValidationReport struct {
	Dir        string                `json:"dir"`
	Status     string                `json:"status"`
	Violations []productionViolation `json:"violations"`
}

func validateProductionGrade(opts productionGradeOptions) error {
	if opts.ModuleDir == "" {
		opts.ModuleDir = "."
	}
	if opts.MigrationsDir == "" {
		opts.MigrationsDir = "migrations"
	}
	if opts.MigrationProfile == "" {
		opts.MigrationProfile = "strict"
	}
	if opts.Profile == "" {
		opts.Profile = "strict"
	}
	absModuleDir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return err
	}
	resourceSourceBaseline := opts.ResourceSourceBaseline
	if resourceSourceBaseline == "" {
		resourceSourceBaseline = defaultResourceSourceBaseline(absModuleDir)
	}
	productionReport, err := productionValidationReport(absModuleDir, opts.MigrationsDir, opts.Profile)
	if err != nil {
		return err
	}
	productionReport.Violations = filterProductionMigrationViolations(productionReport.Violations, opts.MigrationProfile)
	productionReport.Status = "passed"
	if len(productionReport.Violations) > 0 {
		productionReport.Status = "failed"
	}
	generatedReport := productionValidationReportData{
		ModuleDir:  absModuleDir,
		Status:     "skipped",
		Violations: []productionViolation{},
	}
	if !opts.SkipGenerated {
		generatedReport, err = generatedValidationReport(absModuleDir)
		if err != nil {
			return err
		}
	}
	manifestReport, err := manifestValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	boundaryReport, err := boundaryValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	openAPIReport, err := openAPIValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	docsReport, err := docsValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	decisionsReport, err := decisionsValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	moduleContractReport, err := moduleContractValidationReport(absModuleDir)
	if err != nil {
		return err
	}
	moduleOperationsReport := basevalidation.NewReport("module-operations", absModuleDir, nil)
	repositoryRoot := repositoryRootForModule(absModuleDir)
	if absModuleDir == repositoryRoot && hasModuleOperationsInventory(repositoryRoot) {
		moduleOperationsReport, err = moduleOperationsValidationReport(absModuleDir, "")
		if err != nil {
			return err
		}
	}
	resourceSourceReport := resourceSourceValidationReport(absModuleDir, resourceSourceBaseline)
	migrationReport := migrationValidationReport{
		Dir:        filepath.Join(absModuleDir, opts.MigrationsDir),
		Status:     "skipped",
		Violations: []productionViolation{},
	}
	migrationMetaReport := basevalidation.NewReport("migration-metadata", absModuleDir, nil)
	if !opts.SkipMigrations {
		migrationReport, err = validateMigrationsForReport(absModuleDir, opts.MigrationsDir, opts.MigrationProfile)
		if err != nil {
			return err
		}
		migrationMetaReport, err = migrationMetadataValidationReport(absModuleDir, opts.MigrationsDir)
		if err != nil {
			return err
		}
	}
	health, err := collectProductionGradeHealth(absModuleDir)
	if err != nil {
		return err
	}
	productionReport.Violations = append(productionReport.Violations, resourceRegistryViolations(absModuleDir)...)
	if len(productionReport.Violations) > 0 {
		productionReport.Status = "failed"
	}
	report := productionGradeReport{
		ModuleDir:        absModuleDir,
		Status:           "passed",
		Profile:          opts.Profile,
		Health:           health,
		Production:       productionReport,
		Generated:        generatedReport,
		Manifest:         manifestReport,
		Boundaries:       boundaryReport,
		OpenAPI:          openAPIReport,
		Docs:             docsReport,
		Decisions:        decisionsReport,
		ModuleContract:   moduleContractReport,
		ModuleOperations: moduleOperationsReport,
		ResourceSources:  resourceSourceReport,
		Migrations:       migrationReport,
		MigrationMeta:    migrationMetaReport,
		ViolationCounts:  map[string]int{},
	}
	if opts.SkipGenerated {
		report.SkippedGates = append(report.SkippedGates, "generated")
	}
	if opts.SkipMigrations {
		report.SkippedGates = append(report.SkippedGates, "migrations", "migration-metadata")
	}
	report.ViolationCounts = violationCounts(
		productionReport.Violations,
		generatedReport.Violations,
		manifestReport.Violations,
		validationViolationsToProductionViolations(boundaryReport.Violations),
		validationViolationsToProductionViolations(openAPIReport.Violations),
		validationViolationsToProductionViolations(docsReport.Violations),
		validationViolationsToProductionViolations(decisionsReport.Violations),
		validationViolationsToProductionViolations(moduleContractReport.Violations),
		validationViolationsToProductionViolations(moduleOperationsReport.Violations),
		validationViolationsToProductionViolations(resourceSourceReport.Violations),
		migrationReport.Violations,
		validationViolationsToProductionViolations(migrationMetaReport.Violations),
	)
	if len(productionReport.Violations) > 0 ||
		len(generatedReport.Violations) > 0 ||
		len(manifestReport.Violations) > 0 ||
		len(boundaryReport.Violations) > 0 ||
		len(openAPIReport.Violations) > 0 ||
		len(docsReport.Violations) > 0 ||
		len(decisionsReport.Violations) > 0 ||
		len(moduleContractReport.Violations) > 0 ||
		len(moduleOperationsReport.Violations) > 0 ||
		len(resourceSourceReport.Violations) > 0 ||
		len(migrationReport.Violations) > 0 ||
		len(migrationMetaReport.Violations) > 0 {
		report.Status = "failed"
	}
	if opts.JSONOutput {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, string(encoded))
	} else {
		fmt.Fprintf(os.Stdout, "production-grade validation %s: %s\n", report.Status, report.ModuleDir)
		fmt.Fprintf(os.Stdout, "resources=%d registries=%d resource_tests=%d repository_specs=%d repository_tests=%d empty_go_files=%d\n",
			report.Health.ResourceDefinitions,
			report.Health.ResourceRegistries,
			report.Health.ResourceContractTests,
			report.Health.RepositorySpecs,
			report.Health.RepositoryContractTests,
			report.Health.EmptyGoFiles,
		)
		for _, violation := range append(append(append([]productionViolation{}, productionReport.Violations...), generatedReport.Violations...), manifestReport.Violations...) {
			fmt.Fprintln(os.Stderr, violation.String())
		}
		for _, violation := range append(append(append(append(append(append(append(boundaryReport.Violations, openAPIReport.Violations...), docsReport.Violations...), decisionsReport.Violations...), moduleContractReport.Violations...), moduleOperationsReport.Violations...), resourceSourceReport.Violations...), migrationMetaReport.Violations...) {
			fmt.Fprintln(os.Stderr, violation.String())
		}
		for _, violation := range migrationReport.Violations {
			fmt.Fprintln(os.Stderr, violation.String())
		}
	}
	if report.Status == "passed" {
		return nil
	}
	return fmt.Errorf("production-grade validation failed")
}

func boundaryValidationReport(moduleDir string) (basevalidation.Report, error) {
	violations, err := boundary.ValidateModule(boundary.Options{ModuleDir: moduleDir})
	if err != nil {
		return basevalidation.Report{}, err
	}
	return basevalidation.NewReport("boundaries", moduleDir, boundaryViolationsToValidationViolations(violations)), nil
}

func openAPIValidationReport(moduleDir string) (basevalidation.Report, error) {
	resources, err := discoverResourceDefinitions(moduleDir)
	if err != nil {
		return basevalidation.Report{}, err
	}
	resources, err = filterExposedResources(moduleDir, resources)
	if err != nil {
		return basevalidation.Report{}, err
	}
	violations, err := validateOpenAPIArtifacts(moduleDir, resources)
	if err != nil {
		return basevalidation.Report{}, err
	}
	return basevalidation.NewReport("openapi", moduleDir, swaggerViolationsToValidationViolations(violations)), nil
}

func docsValidationReport(moduleDir string) (basevalidation.Report, error) {
	return basevalidation.NewReport("docs", moduleDir, validateDocs(moduleDir)), nil
}

func decisionsValidationReport(moduleDir string) (basevalidation.Report, error) {
	violations, err := validateDecisions(moduleDir)
	if err != nil {
		return basevalidation.Report{}, err
	}
	return basevalidation.NewReport("decisions", moduleDir, violations), nil
}

func moduleContractValidationReport(moduleDir string) (basevalidation.Report, error) {
	violations, err := validateModuleContract(moduleDir)
	if err != nil {
		return basevalidation.Report{}, err
	}
	return basevalidation.NewReport("module-contract", moduleDir, violations), nil
}

func resourceSourceValidationReport(moduleDir string, baselinePath string) basevalidation.Report {
	return basevalidation.NewReport("resource-sources", moduleDir, validateResourceSources(moduleDir, baselinePath))
}

func migrationMetadataValidationReport(moduleDir, migrationsDir string) (basevalidation.Report, error) {
	if migrationsDir == "" {
		migrationsDir = "migrations"
	}
	resources, err := discoverResourceDefinitions(moduleDir)
	if err != nil {
		return basevalidation.Report{}, err
	}
	errs, err := migration.ValidateMetadataDir(filepath.Join(moduleDir, migrationsDir), resources)
	if err != nil {
		if os.IsNotExist(err) {
			errs = nil
		} else {
			return basevalidation.Report{}, err
		}
	}
	return basevalidation.NewReport("migration-metadata", moduleDir, migrationMetadataErrorsToValidationViolations(errs)), nil
}

func validateMigrationsForReport(moduleDir, migrationsDir string, profile string) (migrationValidationReport, error) {
	migrationDir := filepath.Join(moduleDir, migrationsDir)
	report := migrationValidationReport{
		Dir:        migrationDir,
		Status:     "passed",
		Violations: []productionViolation{},
	}
	routineErrs, err := migration.ValidateNoPersistentRoutines(moduleDir)
	if err != nil {
		return migrationValidationReport{}, err
	}
	errs, err := migration.ValidateDir(migrationDir)
	if err != nil {
		if os.IsNotExist(err) {
			errs = nil
		} else {
			return migrationValidationReport{}, err
		}
	}
	errs = append(errs, routineErrs...)
	for _, validationErr := range filterMigrationErrors(errs, profile) {
		report.Violations = append(report.Violations, productionViolation{
			File:    filepath.Join("migration", validationErr.File),
			Code:    basevalidation.CodeMigrationPolicy,
			Message: validationErr.Message,
		})
	}
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	return report, nil
}

func filterMigrationErrors(errs []migration.ValidationError, profile string) []migration.ValidationError {
	hardGate := make([]migration.ValidationError, 0, len(errs))
	profiled := make([]migration.ValidationError, 0, len(errs))
	for _, err := range errs {
		if migration.IsPersistentRoutineViolation(err) {
			hardGate = append(hardGate, err)
			continue
		}
		profiled = append(profiled, err)
	}
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "", "strict", "release":
		return errs
	case "generated", "scaffold":
		return hardGate
	case "legacy":
		out := append([]migration.ValidationError{}, hardGate...)
		for _, err := range profiled {
			msg := err.Message
			if strings.Contains(msg, "unsafe DROP requires") ||
				strings.Contains(msg, "cursor/sort column requires supporting index") ||
				strings.Contains(msg, "index name must start") ||
				strings.Contains(msg, "no-op down migration requires") ||
				strings.Contains(msg, "ADD COLUMN NOT NULL requires") {
				continue
			}
			out = append(out, err)
		}
		return out
	default:
		return errs
	}
}

func filterProductionMigrationViolations(violations []productionViolation, migrationProfile string) []productionViolation {
	switch strings.ToLower(strings.TrimSpace(migrationProfile)) {
	case "generated", "scaffold":
		out := make([]productionViolation, 0, len(violations))
		for _, violation := range violations {
			if strings.HasPrefix(filepath.ToSlash(violation.File), "migration/") &&
				!strings.Contains(violation.Message, "database functions, procedures, and triggers are forbidden") {
				continue
			}
			out = append(out, violation)
		}
		return out
	default:
		return violations
	}
}

func validateRegistriesWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	violations := resourceRegistryViolations(absModuleDir)
	output := newValidationReport("registries", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("registry validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("registry validation failed: %d violation(s)", len(violations))
}

func validateIdempotentWithOptions(moduleDir string, jsonOutput bool) error {
	report, err := generated.ValidateIdempotent(generated.IdempotentOptions{
		ModuleDir: moduleDir,
		KeepTemp:  os.Getenv("MONKGEN_KEEP_GENERATED_TMP") != "",
		TempLog:   os.Stderr,
		Generate: func(copyModuleDir string) error {
			return runGenerate([]string{"-module-dir", copyModuleDir})
		},
	})
	if err != nil {
		return err
	}
	converted := productionValidationReportData{
		ModuleDir:  report.ModuleDir,
		Status:     report.Status,
		Violations: generatedViolationsToProductionViolations(report.Violations),
	}
	output := newValidationReport("idempotent", converted.ModuleDir, converted.Violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("idempotent validation passed: %s", converted.ModuleDir)); err != nil {
		return err
	}
	if len(converted.Violations) == 0 {
		return nil
	}
	return fmt.Errorf("idempotent validation failed: %d violation(s)", len(converted.Violations))
}

func validateManifestWithOptions(moduleDir string, jsonOutput bool) error {
	report, err := manifestValidationReport(moduleDir)
	if err != nil {
		return err
	}
	output := newValidationReport("manifest", report.ModuleDir, report.Violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("manifest validation passed: %s", report.ModuleDir)); err != nil {
		return err
	}
	if len(report.Violations) == 0 {
		return nil
	}
	return fmt.Errorf("manifest validation failed: %d violation(s)", len(report.Violations))
}

func manifestValidationReport(moduleDir string) (productionValidationReportData, error) {
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return productionValidationReportData{}, err
	}
	violations, err := generated.ValidateManifest(absModuleDir)
	if err != nil {
		return productionValidationReportData{}, err
	}
	report := productionValidationReportData{
		ModuleDir:  absModuleDir,
		Status:     "passed",
		Violations: generatedViolationsToProductionViolations(violations),
	}
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	return report, nil
}

func collectProductionGradeHealth(moduleDir string) (productionGradeHealth, error) {
	var health productionGradeHealth
	domainPackages := map[string]struct{}{}
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir {
				name := d.Name()
				if shouldSkipHealthDirectory(moduleDir, path, name) {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(src)
		if strings.TrimSpace(text) == "" {
			health.EmptyGoFiles++
		}
		if strings.Contains(path, filepath.Join("internal", "domain")) {
			domainPackages[filepath.Dir(path)] = struct{}{}
		}
		switch d.Name() {
		case "resource_definition.go", "resource_definition.gen.go":
			if strings.Contains(text, "ResourceDefinition") {
				health.ResourceDefinitions++
			}
		case "resource_registry.go", "resource_registry.gen.go":
			if strings.Contains(text, "Registry") && strings.Contains(text, "ResourceDefinition") {
				health.ResourceRegistries++
			}
		case "resource_definition.gen_test.go":
			if strings.Contains(text, "querytest.AssertListContract") {
				health.ResourceContractTests++
			}
		case "domain_repository.gen.go":
			if strings.Contains(text, "RepositorySpec") {
				health.RepositorySpecs++
			}
		case "repository_spec.gen_test.go":
			if strings.Contains(text, "basecontract.TestRepositoryContract") &&
				strings.Contains(text, "repository.ValidateSpecContract") {
				health.RepositoryContractTests++
			}
		}
		return nil
	})
	if err != nil {
		return productionGradeHealth{}, err
	}
	health.DomainPackages = len(domainPackages)
	return health, nil
}

func shouldSkipHealthDirectory(moduleDir, path, name string) bool {
	if name == ".git" || name == "docs" || name == "node_modules" || name == "vendor" {
		return true
	}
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

func resourceRegistryViolations(moduleDir string) []productionViolation {
	resourceDirs := map[string]string{}
	registryDirs := map[string]struct{}{}
	_ = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != moduleDir {
				name := d.Name()
				if shouldSkipHealthDirectory(moduleDir, path, name) {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || !strings.Contains(path, filepath.Join("internal", "domain")) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(data)
		dir := filepath.Dir(path)
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		switch d.Name() {
		case "resource_definition.go", "resource_definition.gen.go":
			if strings.Contains(text, "ResourceDefinition") {
				// Registry validation is directory-based: each domain package
				// with a ResourceDefinition must expose one Registry in the same
				// package so tooling can consume validated metadata without
				// guessing import paths.
				resourceDirs[dir] = rel
			}
		case "resource_registry.go", "resource_registry.gen.go":
			if strings.Contains(text, "Registry") && strings.Contains(text, "ResourceDefinition") {
				registryDirs[dir] = struct{}{}
			}
		}
		return nil
	})
	violations := make([]productionViolation, 0)
	dirs := make([]string, 0, len(resourceDirs))
	for dir := range resourceDirs {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		if _, ok := registryDirs[dir]; ok {
			continue
		}
		rel := resourceDirs[dir]
		violations = append(violations, productionViolation{
			File:    rel,
			Code:    basevalidation.CodeGeneratedResourceRegistryMissing,
			Message: "resource definition package must expose Registry; run monkgen generate",
		})
	}
	return violations
}

func validateGeneratedWithOptions(moduleDir string, jsonOutput bool) error {
	report, err := generatedValidationReport(moduleDir)
	if err != nil {
		return err
	}
	output := newValidationReport("generated", report.ModuleDir, report.Violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("generated validation passed: %s", report.ModuleDir)); err != nil {
		return err
	}
	if len(report.Violations) == 0 {
		return nil
	}
	return fmt.Errorf("generated validation failed: %d violation(s)", len(report.Violations))
}

func generatedValidationReport(moduleDir string) (productionValidationReportData, error) {
	report, err := generated.ValidateModule(generated.ValidateOptions{
		ModuleDir: moduleDir,
		KeepTemp:  os.Getenv("MONKGEN_KEEP_GENERATED_TMP") != "",
		TempLog:   os.Stderr,
		Generate: func(copyModuleDir string) error {
			return runGenerate([]string{"-module-dir", copyModuleDir})
		},
	})
	if err != nil {
		return productionValidationReportData{}, err
	}
	return productionValidationReportData{
		ModuleDir:  report.ModuleDir,
		Status:     report.Status,
		Violations: generatedViolationsToProductionViolations(report.Violations),
	}, nil
}

func generatedViolationsToProductionViolations(violations []generated.Violation) []productionViolation {
	out := make([]productionViolation, 0, len(violations))
	for _, violation := range violations {
		out = append(out, productionViolation{
			File:    violation.File,
			Line:    violation.Line,
			Code:    violation.Code,
			Message: violation.Message,
		})
	}
	return out
}

func validateProduction(moduleDir, migrationsDir string) error {
	return validateProductionWithOptions(moduleDir, migrationsDir, false, "strict")
}

func validateProductionWithOptions(moduleDir, migrationsDir string, jsonOutput bool, profile string) error {
	report, err := staticcheck.ValidateModule(moduleDir, migrationsDir)
	if err != nil {
		return err
	}
	report.Violations = filterProductionViolations(report.Violations, profile)
	report.Status = "passed"
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	output := newValidationReport("production", report.ModuleDir, report.Violations)
	output.Profile = profile
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("production validation passed: %s", report.ModuleDir)); err != nil {
		return err
	}
	if len(report.Violations) == 0 {
		return nil
	}
	return fmt.Errorf("production validation failed: %d violation(s)", len(report.Violations))
}

type productionValidationReportData = staticcheck.Report

type productionViolation = staticcheck.Violation

func productionValidationReport(moduleDir, migrationsDir string, profile string) (productionValidationReportData, error) {
	report, err := staticcheck.ValidateModule(moduleDir, migrationsDir)
	if err != nil {
		return productionValidationReportData{}, err
	}
	report.Violations = filterProductionViolations(report.Violations, profile)
	report.Status = "passed"
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	return report, nil
}

func filterProductionViolations(violations []productionViolation, profile string) []productionViolation {
	filtered := basevalidation.FilterViolations(productionViolationsToValidationViolations(violations), profile)
	out := make([]productionViolation, 0, len(filtered))
	for _, violation := range filtered {
		out = append(out, productionViolation{
			File:    violation.File,
			Line:    violation.Line,
			Code:    violation.Code,
			Message: violation.Message,
		})
	}
	return out
}

func violationCounts(groups ...[]productionViolation) map[string]int {
	counts := map[string]int{}
	for _, group := range groups {
		for _, violation := range group {
			counts[violation.Code]++
		}
	}
	return counts
}
