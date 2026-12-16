package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	basevalidation "github.com/irovee/starter-base/validation"
	"gopkg.in/yaml.v3"
)

const (
	moduleOperationsDefaultInventory    = "architecture/base/module_operations_adoption.yaml"
	moduleOperationsStatusConformant    = "conformant"
	moduleOperationsStatusLegacyAdapter = "legacy_adapter"
	moduleOperationsStatusNotApplicable = "not_applicable"
)

type moduleOperationsAdoption struct {
	Version string                          `yaml:"version"`
	Kind    string                          `yaml:"kind"`
	Modules []moduleOperationsAdoptionEntry `yaml:"modules"`
}

type moduleOperationsAdoptionEntry struct {
	Name         string `yaml:"name"`
	Status       string `yaml:"status"`
	Owner        string `yaml:"owner"`
	Reason       string `yaml:"reason"`
	ReviewBy     string `yaml:"review_by"`
	ExitCriteria string `yaml:"exit_criteria"`
}

func validateModuleOperationsWithOptions(moduleDir, inventoryPath string, jsonOutput bool) error {
	report, err := moduleOperationsValidationReport(moduleDir, inventoryPath)
	if err != nil {
		return err
	}
	if err := emitValidationReport(report, jsonOutput, fmt.Sprintf("module operations validation passed: %s", report.ModuleDir)); err != nil {
		return err
	}
	if len(report.Violations) > 0 {
		return fmt.Errorf("module operations validation failed: %d violation(s)", len(report.Violations))
	}
	return nil
}

func moduleOperationsValidationReport(moduleDir, inventoryPath string) (basevalidation.Report, error) {
	return moduleOperationsValidationReportAt(moduleDir, inventoryPath, time.Now().UTC())
}

func moduleOperationsValidationReportAt(moduleDir, inventoryPath string, now time.Time) (basevalidation.Report, error) {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return basevalidation.Report{}, err
	}
	repositoryRoot := repositoryRootForModule(absModuleDir)
	if inventoryPath == "" {
		inventoryPath = filepath.Join(repositoryRoot, moduleOperationsDefaultInventory)
	} else if !filepath.IsAbs(inventoryPath) {
		inventoryPath = filepath.Join(repositoryRoot, inventoryPath)
	}

	modules, err := discoverModuleOperationsProviders(repositoryRoot)
	if err != nil {
		return basevalidation.Report{}, err
	}
	violations := make([]basevalidation.Violation, 0)
	inventoryFile := relativeValidationPath(repositoryRoot, inventoryPath)
	contents, err := os.ReadFile(inventoryPath)
	if err != nil {
		violations = append(violations, basevalidation.Violation{
			File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryInvalid,
			Message: fmt.Sprintf("module operations adoption inventory cannot be read: %v", err),
		})
		return basevalidation.NewReport("module-operations", repositoryRoot, violations), nil
	}

	var inventory moduleOperationsAdoption
	if err := yaml.Unmarshal(contents, &inventory); err != nil {
		violations = append(violations, basevalidation.Violation{
			File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryInvalid,
			Message: fmt.Sprintf("module operations adoption inventory cannot be parsed: %v", err),
		})
		return basevalidation.NewReport("module-operations", repositoryRoot, violations), nil
	}
	if inventory.Version != "v1" || inventory.Kind != "module_operations_adoption" {
		violations = append(violations, basevalidation.Violation{
			File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryInvalid,
			Message: "module operations adoption inventory must use version v1 and kind module_operations_adoption",
		})
	}

	entries := make(map[string]moduleOperationsAdoptionEntry, len(inventory.Modules))
	for _, entry := range inventory.Modules {
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" {
			violations = append(violations, basevalidation.Violation{
				File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryInvalid,
				Message: "module operations adoption entry name is required",
			})
			continue
		}
		if _, exists := entries[entry.Name]; exists {
			violations = append(violations, basevalidation.Violation{
				File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryInvalid,
				Message: fmt.Sprintf("module operations adoption contains duplicate module %q", entry.Name),
			})
			continue
		}
		entries[entry.Name] = entry
	}

	moduleNames := make([]string, 0, len(modules))
	for name := range modules {
		moduleNames = append(moduleNames, name)
	}
	sort.Strings(moduleNames)
	for _, name := range moduleNames {
		provider := modules[name]
		entry, exists := entries[name]
		if !exists {
			violations = append(violations, basevalidation.Violation{
				File: provider.File, Code: basevalidation.CodeModuleOperationsInventoryMissing,
				Message: fmt.Sprintf("module %q is missing from the module operations adoption inventory", name),
			})
			continue
		}
		violations = append(violations, validateModuleOperationsEntry(inventoryFile, entry, provider.HasProvider, now)...)
	}

	entryNames := make([]string, 0, len(entries))
	for name := range entries {
		entryNames = append(entryNames, name)
	}
	sort.Strings(entryNames)
	for _, name := range entryNames {
		if _, exists := modules[name]; !exists {
			violations = append(violations, basevalidation.Violation{
				File: inventoryFile, Code: basevalidation.CodeModuleOperationsInventoryStale,
				Message: fmt.Sprintf("module operations adoption entry %q has no matching modules/%s/module.go", name, name),
			})
		}
	}
	violations = append(violations, validateOperationalTableAdoption(repositoryRoot, now)...)
	violations = append(violations, validateModuleOperationsCronBypass(repositoryRoot, absModuleDir, moduleNames)...)

	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].File != violations[j].File {
			return violations[i].File < violations[j].File
		}
		if violations[i].Line != violations[j].Line {
			return violations[i].Line < violations[j].Line
		}
		if violations[i].Code != violations[j].Code {
			return violations[i].Code < violations[j].Code
		}
		return violations[i].Message < violations[j].Message
	})
	return basevalidation.NewReport("module-operations", repositoryRoot, violations), nil
}

type moduleOperationsProvider struct {
	File        string
	HasProvider bool
}

func discoverModuleOperationsProviders(repositoryRoot string) (map[string]moduleOperationsProvider, error) {
	modulesDir := filepath.Join(repositoryRoot, "modules")
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return nil, err
	}
	providers := make(map[string]moduleOperationsProvider)
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "base" {
			continue
		}
		moduleFile := filepath.Join(modulesDir, entry.Name(), "module.go")
		if _, err := os.Stat(moduleFile); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		hasProvider, err := moduleFileHasOperationsProvider(moduleFile)
		if err != nil {
			return nil, err
		}
		providers[entry.Name()] = moduleOperationsProvider{
			File:        relativeValidationPath(repositoryRoot, moduleFile),
			HasProvider: hasProvider,
		}
	}
	return providers, nil
}

func moduleFileHasOperationsProvider(path string) (bool, error) {
	parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return false, err
	}
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "OperationalDescriptor" || function.Recv == nil || len(function.Recv.List) != 1 {
			continue
		}
		if moduleOperationsReceiver(function.Recv.List[0].Type) {
			return true, nil
		}
	}
	return false, nil
}

func moduleOperationsReceiver(expression ast.Expr) bool {
	switch receiver := expression.(type) {
	case *ast.Ident:
		return receiver.Name == "Module"
	case *ast.StarExpr:
		identifier, ok := receiver.X.(*ast.Ident)
		return ok && identifier.Name == "Module"
	default:
		return false
	}
}

func validateModuleOperationsEntry(file string, entry moduleOperationsAdoptionEntry, hasProvider bool, now time.Time) []basevalidation.Violation {
	violation := func(code, message string) basevalidation.Violation {
		return basevalidation.Violation{File: file, Code: code, Message: fmt.Sprintf("module %q: %s", entry.Name, message)}
	}
	switch strings.TrimSpace(entry.Status) {
	case moduleOperationsStatusConformant:
		if !hasProvider {
			return []basevalidation.Violation{violation(basevalidation.CodeModuleOperationsProviderMissing, "conformant status requires Module.OperationalDescriptor")}
		}
	case moduleOperationsStatusLegacyAdapter:
		violations := make([]basevalidation.Violation, 0)
		if hasProvider {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsProviderUntracked, "provider exists but inventory still declares legacy_adapter"))
		}
		if strings.TrimSpace(entry.Owner) == "" || strings.TrimSpace(entry.Reason) == "" || strings.TrimSpace(entry.ReviewBy) == "" || strings.TrimSpace(entry.ExitCriteria) == "" {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsExceptionInvalid, "legacy_adapter requires owner, reason, review_by, and exit_criteria"))
			return violations
		}
		reviewBy, err := time.Parse("2006-01-02", entry.ReviewBy)
		if err != nil {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsExceptionInvalid, "review_by must use YYYY-MM-DD"))
			return violations
		}
		today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
		if reviewBy.Before(today) {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsExceptionExpired, fmt.Sprintf("legacy_adapter review deadline %s has expired", entry.ReviewBy)))
		}
		return violations
	case moduleOperationsStatusNotApplicable:
		violations := make([]basevalidation.Violation, 0)
		if hasProvider {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsProviderUntracked, "provider exists but inventory declares not_applicable"))
		}
		if strings.TrimSpace(entry.Owner) == "" || strings.TrimSpace(entry.Reason) == "" {
			violations = append(violations, violation(basevalidation.CodeModuleOperationsExceptionInvalid, "not_applicable requires owner and reason"))
		}
		return violations
	default:
		return []basevalidation.Violation{violation(basevalidation.CodeModuleOperationsStatusInvalid, "status must be conformant, legacy_adapter, or not_applicable")}
	}
	return nil
}

func relativeValidationPath(repositoryRoot, path string) string {
	relative, err := filepath.Rel(repositoryRoot, path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.ToSlash(relative)
}

func hasModuleOperationsInventory(repositoryRoot string) bool {
	info, err := os.Stat(filepath.Join(repositoryRoot, moduleOperationsDefaultInventory))
	return err == nil && !info.IsDir()
}

var (
	moduleOperationsJobKeyPattern       = regexp.MustCompile(`Key:\s*"([^"]+)"`)
	moduleOperationsConfigPrefixPattern = regexp.MustCompile(`ConfigPrefix:\s*"([^"]+)"`)
	moduleOperationsSchedulePattern     = regexp.MustCompile(`Schedule:\s*&moduleops\.ScheduleDefinition\{`)
	moduleOperationsVersionSuffix       = regexp.MustCompile(`(?i)[._-]v\d+$`)
)

type moduleOperationsEnvFile struct {
	Env []struct {
		Name string `yaml:"name"`
	} `yaml:"env"`
}

// validateModuleOperationsCronBypass ensures every *_CRON environment key is
// governed by a moduleops scheduled-job declaration. Orphan cron keys indicate
// a scheduler bypassing the Base operations endpoints (inventory/jobs/attempts/
// workers/commands) and the shared Operations console.
func validateModuleOperationsCronBypass(repositoryRoot, absModuleDir string, moduleNames []string) []basevalidation.Violation {
	targets := moduleNames
	if base := filepath.Base(absModuleDir); base != "" && base != "code-kriti-service" && base != "modules" {
		if _, err := os.Stat(filepath.Join(absModuleDir, "module.go")); err == nil {
			targets = []string{base}
		}
	}
	violations := make([]basevalidation.Violation, 0)
	for _, name := range targets {
		violations = append(violations, validateModuleCronBypass(repositoryRoot, name)...)
	}
	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].File != violations[j].File {
			return violations[i].File < violations[j].File
		}
		return violations[i].Message < violations[j].Message
	})
	return violations
}

func validateModuleCronBypass(repositoryRoot, module string) []basevalidation.Violation {
	envPath := filepath.Join(repositoryRoot, "modules", module, "config.env.yaml")
	envContents, err := os.ReadFile(envPath)
	if err != nil {
		return nil
	}
	var envFile moduleOperationsEnvFile
	if err := yaml.Unmarshal(envContents, &envFile); err != nil {
		return nil
	}
	cronKeys := make([]string, 0)
	for _, entry := range envFile.Env {
		name := strings.TrimSpace(entry.Name)
		if !strings.HasSuffix(name, "_CRON") {
			continue
		}
		if strings.HasPrefix(name, "BACKGROUND_WORK_") {
			continue
		}
		cronKeys = append(cronKeys, name)
	}
	if len(cronKeys) == 0 {
		return nil
	}
	modulePath := filepath.Join(repositoryRoot, "modules", module, "module.go")
	moduleContents, err := os.ReadFile(modulePath)
	if err != nil {
		return nil
	}
	prefixes := moduleOperationsScheduledPrefixes(module, string(moduleContents))
	violations := make([]basevalidation.Violation, 0, len(cronKeys))
	for _, key := range cronKeys {
		prefix := strings.TrimSuffix(key, "_CRON")
		if _, ok := prefixes[prefix]; !ok {
			violations = append(violations, basevalidation.Violation{
				File:    relativeValidationPath(repositoryRoot, envPath),
				Code:    basevalidation.CodeModuleOperationsCronBypass,
				Message: fmt.Sprintf("module %q: cron key %q has no matching moduleops scheduled-job declaration (expected one of %s)", module, key, strings.Join(sortedKeys(prefixes), ", ")),
			})
		}
	}
	return violations
}

func moduleOperationsScheduledPrefixes(module, source string) map[string]struct{} {
	prefixes := make(map[string]struct{})
	matches := moduleOperationsJobKeyPattern.FindAllStringSubmatchIndex(source, -1)
	for i, match := range matches {
		key := source[match[2]:match[3]]
		end := len(source)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		window := source[match[1]:end]
		if len(window) > 1200 {
			window = window[:1200]
		}
		if !strings.Contains(window, "Schedule:") {
			continue
		}
		if explicit := moduleOperationsConfigPrefixPattern.FindStringSubmatch(window); len(explicit) == 2 {
			prefixes[strings.TrimSpace(explicit[1])] = struct{}{}
			continue
		}
		prefixes[moduleOperationsCronPrefix(module, key)] = struct{}{}
		stripped := moduleOperationsVersionSuffix.ReplaceAllString(strings.TrimSpace(key), "")
		if stripped != strings.TrimSpace(key) {
			prefixes[moduleOperationsCronPrefix(module, stripped)] = struct{}{}
		}
	}
	return prefixes
}

func moduleOperationsCronPrefix(module, jobKey string) string {
	module = strings.TrimSpace(module)
	jobKey = strings.TrimSpace(jobKey)
	if strings.HasPrefix(jobKey, module+".") {
		jobKey = strings.TrimPrefix(jobKey, module+".")
	}
	normalize := func(value string) string {
		return strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(value))
	}
	return normalize(module) + "_" + normalize(jobKey)
}

func sortedKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return []string{"<no scheduled jobs declared>"}
	}
	return keys
}
