package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/production/boundary"
	"github.com/irovee/starter-base/swaggercontract"
	basevalidation "github.com/irovee/starter-base/validation"
	"gopkg.in/yaml.v3"
)

func validateBoundariesWithOptions(moduleDir string, jsonOutput bool) error {
	violations, err := boundary.ValidateModule(boundary.Options{ModuleDir: moduleDir})
	if err != nil {
		return err
	}
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	output := basevalidation.NewReport("boundaries", absModuleDir, boundaryViolationsToValidationViolations(violations))
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("boundary validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("boundary validation failed: %d violation(s)", len(violations))
}

func validateDocsWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	violations := validateDocs(absModuleDir)
	output := basevalidation.NewReport("docs", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("docs validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("docs validation failed: %d violation(s)", len(violations))
}

func validateDecisionsWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	violations, err := validateDecisions(absModuleDir)
	if err != nil {
		return err
	}
	output := basevalidation.NewReport("decisions", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("decision validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("decision validation failed: %d violation(s)", len(violations))
}

func validateModuleContractWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	violations, err := validateModuleContract(absModuleDir)
	if err != nil {
		return err
	}
	output := basevalidation.NewReport("module-contract", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("module contract validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("module contract validation failed: %d violation(s)", len(violations))
}

func validateResourceSourcesWithOptions(moduleDir string, baselinePath string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	if baselinePath == "" {
		baselinePath = defaultResourceSourceBaseline(absModuleDir)
	}
	violations := validateResourceSources(absModuleDir, baselinePath)
	output := basevalidation.NewReport("resource-sources", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("resource source validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("resource source validation failed: %d violation(s)", len(violations))
}

func validateResourceSources(moduleDir string, baselinePath string) []basevalidation.Violation {
	root := repositoryRootForModule(moduleDir)
	baseline, baselineErr := loadResourceSourceBaseline(root, baselinePath)
	var violations []basevalidation.Violation
	if baselineErr != nil {
		violations = append(violations, basevalidation.Violation{
			File:    filepath.ToSlash(baselinePath),
			Code:    basevalidation.CodeResourceSourceBaselineInvalid,
			Message: baselineErr.Error(),
		})
		return violations
	}
	foundLegacy := map[string]struct{}{}
	_ = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipDecisionDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(moduleDir, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, "internal/domain/") {
			return nil
		}
		switch d.Name() {
		case "resource_definition.gen.go":
			violations = append(violations, basevalidation.Violation{
				File:    rel,
				Code:    basevalidation.CodeGeneratedArtifactOwnership,
				Message: "resource_definition.go is the authored CRUD source of truth; remove legacy resource_definition.gen.go and regenerate projections",
			})
			return nil
		case "generate.go":
			violations = append(violations, basevalidation.Violation{
				File:    rel,
				Code:    basevalidation.CodeGeneratedArtifactOwnership,
				Message: "legacy internal/domain generate.go shims are not allowed once a module is on resource_definition.go; remove the shim and regenerate projections",
			})
			return nil
		case "entity.go":
		default:
			return nil
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), "resource_definition.go")); err == nil {
			return nil
		}
		repoRel := rel
		if rootRel, err := filepath.Rel(root, path); err == nil {
			repoRel = filepath.ToSlash(rootRel)
		}
		foundLegacy[repoRel] = struct{}{}
		if baseline.allowed(repoRel) {
			return nil
		}
		violations = append(violations, basevalidation.Violation{
			File:    rel,
			Code:    basevalidation.CodeResourceSourceMissingDefinition,
			Message: "normal CRUD resources must be authored from resource_definition.go; convert this entity-first resource and regenerate CRUD artifacts",
		})
		return nil
	})
	for _, stale := range baseline.staleForModule(moduleDir, root, foundLegacy) {
		violations = append(violations, basevalidation.Violation{
			File:    stale,
			Code:    basevalidation.CodeResourceSourceBaselineStale,
			Message: "legacy resource source baseline entry no longer exists or has been converted; remove it from the baseline",
		})
	}
	return violations
}

type resourceSourceBaselineFile struct {
	Version string   `yaml:"version"`
	Kind    string   `yaml:"kind"`
	Entries []string `yaml:"entries"`
}

type resourceSourceBaseline struct {
	entries map[string]struct{}
}

func loadResourceSourceBaseline(root string, baselinePath string) (resourceSourceBaseline, error) {
	baseline := resourceSourceBaseline{entries: map[string]struct{}{}}
	if strings.TrimSpace(baselinePath) == "" {
		return baseline, nil
	}
	path := baselinePath
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, baselinePath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return baseline, fmt.Errorf("read resource source baseline: %w", err)
	}
	var file resourceSourceBaselineFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return baseline, fmt.Errorf("parse resource source baseline: %w", err)
	}
	if file.Kind != "legacy_resource_source_baseline" {
		return baseline, fmt.Errorf("resource source baseline kind must be legacy_resource_source_baseline")
	}
	for _, entry := range file.Entries {
		entry = filepath.ToSlash(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		baseline.entries[entry] = struct{}{}
	}
	return baseline, nil
}

func (b resourceSourceBaseline) allowed(repoRel string) bool {
	_, ok := b.entries[filepath.ToSlash(repoRel)]
	return ok
}

func (b resourceSourceBaseline) staleForModule(moduleDir string, root string, found map[string]struct{}) []string {
	if len(b.entries) == 0 {
		return nil
	}
	moduleRel := "."
	if rel, err := filepath.Rel(root, moduleDir); err == nil {
		moduleRel = filepath.ToSlash(rel)
	}
	var stale []string
	for entry := range b.entries {
		if moduleRel == "." && strings.HasPrefix(entry, "modules/") {
			continue
		}
		if moduleRel != "." && !strings.HasPrefix(entry, moduleRel+"/") {
			continue
		}
		if _, ok := found[entry]; ok {
			continue
		}
		stale = append(stale, entry)
	}
	sort.Strings(stale)
	return stale
}

func validateOpenAPIWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	resources, err := discoverResourceDefinitions(absModuleDir)
	if err != nil {
		return err
	}
	resources, err = filterExposedResources(absModuleDir, resources)
	if err != nil {
		return err
	}
	violations, err := validateOpenAPIArtifacts(absModuleDir, resources)
	if err != nil {
		return err
	}
	output := basevalidation.NewReport("openapi", absModuleDir, swaggerViolationsToValidationViolations(violations))
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("openapi validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("openapi validation failed: %d violation(s)", len(violations))
}

func validateMigrationMetadataWithOptions(moduleDir, migrationsDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(defaultModuleDir(moduleDir))
	if err != nil {
		return err
	}
	if migrationsDir == "" {
		migrationsDir = "migrations"
	}
	resources, err := discoverResourceDefinitions(absModuleDir)
	if err != nil {
		return err
	}
	migrationDir := filepath.Join(absModuleDir, migrationsDir)
	errs, err := migration.ValidateMetadataDir(migrationDir, resources)
	if err != nil {
		if os.IsNotExist(err) {
			errs = nil
		} else {
			return err
		}
	}
	violations := migrationMetadataErrorsToValidationViolations(errs)
	output := basevalidation.NewReport("migration-metadata", absModuleDir, violations)
	if err := emitValidationReport(output, jsonOutput, fmt.Sprintf("migration metadata validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("migration metadata validation failed: %d violation(s)", len(violations))
}

func validateDocs(moduleDir string) []basevalidation.Violation {
	if !moduleDirHasBaseDocs(moduleDir) {
		return nil
	}
	required := []string{
		"docs/base/README.md",
		"docs/base/ARCHITECTURE.md",
		"docs/base/CONTRACTS.md",
		"docs/base/AI_GUIDE.md",
		"docs/base/EXTENSION_RULES.md",
		"docs/base/PRODUCTION_CHECKLIST.md",
		"docs/base/DECISIONS.md",
	}
	var violations []basevalidation.Violation
	docs := map[string]string{}
	for _, rel := range required {
		path := filepath.Join(moduleDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			violations = append(violations, basevalidation.Violation{
				File:    rel,
				Code:    basevalidation.CodeDocsMissing,
				Message: "required production documentation is missing",
			})
			continue
		}
		docs[rel] = string(data)
	}
	errorCodesDoc := docs["docs/base/CONTRACTS.md"]
	for _, def := range baseerrors.Registry() {
		if !strings.Contains(errorCodesDoc, "`"+def.Code+"`") {
			violations = append(violations, basevalidation.Violation{
				File:    "docs/base/CONTRACTS.md",
				Code:    basevalidation.CodeDocsMissing,
				Message: "base error code is missing from documentation: " + def.Code,
			})
		}
	}
	joinedDocs := strings.Join([]string{
		docs["docs/base/PRODUCTION_CHECKLIST.md"],
		docs["docs/base/CONTRACTS.md"],
		docs["docs/base/DECISIONS.md"],
	}, "\n")
	for _, def := range basevalidation.Registry() {
		if !strings.Contains(joinedDocs, def.Code) {
			violations = append(violations, basevalidation.Violation{
				File:    "docs/base/CONTRACTS.md",
				Code:    basevalidation.CodeDocsMissing,
				Message: "validation code is missing from production documentation: " + def.Code,
			})
		}
	}
	return violations
}

func moduleDirHasBaseDocs(moduleDir string) bool {
	if info, err := os.Stat(filepath.Join(moduleDir, "docs", "base")); err == nil && info.IsDir() {
		return true
	}
	info, err := os.Stat(filepath.Join(moduleDir, "modules", "base"))
	return err == nil && info.IsDir()
}

func validateDecisions(moduleDir string) ([]basevalidation.Violation, error) {
	if isBaseFrameworkModule(moduleDir) {
		return nil, nil
	}
	moduleName, identityViolation := decisionModuleName(moduleDir)
	if identityViolation != nil {
		return []basevalidation.Violation{*identityViolation}, nil
	}
	customFiles, err := discoverCustomRuntimeFiles(moduleDir)
	if err != nil {
		return nil, err
	}
	runtimeFileCount, err := discoverRuntimeGoFileCount(moduleDir)
	if err != nil {
		return nil, err
	}
	markers, err := discoverDecisionMarkers(moduleDir)
	if err != nil {
		return nil, err
	}
	if len(customFiles) == 0 && len(markers) == 0 {
		return nil, nil
	}
	decisionDir := filepath.Join(repositoryRootForModule(moduleDir), "decisions", moduleName)
	files, err := os.ReadDir(decisionDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []basevalidation.Violation{{
				File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
				Code:    basevalidation.CodeDecisionMissing,
				Message: fmt.Sprintf("custom runtime files or transitional markers require an accepted ADR under decisions/%s; examples: %s", moduleName, strings.Join(firstN(append([]string{}, customFiles...), 5), ", ")),
			}}, nil
		}
		return nil, err
	}
	var acceptedText string
	acceptedDecisionTexts := make([]string, 0, len(files))
	acceptedDecisionFiles := make([]string, 0, len(files))
	decisionNamePattern := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-why-custom-code\.md$`)
	hasNamedDecision := false
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".md") {
			continue
		}
		if decisionNamePattern.MatchString(file.Name()) {
			hasNamedDecision = true
		}
		data, err := os.ReadFile(filepath.Join(decisionDir, file.Name()))
		if err != nil {
			return nil, err
		}
		text := string(data)
		if strings.Contains(text, "Status: accepted") &&
			strings.Contains(text, "## Context") &&
			strings.Contains(text, "## Decision") &&
			strings.Contains(text, "## Consequences") &&
			strings.Contains(text, "## Custom Runtime Scope") &&
			strings.Contains(text, "## Exit Criteria") {
			acceptedText += "\n" + text
			acceptedDecisionTexts = append(acceptedDecisionTexts, text)
			acceptedDecisionFiles = append(acceptedDecisionFiles, file.Name())
		}
	}
	if len(acceptedDecisionFiles) == 0 {
		return []basevalidation.Violation{{
			File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
			Code:    basevalidation.CodeDecisionMissing,
			Message: "accepted ADR not found in expected markdown format",
		}}, nil
	}
	if !hasNamedDecision {
		return []basevalidation.Violation{{
			File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
			Code:    basevalidation.CodeDecisionMissing,
			Message: fmt.Sprintf("custom runtime ADR filename must be <date>-why-custom-code.md (for example 2026-06-17-why-custom-code.md); found: %s", strings.Join(acceptedDecisionFiles, ", ")),
		}}, nil
	}
	if acceptedText != "" {
		if vague := vagueDecisionScopePhrases(acceptedText); len(vague) > 0 {
			return []basevalidation.Violation{{
				File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
				Code:    basevalidation.CodeDecisionMissing,
				Message: fmt.Sprintf("custom runtime ADR scope must name concrete files, directories, or glob patterns; remove vague scope phrase(s): %s", strings.Join(vague, ", ")),
			}}, nil
		}
		scopePatterns := make([]string, 0)
		for _, decisionText := range acceptedDecisionTexts {
			scopeSection := markdownSection(decisionText, "Custom Runtime Scope")
			scopePatterns = append(scopePatterns, decisionScopePatterns(scopeSection)...)
		}
		staleCheckedPatterns := make([]string, 0, len(scopePatterns))
		for _, pattern := range scopePatterns {
			if !isBaseOwnedDecisionScopePattern(pattern) {
				staleCheckedPatterns = append(staleCheckedPatterns, pattern)
			}
		}
		if stale := staleDecisionScopePatterns(staleCheckedPatterns, customFiles); len(stale) > 0 {
			return []basevalidation.Violation{{
				File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
				Code:    basevalidation.CodeDecisionMissing,
				Message: fmt.Sprintf("custom runtime ADR scope contains stale path(s) that no longer map to current authored runtime files: %s", strings.Join(firstN(stale, 5), ", ")),
			}}, nil
		}
		if missing := customFilesOutsideDecisionScope(customFiles, scopePatterns); len(missing) > 0 {
			return []basevalidation.Violation{{
				File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
				Code:    basevalidation.CodeDecisionMissing,
				Message: fmt.Sprintf("custom runtime ADR scope does not cover authored runtime file(s): %s", strings.Join(firstN(missing, 5), ", ")),
			}}, nil
		}
		if customRuntimeOverBudget(len(customFiles), runtimeFileCount) && !strings.Contains(acceptedText, "## Deviation Budget") {
			return []basevalidation.Violation{{
				File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
				Code:    basevalidation.CodeDecisionMissing,
				Message: fmt.Sprintf("custom runtime ADR must include ## Deviation Budget because %d of %d runtime Go files are custom-owned; target is 10%% custom / 90%% generated or base-reused", len(customFiles), runtimeFileCount),
			}}, nil
		}
		if customRuntimeOverBudget(len(customFiles), runtimeFileCount) {
			budget := markdownSection(acceptedText, "Deviation Budget")
			if !validDeviationBudgetSection(budget) {
				return []basevalidation.Violation{{
					File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
					Code:    basevalidation.CodeDecisionMissing,
					Message: "custom runtime ADR Deviation Budget must record the 10% custom / 90% generated-or-base-reused target and the current custom runtime state",
				}}, nil
			}
		}
		missingMarkers := missingDecisionMarkers(markers, acceptedText)
		if len(missingMarkers) == 0 {
			return nil, nil
		}
		return []basevalidation.Violation{{
			File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
			Code:    basevalidation.CodeDecisionMissing,
			Message: fmt.Sprintf("transitional base contract markers must be named in an accepted ADR: %s", strings.Join(missingMarkers, ", ")),
		}}, nil
	}
	return []basevalidation.Violation{{
		File:    filepath.ToSlash(filepath.Join("decisions", moduleName)),
		Code:    basevalidation.CodeDecisionMissing,
		Message: fmt.Sprintf("custom runtime files require at least one accepted ADR with Context, Decision, Consequences, Custom Runtime Scope, and Exit Criteria sections; examples: %s", strings.Join(firstN(customFiles, 5), ", ")),
	}}, nil
}

func isBaseOwnedDecisionScopePattern(pattern string) bool {
	clean := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(pattern)), "/")
	return clean == "cmd/permission-manifest" || clean == "cmd/permission-manifest/main.go"
}

func isBaseFrameworkModule(moduleDir string) bool {
	modulePath, err := readModulePath(moduleDir)
	return err == nil && modulePath == "github.com/irovee/starter-base"
}

func vagueDecisionScopePhrases(text string) []string {
	phrases := []string{
		"Existing authored runtime files in this module",
		"all authored runtime files",
		"all custom runtime files",
		"entire module",
	}
	var found []string
	lowerText := strings.ToLower(text)
	for _, phrase := range phrases {
		if strings.Contains(lowerText, strings.ToLower(phrase)) {
			found = append(found, phrase)
		}
	}
	return found
}

func decisionScopePatterns(text string) []string {
	re := regexp.MustCompile("`([^`]+)`")
	matches := re.FindAllStringSubmatch(text, -1)
	seen := map[string]struct{}{}
	var out []string
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		pattern := filepath.ToSlash(strings.TrimSpace(match[1]))
		pattern = strings.Trim(pattern, ".")
		pattern = strings.Trim(pattern, "/")
		if pattern == "" || strings.Contains(pattern, " ") {
			continue
		}
		if !decisionScopePatternLooksLikePath(pattern) {
			continue
		}
		if _, ok := seen[pattern]; ok {
			continue
		}
		seen[pattern] = struct{}{}
		out = append(out, pattern)
	}
	return out
}

func decisionScopePatternLooksLikePath(pattern string) bool {
	return strings.Contains(pattern, "/") ||
		strings.HasSuffix(pattern, ".go") ||
		strings.HasSuffix(pattern, ".sql")
}

func customFilesOutsideDecisionScope(files []string, patterns []string) []string {
	if len(files) == 0 {
		return nil
	}
	var missing []string
	for _, file := range files {
		if decisionScopeCoversFile(patterns, file) {
			continue
		}
		missing = append(missing, file)
	}
	return missing
}

func staleDecisionScopePatterns(patterns []string, files []string) []string {
	if len(patterns) == 0 {
		return nil
	}
	var stale []string
	for _, pattern := range patterns {
		if !decisionScopeCoversAnyFile([]string{pattern}, files) {
			stale = append(stale, pattern)
		}
	}
	return stale
}

func decisionScopeCoversAnyFile(patterns []string, files []string) bool {
	for _, file := range files {
		if decisionScopeCoversFile(patterns, file) {
			return true
		}
	}
	return false
}

func decisionScopeCoversFile(patterns []string, file string) bool {
	file = filepath.ToSlash(file)
	for _, pattern := range patterns {
		if decisionScopePatternCoversFile(pattern, file) {
			return true
		}
	}
	return false
}

func decisionScopePatternCoversFile(pattern string, file string) bool {
	pattern = filepath.ToSlash(strings.Trim(pattern, "/"))
	file = filepath.ToSlash(file)
	if pattern == file {
		return true
	}
	if strings.Contains(pattern, "*") {
		if ok, _ := path.Match(pattern, file); ok {
			return true
		}
		if ok, _ := path.Match(pattern, path.Dir(file)); ok {
			return true
		}
		if ok, _ := path.Match(strings.TrimSuffix(pattern, "/")+"/*", file); ok {
			return true
		}
		return false
	}
	return strings.HasPrefix(file, strings.TrimSuffix(pattern, "/")+"/")
}

func markdownSection(text string, heading string) string {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(heading) == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	target := "## " + strings.TrimSpace(heading)
	var section []string
	inSection := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			if trimmed == target {
				inSection = true
				section = append(section, line)
				continue
			}
			if inSection {
				break
			}
		}
		if inSection {
			section = append(section, line)
		}
	}
	return strings.Join(section, "\n")
}

func validDeviationBudgetSection(text string) bool {
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "target:") {
		return false
	}
	if !strings.Contains(lower, "10%") || !strings.Contains(lower, "90%") {
		return false
	}
	if !strings.Contains(lower, "current status:") && !strings.Contains(lower, "current custom runtime files:") {
		return false
	}
	return true
}

var decisionBackedMarkers = []string{
	"base:allow-missing-http-contract",
}

func discoverDecisionMarkers(moduleDir string) ([]string, error) {
	seen := map[string]struct{}{}
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipDecisionDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gen.go") || strings.HasSuffix(name, "_gen.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		for _, marker := range decisionBackedMarkers {
			if strings.Contains(text, marker) {
				seen[marker] = struct{}{}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for _, marker := range decisionBackedMarkers {
		if _, ok := seen[marker]; ok {
			out = append(out, marker)
		}
	}
	return out, nil
}

func missingDecisionMarkers(markers []string, acceptedText string) []string {
	var missing []string
	for _, marker := range markers {
		if !strings.Contains(acceptedText, marker) {
			missing = append(missing, marker)
		}
	}
	return missing
}

func validateModuleContract(moduleDir string) ([]basevalidation.Violation, error) {
	if !requiresModuleContract(moduleDir) {
		return nil, nil
	}
	sources, err := readGoSources(moduleDir)
	if err != nil {
		return nil, err
	}
	if hostedModuleRuntime(sources) {
		return validateHostedModuleContract(moduleDir, sources)
	}
	var violations []basevalidation.Violation
	joined := strings.Join(sourceTexts(sources, false), "\n")
	tests := strings.Join(sourceTexts(sources, true), "\n")
	moduleContractTests := moduleContractTestSourceText(sources)
	required := []struct {
		name    string
		pattern string
	}{
		{name: "type Module", pattern: `(?m)type\s+Module\s+struct\b`},
		{name: "base.Module compile-time assertion", pattern: `(?m)var\s+_\s+base\.Module\s*=\s*Module\s*\{\s*\}`},
		{name: "Name method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Name\s*\(\s*\)\s*string`},
		{name: "Resources method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Resources\s*\(\s*\)\s*\[\]\s*(?:metadata|basemetadata)\.ResourceDefinition`},
		{name: "Register method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Register\s*\(\s*app\s+\*base\.App\s*\)\s*error`},
		{name: "Migrations method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Migrations\s*\(\s*\)\s*fs\.FS`},
	}
	for _, requirement := range required {
		if !regexp.MustCompile(requirement.pattern).MatchString(joined) {
			violations = append(violations, basevalidation.Violation{
				File:    "module.go",
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module must expose base.Module contract: missing " + requirement.name,
			})
		}
	}
	if moduleHasAuthoredResourceDefinitions(sources) && !moduleResourcesReturnsGeneratedRegistry(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "Module.Resources must return the generated resource registry when resource_definition.go files exist",
		})
	}
	usesStandardModuleContracts := strings.Contains(moduleContractTests, "basecontract.TestStandardModuleContracts") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardResourceModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestGeneratedResourceModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(moduleContractTests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(")
	if !usesStandardModuleContracts {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must call basecontract.TestStandardModuleContracts or a standard basecontract.TestStandard*ModuleContracts helper",
		})
	}
	if moduleHasSwaggerDocs(moduleDir) &&
		!strings.Contains(moduleContractTests, "SwaggerArtifact:") &&
		!strings.Contains(moduleContractTests, "basecontract.WithSwaggerArtifact(") &&
		!strings.Contains(moduleContractTests, "basecontract.WithGeneratedModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedResourceModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass SwaggerArtifact when the module ships generated Swagger docs",
		})
	}
	if moduleHasZeroArgRouterConstructor(sources) &&
		!strings.Contains(moduleContractTests, "HTTPHandler:") &&
		!strings.Contains(moduleContractTests, "basecontract.WithHTTPHandler(") &&
		!strings.Contains(moduleContractTests, "basecontract.WithRegisteredHTTPHandler(") &&
		!strings.Contains(moduleContractTests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass HTTPHandler when internal/api/httpapi.NewRouter is constructible without module dependencies",
		})
	}
	if moduleContractConstructsDependencyAwareRouter(moduleContractTests) &&
		!moduleHasZeroArgRouterConstructor(sources) &&
		!moduleRequiresRegisteredHTTPContractCoverage(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must not construct dependency-aware internal/api/httpapi.NewRouter; omit HTTPHandler and let basecontract.TestStandardModuleContracts fall back to base-owned app HTTP coverage unless Module.Register publishes zero-dependency HTTP",
		})
	}
	if moduleRequiresRegisteredHTTPContractCoverage(sources) && !moduleContractExercisesRegisteredHTTPHandler(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must exercise zero-dependency Module.Register HTTP coverage through basecontract.RegisteredHTTPHandler or app.HTTPHandler()",
		})
	}
	if moduleContractDuplicatesRegisteredHTTPHandlerHelper(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.RegisteredHTTPHandler(...) instead of duplicating the registered app HTTP helper locally",
		})
	}
	if moduleHasZeroArgRouterConstructor(sources) && !modulePublishesZeroDependencyHTTPRuntime(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules with zero-dependency internal/api/httpapi.NewRouter must publish that HTTP surface through Module.Register via App.RegisterHTTPHandler, App.RegisterRouteSet, or App.RegisterRouteRuntime",
		})
	}
	if moduleHasZeroDependencyTypedRoutes(sources) && !modulePublishesRouteRuntime(sources) &&
		(modulePublishesDirectHTTPHandler(sources) || modulePublishesRouteSets(sources)) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules with zero-dependency typed Routes() must publish runtime through App.RegisterRouteRuntime",
		})
	}
	violations = append(violations, httpBootstrapContractViolations(sources)...)
	violations = append(violations, httpHealthContractViolations(sources)...)
	violations = append(violations, routeMetadataContractViolations(sources, moduleContractTests)...)
	violations = append(violations, rootModuleSurfaceContractViolations(sources)...)
	violations = append(violations, moduleRootImportContractViolations(sources)...)
	violations = append(violations, moduleRegisterSurfaceContractViolations(sources)...)
	violations = append(violations, bootstrapRuntimeContractViolations(sources)...)
	violations = append(violations, serverEntrypointContractViolations(moduleDir, sources)...)
	violations = append(violations, moduleRepositoryValidatorContractViolations(moduleDir, tests)...)
	violations = append(violations, generatedModuleContractViolations(moduleDir)...)
	violations = append(violations, authoredCRUDArtifactViolations(moduleDir)...)
	violations = append(violations, goldenModuleContractViolations(moduleDir, sources, tests)...)
	swaggerViolations, err := moduleSwaggerContractViolations(moduleDir)
	if err != nil {
		return nil, err
	}
	violations = append(violations, swaggerViolationsToValidationViolations(swaggerViolations)...)
	return violations, nil
}

func hostedModuleRuntime(sources []goSourceFile) bool {
	var server, bootstrap bool
	for _, source := range sources {
		if source.Test {
			continue
		}
		switch filepath.ToSlash(source.Rel) {
		case "cmd/server/main.go":
			server = strings.Contains(source.Text, "base.RunHostedRuntime(")
		case "internal/bootstrap/app.go":
			bootstrap = strings.Contains(source.Text, "basedb.NewHostedPostgresRuntime(")
		}
	}
	return server && bootstrap
}

func validateHostedModuleContract(moduleDir string, sources []goSourceFile) ([]basevalidation.Violation, error) {
	logicalModules := hostedLogicalModuleSources(sources)
	var violations []basevalidation.Violation
	if len(logicalModules) < 2 {
		violations = append(violations, basevalidation.Violation{
			File:    "cmd/server/main.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "hosted module runtime must contain at least two logical base.Module packages",
		})
	}
	for name, moduleSources := range logicalModules {
		violations = append(violations, hostedLogicalModuleContractViolations(name, moduleSources)...)
	}
	violations = append(violations, httpBootstrapContractViolations(sources)...)
	violations = append(violations, httpHealthContractViolations(sources)...)
	violations = append(violations, generatedModuleContractViolations(moduleDir)...)
	violations = append(violations, authoredCRUDArtifactViolations(moduleDir)...)
	swaggerViolations, err := moduleSwaggerContractViolations(moduleDir)
	if err != nil {
		return nil, err
	}
	violations = append(violations, swaggerViolationsToValidationViolations(swaggerViolations)...)
	return violations, nil
}

func hostedLogicalModuleSources(sources []goSourceFile) map[string][]goSourceFile {
	moduleDirs := map[string]struct{}{}
	for _, source := range sources {
		parts := strings.Split(filepath.ToSlash(source.Rel), "/")
		if source.Test || len(parts) != 2 || parts[1] != "module.go" || !regexp.MustCompile(`(?m)type\s+Module\s+struct\b`).MatchString(source.Text) {
			continue
		}
		moduleDirs[parts[0]] = struct{}{}
	}
	out := make(map[string][]goSourceFile, len(moduleDirs))
	for dir := range moduleDirs {
		prefix := dir + "/"
		for _, source := range sources {
			if !strings.HasPrefix(filepath.ToSlash(source.Rel), prefix) {
				continue
			}
			copy := source
			copy.Rel = strings.TrimPrefix(filepath.ToSlash(source.Rel), prefix)
			out[dir] = append(out[dir], copy)
		}
	}
	return out
}

func hostedLogicalModuleContractViolations(name string, sources []goSourceFile) []basevalidation.Violation {
	joined := strings.Join(sourceTexts(sources, false), "\n")
	tests := moduleContractTestSourceText(sources)
	required := []struct {
		name    string
		pattern string
	}{
		{name: "type Module", pattern: `(?m)type\s+Module\s+struct\b`},
		{name: "base.Module compile-time assertion", pattern: `(?m)var\s+_\s+base\.Module\s*=\s*Module\s*\{\s*\}`},
		{name: "Name method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Name\s*\(\s*\)\s*string`},
		{name: "Resources method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Resources\s*\(\s*\)\s*\[\]\s*(?:metadata|basemetadata)\.ResourceDefinition`},
		{name: "Register method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Register\s*\(\s*app\s+\*base\.App\s*\)\s*error`},
		{name: "Migrations method", pattern: `(?m)func\s*\(\s*Module\s*\)\s*Migrations\s*\(\s*\)\s*fs\.FS`},
	}
	var violations []basevalidation.Violation
	for _, requirement := range required {
		if regexp.MustCompile(requirement.pattern).MatchString(joined) {
			continue
		}
		violations = append(violations, basevalidation.Violation{
			File:    filepath.ToSlash(filepath.Join(name, "module.go")),
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "hosted logical module must expose base.Module contract: missing " + requirement.name,
		})
	}
	if !strings.Contains(tests, "basecontract.TestStandardModuleContracts") {
		violations = append(violations, basevalidation.Violation{
			File:    filepath.ToSlash(filepath.Join(name, "module_contract_test.go")),
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "hosted logical module contract test must call basecontract.TestStandardModuleContracts",
		})
	}
	return violations
}

func moduleContractTestSourceText(sources []goSourceFile) string {
	for _, source := range sources {
		if source.Rel == "module_contract_test.go" && source.Test {
			return source.Text
		}
	}
	return ""
}

func moduleHasZeroArgRouterConstructor(sources []goSourceFile) bool {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?m)func\s+NewRouter\s*\(\s*\)\s*http\.Handler\s*\{`),
		regexp.MustCompile(`(?m)func\s+NewRouter\s*\(\s*\)\s*\(\s*http\.Handler\s*,\s*error\s*\)\s*\{`),
		regexp.MustCompile(`(?m)func\s+NewRouter\s*\(\s*\)\s*\*gin\.Engine\s*\{`),
		regexp.MustCompile(`(?m)func\s+NewRouter\s*\(\s*\)\s*\(\s*\*gin\.Engine\s*,\s*error\s*\)\s*\{`),
	}
	for _, source := range sources {
		if source.Test || source.Rel != "internal/api/httpapi/router.go" {
			continue
		}
		for _, pattern := range patterns {
			if pattern.MatchString(source.Text) {
				return true
			}
		}
	}
	return false
}

func moduleContractImportsHTTPAPI(tests string) bool {
	return regexp.MustCompile(`(?m)"[^"\n]*/internal/api/httpapi"`).MatchString(tests)
}

func moduleRepositoryValidatorContractViolations(moduleDir string, tests string) []basevalidation.Violation {
	health, err := collectProductionGradeHealth(moduleDir)
	if err != nil || health.RepositorySpecs == 0 {
		return nil
	}
	if !strings.Contains(tests, "RepositoryValidators:") &&
		!strings.Contains(tests, "basecontract.WithRepositoryValidators(") &&
		!strings.Contains(tests, "basecontract.WithGeneratedModuleContracts(") &&
		!strings.Contains(tests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedResourceModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") {
		return []basevalidation.Violation{{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass RepositoryValidators through basecontract.TestStandardModuleContracts when generated repository specs exist",
		}}
	}
	if strings.Contains(tests, "/internal/domain/resources") && !strings.Contains(tests, "resources.RepositoryValidators()") {
		return []basevalidation.Violation{{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use generated resources.RepositoryValidators() when the module exposes the generated internal/domain/resources registry",
		}}
	}
	return nil
}

func modulePublishesZeroDependencyHTTPRuntime(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if strings.Contains(source.Text, "RegisterHTTPHandler(") ||
			strings.Contains(source.Text, "RegisterRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterRouteSet(") ||
			strings.Contains(source.Text, "RegisterRouteRuntime(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntime(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(") {
			return true
		}
	}
	return false
}

func modulePublishesDirectHTTPHandler(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel == "module.go" && !source.Test && strings.Contains(source.Text, "RegisterHTTPHandler(") {
			return true
		}
	}
	return false
}

func modulePublishesRouteRuntime(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel == "module.go" && !source.Test &&
			(strings.Contains(source.Text, "RegisterRouteRuntime(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntime(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwagger(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(")) {
			return true
		}
	}
	return false
}

func moduleRequiresRegisteredHTTPContractCoverage(sources []goSourceFile) bool {
	if modulePublishesDirectHTTPHandler(sources) {
		return true
	}
	return modulePublishesRouteRuntime(sources) && moduleHasZeroDependencyTypedRoutes(sources)
}

func moduleContractExercisesRegisteredHTTPHandler(tests string) bool {
	return strings.Contains(tests, "basecontract.RegisteredHTTPHandler(") ||
		strings.Contains(tests, "basecontract.WithRegisteredHTTPHandler(") ||
		strings.Contains(tests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "app.HTTPHandler()")
}

func moduleContractDuplicatesRegisteredHTTPHandlerHelper(tests string) bool {
	return regexp.MustCompile(`func\s+\w+\s*\([^)]*\)\s*http\.Handler\s*\{[\s\S]*?base\.NewApp\([\s\S]*?app\.Register\(Module\{\}\)[\s\S]*?return\s+app\.HTTPHandler\(\)`).MatchString(tests)
}

func moduleContractConstructsDependencyAwareRouter(tests string) bool {
	if !strings.Contains(tests, "HTTPHandler:") && !strings.Contains(tests, "basecontract.WithHTTPHandler(") && !strings.Contains(tests, "basecontract.WithRegisteredHTTPHandler(") && !strings.Contains(tests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") {
		return false
	}
	return strings.Contains(tests, "NewRouter(")
}

func moduleHasTypedRoutes(sources []goSourceFile) bool {
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if source.Test || !strings.HasPrefix(rel, "internal/api/httpapi/") {
			continue
		}
		if regexp.MustCompile(`(?m)func\s+Routes\s*\(\s*\)\s*\[\]`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func moduleHasZeroDependencyTypedRoutes(sources []goSourceFile) bool {
	directPattern := regexp.MustCompile(`(?m)func\s+Routes\s*\(\s*\)\s*\[\]\s*httpx\.RouteDef\[\s*struct\{\}\s*\]`)
	aliasPattern := regexp.MustCompile(`(?m)type\s+\w+\s*=\s*httpx\.RouteDef\[\s*struct\{\}\s*\]`)
	routesViaAliasPattern := regexp.MustCompile(`(?m)func\s+Routes\s*\(\s*\)\s*\[\]\s*\w+`)
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if source.Test || !strings.HasPrefix(rel, "internal/api/httpapi/") {
			continue
		}
		if directPattern.MatchString(source.Text) {
			return true
		}
		if aliasPattern.MatchString(source.Text) && routesViaAliasPattern.MatchString(source.Text) {
			return true
		}
	}
	return false
}

func moduleHasSwaggerDocs(moduleDir string) bool {
	if strings.TrimSpace(moduleDir) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(moduleDir, "docs"))
	return err == nil && info.IsDir()
}

func rootModuleSurfaceContractViolations(sources []goSourceFile) []basevalidation.Violation {
	var violations []basevalidation.Violation
	for _, source := range sources {
		if source.Test || strings.Contains(source.Rel, "/") {
			continue
		}
		switch source.Rel {
		case "module.go", "doc.go":
			continue
		default:
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module root package must expose only the Module entry point; move hooks, custom endpoints, and business code under internal/",
			})
		}
	}
	return violations
}

func moduleRootImportContractViolations(sources []goSourceFile) []basevalidation.Violation {
	for _, source := range sources {
		if source.Test || source.Rel != "module.go" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, parser.ImportsOnly)
		if err != nil {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module root package imports could not be parsed",
			}}
		}
		var violations []basevalidation.Violation
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if allowedModuleRootImport(path) {
				continue
			}
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module root package imports must stay limited to base, resource registries, hook packages, and route metadata; move runtime wiring out of module.go: " + path,
			})
		}
		return violations
	}
	return nil
}

func moduleRegisterSurfaceContractViolations(sources []goSourceFile) []basevalidation.Violation {
	for _, source := range sources {
		if source.Test || source.Rel != "module.go" {
			continue
		}
		if regexp.MustCompile(`RegisterRouteRuntime\([^,]+,\s*base\.RouteRuntimeConfig\s*\{[\s\S]*?EnableSecurity:\s*true[\s\S]*?AccessLogs:\s*true[\s\S]*?Health:\s*true[\s\S]*?Readiness:\s*map\[string\]base\.HealthCheck\s*\{[\s\S]*?\}[\s\S]*?\},\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			if regexp.MustCompile(`RegisterSwaggerRouteMetadata\(\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
				return []basevalidation.Violation{{
					File:    source.Rel,
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard zero-dependency typed-plus-swagger route runtime publication must use app.RegisterStandardRouteRuntimeWithSwagger(...)",
				}}
			}
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed route runtime publication must use app.RegisterStandardRouteRuntime(...)",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness\(\s*[^,]+,\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(\s*"docs"\s*\)\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed-plus-swagger route runtime publication on the default docs path must use app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...)",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithDefaultReadiness\(\s*"[^"]+"\s*,\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed route runtime publication without custom runtime naming must use app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(httpapi.Routes())",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(\s*"[^"]+"\s*,\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed-plus-swagger route runtime publication on the default docs path without custom runtime naming must use app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes)",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwagger\([^,]+,\s*[^,]+,\s*func\s*\(\s*context\.Context\s*\)\s*error\s*\{\s*return\s+nil\s*\},\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed-plus-swagger route runtime publication without module-specific readiness must use app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(...)",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntime\([^,]+,\s*[^,]+,\s*func\s*\(\s*context\.Context\s*\)\s*error\s*\{\s*return\s+nil\s*\},\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard zero-dependency typed route runtime publication without module-specific readiness must use app.RegisterStandardRouteRuntimeWithDefaultReadiness(...)",
			}}
		}
		if regexp.MustCompile(`RegisterHookBinding\(\s*"[a-z0-9_]+\.(?:before_create|before_update|before_patch|business_rule|after_create|after_update|after_patch)"`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterHookBindings\([\s\S]*Name:\s*"[a-z0-9_]+\.(?:before_create|before_update|before_patch|business_rule|after_create|after_update|after_patch)"`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "canonical CRUD hook binding names in Module.Register must use app.RegisterStandardCRUDHookBindings(...)",
			}}
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*nil\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard typed route metadata publication must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes())",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadata\(\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard typed route metadata publication must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes())",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithDocsSwagger\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard typed-plus-swagger route metadata publication on the default docs path must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes)",
			}}
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithSwagger\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(\s*"docs"\s*\)\s*\)`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard typed-plus-swagger route metadata publication on the default docs path must use app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes)",
			}}
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard typed-plus-swagger route metadata publication must use app.RegisterStandardRouteMetadataWithSwagger(httpapi.Routes(), httpapi.SwaggerRoutes(...))",
			}}
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*nil\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "swagger-only route metadata publication must use app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes(...))",
			}}
		}
		if strings.Contains(source.Text, `RegisterRouteSet("route-metadata"`) ||
			strings.Contains(source.Text, `RegisterRouteSet("swagger-route-metadata"`) {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "Module.Register must publish standard route metadata through app.RegisterRouteMetadata(...)",
			}}
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, 0)
		if err != nil {
			return []basevalidation.Violation{{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module Register body could not be parsed",
			}}
		}
		fn := findModuleRegisterDecl(file)
		if fn == nil || fn.Body == nil {
			return nil
		}
		var violations []basevalidation.Violation
		for _, stmt := range fn.Body.List {
			if moduleRegisterStatementAllowed(stmt) {
				continue
			}
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "Module.Register must stay declarative; only app.RegisterHookBinding/app.RegisterHookBindings/app.RegisterStandardCRUDHookBindings/app.RegisterRouteMetadata/app.RegisterStandardPublishedRouteMetadata/app.RegisterStandardRouteMetadata/app.RegisterStandardRouteMetadataWithSwagger/app.RegisterStandardRouteMetadataWithDocsSwagger/app.RegisterSwaggerRouteMetadata/app.RegisterRouteSet/app.RegisterRouteRuntime/app.RegisterStandardRouteRuntime/app.RegisterStandardRouteRuntimeWithSwagger/app.RegisterStandardRouteRuntimeWithDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness/app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness/app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness/app.RegisterHTTPHandler calls with immediate error returns are allowed",
			})
			break
		}
		return violations
	}
	return nil
}

func findModuleRegisterDecl(file *ast.File) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != "Register" {
			continue
		}
		if fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		switch recv := fn.Recv.List[0].Type.(type) {
		case *ast.Ident:
			if recv.Name == "Module" {
				return fn
			}
		case *ast.StarExpr:
			if ident, ok := recv.X.(*ast.Ident); ok && ident.Name == "Module" {
				return fn
			}
		}
	}
	return nil
}

func moduleRegisterStatementAllowed(stmt ast.Stmt) bool {
	switch node := stmt.(type) {
	case *ast.ReturnStmt:
		return len(node.Results) == 1 && isNilIdent(node.Results[0])
	case *ast.IfStmt:
		return moduleRegisterIfAllowed(node)
	default:
		return false
	}
}

func moduleRegisterIfAllowed(stmt *ast.IfStmt) bool {
	if stmt == nil || stmt.Else != nil {
		return false
	}
	assign, ok := stmt.Init.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	errIdent, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || errIdent.Name != "err" {
		return false
	}
	if !isAllowedModuleRegisterCall(assign.Rhs[0]) {
		return false
	}
	bin, ok := stmt.Cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return false
	}
	left, ok := bin.X.(*ast.Ident)
	if !ok || left.Name != "err" || !isNilIdent(bin.Y) {
		return false
	}
	if len(stmt.Body.List) != 1 {
		return false
	}
	ret, ok := stmt.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	return isAllowedModuleRegisterErrorReturn(ret.Results[0])
}

func isAllowedModuleRegisterCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	app, ok := selector.X.(*ast.Ident)
	if !ok || app.Name != "app" {
		return false
	}
	switch selector.Sel.Name {
	case "RegisterHookBinding", "RegisterHookBindings", "RegisterStandardCRUDHookBindings", "RegisterRouteMetadata", "RegisterStandardPublishedRouteMetadata", "RegisterStandardRouteMetadata", "RegisterStandardRouteMetadataWithSwagger", "RegisterStandardRouteMetadataWithDocsSwagger", "RegisterSwaggerRouteMetadata", "RegisterRouteSet", "RegisterRouteRuntime", "RegisterStandardRouteRuntime", "RegisterStandardRouteRuntimeWithSwagger", "RegisterStandardRouteRuntimeWithDefaultReadiness", "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness", "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness", "RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness", "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness", "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness", "RegisterHTTPHandler":
		return true
	default:
		return false
	}
}

func isAllowedModuleRegisterErrorReturn(expr ast.Expr) bool {
	if ident, ok := expr.(*ast.Ident); ok && ident.Name == "err" {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	if !ok || pkg.Name != "fmt" || selector.Sel.Name != "Errorf" {
		return false
	}
	for _, arg := range call.Args {
		if ident, ok := arg.(*ast.Ident); ok && ident.Name == "err" {
			return true
		}
	}
	return false
}

func isNilIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

func allowedModuleRootImport(path string) bool {
	switch path {
	case "context", "embed", "fmt", "io/fs":
		return true
	case "github.com/irovee/starter-base", "github.com/irovee/starter-base/basemetadata", "github.com/irovee/starter-base/moduleops", "github.com/irovee/starter-base/permissions":
		return true
	case "github.com/irovee/starter-base/buildercapability":
		return true
	}
	if strings.HasSuffix(path, "/internal/domain/resources") ||
		strings.HasSuffix(path, "/internal/domain") ||
		strings.HasSuffix(path, "/internal/usecase") ||
		path == "internal/usecase" ||
		strings.HasSuffix(path, "/internal/api/httpapi") ||
		strings.Contains(path, "/internal/sitecapabilities") ||
		strings.Contains(path, "/internal/siteblocks") ||
		path == "internal/api/httpapi" {
		return true
	}
	if strings.Contains(path, "/internal/bootstrap") ||
		strings.Contains(path, "/internal/repository") ||
		strings.Contains(path, "/internal/service") ||
		strings.Contains(path, "/internal/provider") ||
		strings.Contains(path, "/internal/config") ||
		strings.Contains(path, "/internal/api/httpapi/") ||
		strings.HasPrefix(path, "gorm.io/") ||
		path == "database/sql" ||
		path == "net/http" ||
		path == "github.com/irovee/starter-base/httpx" {
		return false
	}
	return false
}

func moduleHasAuthoredResourceDefinitions(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Test {
			continue
		}
		rel := filepath.ToSlash(source.Rel)
		if strings.HasPrefix(rel, "internal/domain/") && strings.HasSuffix(rel, "/resource_definition.go") {
			return true
		}
	}
	return false
}

func moduleResourcesReturnsGeneratedRegistry(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" {
			continue
		}
		return regexp.MustCompile(`(?s)func\s*\(\s*Module\s*\)\s*Resources\s*\(\s*\)\s*\[\]\s*(?:metadata|basemetadata)\.ResourceDefinition\s*\{[^}]*return\s+(domain\.Resources\s*\(\s*\)|resources\.All)(?:\s|;|\})`).MatchString(source.Text)
	}
	return false
}

func httpBootstrapContractViolations(sources []goSourceFile) []basevalidation.Violation {
	for _, source := range sources {
		if source.Rel != "internal/api/httpapi/router.go" {
			continue
		}
		var violations []basevalidation.Violation
		if !strings.Contains(source.Text, "httpx.NewGinRouter") &&
			!strings.Contains(source.Text, "httpx.NewHTTPMux") &&
			!strings.Contains(source.Text, "httpx.NewRouteHandler") &&
			!strings.Contains(source.Text, "httpx.NewGinRouterWithRoutes") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "HTTP router must be constructed through base httpx router helpers",
			})
		}
		if !regexp.MustCompile(`(?m)\bHealth\s*:\s*true\b`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "HTTP router must enable the base /healthz route with RouterConfig{Health: true}",
			})
		}
		return violations
	}
	return nil
}

func httpHealthContractViolations(sources []goSourceFile) []basevalidation.Violation {
	var violations []basevalidation.Violation
	for _, source := range sources {
		if strings.HasPrefix(source.Rel, "internal/api/httpapi/handlers/") &&
			strings.Contains(strings.ToLower(filepath.Base(source.Rel)), "health") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module-local health handlers are forbidden; use httpx.NewGinRouter with RouterConfig{Health: true}",
			})
			continue
		}
		if strings.HasPrefix(source.Rel, "internal/api/httpapi/") &&
			!strings.HasSuffix(source.Rel, "_test.go") &&
			regexp.MustCompile(`\.(GET|Handle|HandleFunc)\s*\(\s*"/healthz"`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module-local /healthz routes are forbidden; use the base httpx health route",
			})
		}
		if source.Rel == "internal/api/httpapi/routes.go" &&
			regexp.MustCompile(`(?m)\bPath\s*:\s*"/healthz"`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module-local /healthz route metadata is forbidden; use httpx.HealthRoute",
			})
		}
	}
	return violations
}

func routeMetadataContractViolations(sources []goSourceFile, moduleContractTests string) []basevalidation.Violation {
	var hasTypedRoutes bool
	var hasRuntimeTypedRoutes bool
	var hasSwaggerRoutes bool
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if !strings.HasPrefix(rel, "internal/api/httpapi/") || source.Test {
			continue
		}
		if regexp.MustCompile(`(?m)func\s+Routes\s*\(\s*\)\s*\[\]`).MatchString(source.Text) {
			hasTypedRoutes = true
			hasRuntimeTypedRoutes = !strings.Contains(source.Text, "noopHandler")
		}
		if strings.Contains(source.Text, "func SwaggerRoutes(") {
			hasSwaggerRoutes = true
		}
	}

	var violations []basevalidation.Violation
	violations = append(violations, placeholderSwaggerRouteViolations(sources)...)
	if hasTypedRoutes && !moduleContractUsesRouteMetadataValidator(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass basecontract.TestRouteMetadataContract through basecontract.TestStandardModuleContracts",
		})
	}
	if modulePublishesStandardRouteMetadata(sources) && !moduleContractUsesStandardRouteSetNames(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataSetNames(...) when Module.Register publishes standard route metadata through app.RegisterRouteMetadata(httpapi.Routes(), ...)",
		})
	}
	if modulePublishesStandardRouteMetadataWithoutSwagger(sources) && !moduleContractUsesStandardRouteMetadataValidators(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataValidators(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(...) or app.RegisterRouteMetadata(httpapi.Routes(), nil)",
		})
	}
	if modulePublishesStandardRouteMetadataWithSwagger(sources) && !moduleContractUsesStandardRouteMetadataValidatorsWithDocsSwagger(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(...) when Module.Register publishes standard route metadata through app.RegisterStandardPublishedRouteMetadata(..., httpapi.SwaggerRoutes), app.RegisterStandardRouteMetadataWithSwagger(...), app.RegisterStandardRouteMetadataWithDocsSwagger(...), or app.RegisterRouteMetadata(httpapi.Routes(), ...)",
		})
	}
	if modulePublishesStandardRouteRuntime(sources) && !moduleContractUsesStandardRouteRuntimeSetNames(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeSetNames(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntime(...), app.RegisterStandardRouteRuntimeWithSwagger(...), or the default-readiness helper family",
		})
	}
	if modulePublishesStandardRouteRuntimeWithoutSwagger(sources) && !moduleContractUsesStandardRouteRuntimeValidators(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeValidators(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntime(...), app.RegisterStandardRouteRuntimeWithDefaultReadiness(...), or app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(...)",
		})
	}
	if modulePublishesStandardRouteRuntimeWithSwagger(sources) && !moduleContractUsesStandardRouteRuntimeValidatorsWithDocsSwagger(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(...) when Module.Register publishes standard zero-dependency route runtime through app.RegisterStandardRouteRuntimeWithSwagger(...), app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(...), app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...), or app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(...)",
		})
	}
	if modulePublishesStandardRouteMetadata(sources) && !moduleContractUsesStandardRouteValidators(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.StandardRouteMetadataValidators(...) or basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(...) when Module.Register publishes standard route metadata through app.RegisterRouteMetadata(httpapi.Routes(), ...)",
		})
	}
	if hasTypedRoutes && !moduleRouteMetadataPublishedThroughRegister(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules that expose typed Routes() must publish that metadata through Module.Register via App.RegisterRouteSet or App.RegisterRouteRuntime",
		})
	}
	if hasTypedRoutes && hasSwaggerRoutes && !modulePublishesCombinedStandardRouteMetadata(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules that expose both Routes() and SwaggerRoutes() must publish standard route metadata through App.RegisterRouteMetadata(...)",
		})
	}
	if hasTypedRoutes {
		violations = append(violations, localRouteRegistrationHelperViolations(sources)...)
		violations = append(violations, routeRegistrarCallbackViolations(sources)...)
	}
	if modulePublishesRouteSets(sources) &&
		!strings.Contains(moduleContractTests, "RouteSetNames:") &&
		!strings.Contains(moduleContractTests, "RouteContract:") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardPublishedModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardMetadataModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardRuntimeModuleContracts(") &&
		!strings.Contains(moduleContractTests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.StandardMetadataModuleContract(") &&
		!strings.Contains(moduleContractTests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") &&
		!strings.Contains(moduleContractTests, "basecontract.StandardRuntimeModuleContract(") &&
		!strings.Contains(moduleContractTests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass RouteSetNames through basecontract.TestStandardModuleContracts when Module.Register publishes route sets",
		})
	}
	if modulePublishesSwaggerOnlyRouteMetadata(sources) && !moduleContractUsesSwaggerRouteSetNames(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must use basecontract.SwaggerRouteSetNames(...) when Module.Register publishes Swagger-only route metadata through app.RegisterSwaggerRouteMetadata(...) or App.RegisterRouteSet(\"swagger-route-metadata\", ...)",
		})
	}
	if hasRuntimeTypedRoutes && !routeMetadataRegisteredThroughBase(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "internal/api/httpapi/router.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "module route metadata must be runtime-registered through httpx.RegisterRoutes or App.RegisterRouteRuntime",
		})
	}
	if hasSwaggerRoutes && !modulePublishesSwaggerRouteMetadata(sources) {
		violations = append(violations, basevalidation.Violation{
			File:    "module.go",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules that expose SwaggerRoutes() must publish that metadata through Module.Register via App.RegisterRouteSet",
		})
	}
	if hasSwaggerRoutes && !moduleContractUsesSwaggerRouteMetadataValidator(moduleContractTests) {
		violations = append(violations, basevalidation.Violation{
			File:    "module_contract_test.go",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: "module_contract_test.go must pass basecontract.TestSwaggerRouteMetadataContract through basecontract.TestStandardModuleContracts whenever SwaggerRoutes are exposed",
		})
	}
	return violations
}

func moduleContractUsesRouteMetadataValidator(tests string) bool {
	return strings.Contains(tests, "basecontract.TestRouteMetadataContract") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.RouteMetadataValidator(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(")
}

func moduleContractUsesStandardRouteSetNames(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteSetNames(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataSetNames(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContractWithDocsSwagger(")
}

func moduleContractUsesSwaggerRouteSetNames(tests string) bool {
	return strings.Contains(tests, "basecontract.SwaggerRouteSetNames(")
}

func moduleContractUsesStandardRouteRuntimeSetNames(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteRuntimeSetNames(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(")
}

func moduleContractUsesStandardRouteMetadataValidators(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteMetadataValidators(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContract(")
}

func moduleContractUsesStandardRouteMetadataValidatorsWithDocsSwagger(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContractWithDocsSwagger(")
}

func moduleContractUsesStandardRouteRuntimeValidators(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteRuntimeValidators(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContract(")
}

func moduleContractUsesStandardRouteRuntimeValidatorsWithDocsSwagger(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(")
}

func moduleContractUsesStandardRouteValidators(tests string) bool {
	return strings.Contains(tests, "basecontract.StandardRouteValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContract(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContract(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(")
}

func moduleContractUsesSwaggerRouteMetadataValidator(tests string) bool {
	return strings.Contains(tests, "basecontract.TestSwaggerRouteMetadataContract") ||
		strings.Contains(tests, "basecontract.SwaggerRouteMetadataValidator(") ||
		strings.Contains(tests, "basecontract.SwaggerRouteMetadataValidatorWithDocs(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardMetadataModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRuntimeModuleContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeContractWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteValidators(") ||
		strings.Contains(tests, "basecontract.StandardRouteValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(")
}

func localRouteRegistrationHelperViolations(sources []goSourceFile) []basevalidation.Violation {
	var violations []basevalidation.Violation
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if !strings.HasPrefix(rel, "internal/api/httpapi/") || source.Test || strings.HasSuffix(rel, ".gen.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, 0)
		if err != nil {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if !strings.HasPrefix(name, "register") || !strings.HasSuffix(name, "Routes") {
				continue
			}
			if !registersLocalHandlerMethods(fn.Body) {
				continue
			}
			violations = append(violations, basevalidation.Violation{
				File:    rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "modules with typed Routes() must not keep local registerXRoutes helpers that wire custom handler methods; move those routes into Routes() metadata",
			})
		}
	}
	return violations
}

func routeRegistrarCallbackViolations(sources []goSourceFile) []basevalidation.Violation {
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if rel != "internal/api/httpapi/router.go" || source.Test {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, 0)
		if err != nil {
			continue
		}
		if !routerUsesRouteRegistrarCallback(file) {
			continue
		}
		return []basevalidation.Violation{{
			File:    rel,
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "modules with typed Routes() must not keep RegisterXRoutes registrar callbacks in router deps; runtime must consume Routes() directly",
		}}
	}
	return nil
}

func routerUsesRouteRegistrarCallback(file *ast.File) bool {
	if file == nil {
		return false
	}
	var found bool
	ast.Inspect(file, func(node ast.Node) bool {
		if found {
			return false
		}
		switch n := node.(type) {
		case *ast.Field:
			for _, name := range n.Names {
				if name == nil {
					continue
				}
				if strings.HasPrefix(name.Name, "Register") && strings.HasSuffix(name.Name, "Routes") {
					found = true
					return false
				}
			}
		case *ast.SelectorExpr:
			if ident, ok := n.X.(*ast.Ident); ok && ident.Name == "deps" &&
				strings.HasPrefix(n.Sel.Name, "Register") && strings.HasSuffix(n.Sel.Name, "Routes") {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func registersLocalHandlerMethods(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	localHandlers := map[string]struct{}{}
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i, rhs := range n.Rhs {
				if i >= len(n.Lhs) {
					break
				}
				ident, ok := n.Lhs[i].(*ast.Ident)
				if !ok || ident.Name == "_" {
					continue
				}
				if bindsLocalHandler(rhs) {
					localHandlers[ident.Name] = struct{}{}
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if name == nil || name.Name == "_" || i >= len(n.Values) {
					continue
				}
				if bindsLocalHandler(n.Values[i]) {
					localHandlers[name.Name] = struct{}{}
				}
			}
		case *ast.CallExpr:
			if !routeMethodCall(n) {
				return true
			}
			for _, arg := range n.Args[1:] {
				sel, ok := arg.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok {
					continue
				}
				if _, ok := localHandlers[ident.Name]; ok {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func bindsLocalHandler(expr ast.Expr) bool {
	switch n := expr.(type) {
	case *ast.CompositeLit:
		return true
	case *ast.UnaryExpr:
		return n.Op == token.AND && bindsLocalHandler(n.X)
	case *ast.CallExpr:
		switch fun := n.Fun.(type) {
		case *ast.Ident:
			return strings.HasPrefix(fun.Name, "New") && strings.HasSuffix(fun.Name, "Handler")
		case *ast.SelectorExpr:
			if fun.Sel == nil {
				return false
			}
			return strings.HasPrefix(fun.Sel.Name, "New") && strings.HasSuffix(fun.Sel.Name, "Handler")
		}
	}
	return false
}

func routeMethodCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD":
		return true
	default:
		return false
	}
}

func placeholderSwaggerRouteViolations(sources []goSourceFile) []basevalidation.Violation {
	var violations []basevalidation.Violation
	for _, source := range sources {
		rel := filepath.ToSlash(source.Rel)
		if !strings.HasPrefix(rel, "internal/api/httpapi/") || source.Test || !strings.Contains(source.Text, "func SwaggerRoutes(") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, 0)
		if err != nil {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Name.Name != "SwaggerRoutes" || fn.Body == nil {
				continue
			}
			if swaggerRoutesReturnsPlaceholder(fn.Body) {
				violations = append(violations, basevalidation.Violation{
					File:    source.Rel,
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "SwaggerRoutes() must publish real route metadata; placeholder nil or empty route slices are forbidden",
				})
			}
		}
	}
	return violations
}

func swaggerRoutesReturnsPlaceholder(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		if isNilIdent(ret.Results[0]) || isEmptySwaggerRouteConfigSlice(ret.Results[0]) {
			return true
		}
	}
	return false
}

func isEmptySwaggerRouteConfigSlice(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 0 {
		return false
	}
	arrayType, ok := lit.Type.(*ast.ArrayType)
	if !ok {
		return false
	}
	selector, ok := arrayType.Elt.(*ast.SelectorExpr)
	if !ok || selector.Sel == nil || selector.Sel.Name != "RouteConfig" {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && pkg.Name == "swaggerparams"
}

func moduleRouteMetadataPublishedThroughRegister(sources []goSourceFile) bool {
	return modulePublishesRouteSets(sources)
}

func modulePublishesRouteSets(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if strings.Contains(source.Text, "RegisterRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterStandardRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterStandardRouteMetadataWithSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteMetadataWithDocsSwagger(") ||
			strings.Contains(source.Text, "RegisterSwaggerRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterRouteSet(") ||
			strings.Contains(source.Text, "RegisterRouteRuntime(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntime(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(") {
			return true
		}
	}
	return false
}

func modulePublishesSwaggerRouteMetadata(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if strings.Contains(source.Text, "RegisterRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteMetadata(") ||
			strings.Contains(source.Text, "RegisterStandardRouteMetadataWithSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteMetadataWithDocsSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwagger(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness(") ||
			strings.Contains(source.Text, "RegisterSwaggerRouteMetadata(") ||
			strings.Contains(source.Text, `RegisterRouteSet("swagger-route-metadata"`) {
			return true
		}
	}
	return false
}

func modulePublishesStandardRouteMetadata(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,`).MatchString(source.Text) {
			return true
		}
		if regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(\)\s*(?:,\s*httpapi\.SwaggerRoutes\s*)?\)`).MatchString(source.Text) {
			return true
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadata\(\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			return true
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithSwagger\(\s*httpapi\.Routes\(\)\s*,`).MatchString(source.Text) {
			return true
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithDocsSwagger\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\s*\)`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func modulePublishesCombinedStandardRouteMetadata(sources []goSourceFile) bool {
	publishesCombinedHelper := false
	publishesRouteRuntimeRoutes := false
	publishesSwaggerHelper := false
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithSwagger\(\s*httpapi\.Routes\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadataWithDocsSwagger\(\s*httpapi\.Routes\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwagger\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			publishesCombinedHelper = true
		}
		if regexp.MustCompile(`RegisterRouteRuntime\([^,]+,\s*base\.RouteRuntimeConfig\s*\{[\s\S]*?\},\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) {
			publishesRouteRuntimeRoutes = true
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntime\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) {
			publishesRouteRuntimeRoutes = true
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*nil\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			publishesSwaggerHelper = true
		}
		if regexp.MustCompile(`RegisterSwaggerRouteMetadata\(\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			publishesSwaggerHelper = true
		}
	}
	return publishesCombinedHelper || (publishesRouteRuntimeRoutes && publishesSwaggerHelper)
}

func modulePublishesStandardRouteRuntime(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntime\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwagger\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func modulePublishesStandardRouteMetadataWithoutSwagger(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterStandardRouteMetadata\(\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(\)\s*\)`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*nil\s*\)`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func modulePublishesStandardRouteMetadataWithSwagger(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\s*\)`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteMetadataWithSwagger\(\s*httpapi\.Routes\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteMetadataWithDocsSwagger\(\s*httpapi\.Routes\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(\)\s*,\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func modulePublishesSwaggerOnlyRouteMetadata(sources []goSourceFile) bool {
	hasSwagger := false
	hasTyped := false
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterSwaggerRouteMetadata\(\s*httpapi\.SwaggerRoutes\(`).MatchString(source.Text) ||
			strings.Contains(source.Text, `RegisterRouteSet("swagger-route-metadata"`) {
			hasSwagger = true
		}
		if regexp.MustCompile(`RegisterRouteMetadata\(\s*httpapi\.Routes\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteMetadata\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteMetadata\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteMetadataWithSwagger\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteMetadataWithDocsSwagger\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntime\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwagger\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			hasTyped = true
		}
	}
	return hasSwagger && !hasTyped
}

func modulePublishesStandardRouteRuntimeWithoutSwagger(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntime\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDefaultReadiness\(`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func modulePublishesStandardRouteRuntimeWithSwagger(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "module.go" || source.Test {
			continue
		}
		if regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwagger\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness\(`).MatchString(source.Text) {
			return true
		}
	}
	return false
}

func routeMetadataRegisteredThroughBase(sources []goSourceFile) bool {
	hasRouter := false
	for _, source := range sources {
		if source.Rel == "module.go" && !source.Test &&
			(strings.Contains(source.Text, "RegisterRouteRuntime(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntime(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwagger(") ||
				strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(") ||
				strings.Contains(source.Text, "RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(")) {
			return true
		}
		if source.Rel == "internal/api/httpapi/router.go" && !source.Test {
			hasRouter = true
		}
	}
	if !hasRouter {
		return false
	}
	for _, source := range sources {
		if source.Test || source.Rel != "internal/api/httpapi/router.go" {
			continue
		}
		if strings.Contains(source.Text, "httpx.RegisterRoutes(") ||
			strings.Contains(source.Text, "httpx.RegisterGroupedRoutes(") ||
			strings.Contains(source.Text, "httpx.RegisterGroupedRoutesAndCRUDBindings(") ||
			strings.Contains(source.Text, "httpx.NewRouteHandler(") ||
			strings.Contains(source.Text, "httpx.NewGinRouterWithRoutes(") {
			return true
		}
	}
	return false
}

func bootstrapRuntimeContractViolations(sources []goSourceFile) []basevalidation.Violation {
	var violations []basevalidation.Violation
	registersHookBindings := false
	registersHTTPHandler := false
	for _, source := range sources {
		if source.Test {
			continue
		}
		if strings.Contains(source.Text, "RegisterHookBinding(") || strings.Contains(source.Text, "RegisterHookBindings(") || strings.Contains(source.Text, "RegisterStandardCRUDHookBindings(") {
			registersHookBindings = true
		}
		if strings.Contains(source.Text, "RegisterHTTPHandler(") {
			registersHTTPHandler = true
		}
		if registersHookBindings && registersHTTPHandler {
			break
		}
	}
	for _, source := range sources {
		if source.Test {
			continue
		}
		rel := filepath.ToSlash(source.Rel)
		if !strings.HasPrefix(rel, "internal/bootstrap/") || rel == "internal/bootstrap/app.go" {
			continue
		}
		violations = append(violations, basevalidation.Violation{
			File:    source.Rel,
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "module bootstrap must stay in internal/bootstrap/app.go; move helper wiring under internal/ package ownership outside bootstrap",
		})
	}
	for _, source := range sources {
		if source.Rel != "internal/bootstrap/app.go" {
			continue
		}
		if regexp.MustCompile(`(?m)type\s+App\s+struct\s*\{`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap App must alias httpx.Runtime[config.Config] instead of redefining server runtime fields",
			})
		}
		if !strings.Contains(source.Text, "type App = httpx.Runtime[config.Config]") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap must expose type App = httpx.Runtime[config.Config]",
			})
		}
		if strings.Contains(source.Text, "httpx.NewServer(cfg.HTTP") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap must construct HTTP runtime through httpx.NewRuntime",
			})
		}
		if regexp.MustCompile(`(?m)type\s+[A-Za-z0-9_]+Aux\s+struct\s*\{\s*\}`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap empty aux placeholders must use anonymous struct{} instead of a named Aux type",
			})
		}
		if regexp.MustCompile(`(?m)type\s+[A-Za-z0-9_]+Aux\s+struct\s*\{`).MatchString(source.Text) &&
			!regexp.MustCompile(`(?m)type\s+[A-Za-z0-9_]+Aux\s+struct\s*\{\s*\}`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap named Aux wrapper structs must use httpapi.Deps for carried route deps instead of a module-local Aux type",
			})
		}
		if strings.Contains(source.Text, "config.Load()") &&
			(strings.Contains(source.Text, "NewRegisteredPostgresRuntime(") ||
				strings.Contains(source.Text, "NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") ||
				strings.Contains(source.Text, "NewModulePostgresRuntime(") ||
				strings.Contains(source.Text, "NewModulePostgresRuntimeWithGeneratedCRUDHandlers(") ||
				strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") ||
				strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
				strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
				strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") ||
				strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") ||
				strings.Contains(source.Text, "NewRegisteredHTTPRuntime(")) &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredHTTPRuntime(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap should use base loaded runtime helpers so config.Load plus runtime handoff stays in base",
			})
		}
		if strings.Contains(source.Text, "NewLoadedRegisteredHTTPRuntime(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "zero-dependency HTTP modules should call base.NewApp(...)+app.Register(...)+app.Run(...) from cmd/server instead of keeping an internal/bootstrap passthrough",
			})
		}
		if strings.Contains(source.Text, "cfg.DB.DSN") &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that uses cfg.DB.DSN must construct runtime through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, or db.NewLoadedModulePostgresRuntime so base.App registration state is preserved",
			})
		}
		if registersHookBindings &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewRegisteredHTTPRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredHTTPRuntime(") &&
			!strings.Contains(source.Text, "NewRuntimeWithRegistration(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that relies on RegisterHookBinding, RegisterHookBindings, or RegisterStandardCRUDHookBindings must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration",
			})
		}
		if registersHTTPHandler &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewRegisteredHTTPRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredHTTPRuntime(") &&
			!strings.Contains(source.Text, "NewRuntimeWithRegistration(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that relies on RegisterHTTPHandler must preserve registered base.App context through db.NewRegisteredPostgresRuntime, db.NewModulePostgresRuntime, db.NewLoadedRegisteredPostgresRuntime, db.NewLoadedModulePostgresRuntime, base.NewRegisteredHTTPRuntime, base.NewLoadedRegisteredHTTPRuntime, or httpx.NewRuntimeWithRegistration",
			})
		}
		if strings.Contains(source.Text, "NewGeneratedCRUDHandlers(db)") &&
			!strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") &&
			!strings.Contains(source.Text, "NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that constructs httpapi.NewGeneratedCRUDHandlers(db) must use a db generated-CRUD runtime helper so base owns that bootstrap assembly step",
			})
		}
		if strings.Contains(source.Text, "NewGeneratedValidatedCRUDHandlers(db") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that constructs httpapi.NewGeneratedValidatedCRUDHandlers(db, validators) must use a db generated validated-CRUD runtime helper so base owns that bootstrap assembly step",
			})
		}
		if strings.Contains(source.Text, "NewGeneratedHookedCRUDHandlers(db") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that constructs httpapi.NewGeneratedHookedCRUDHandlers(db, hooks) must use a db generated hook-aware CRUD runtime helper so base owns that bootstrap assembly step",
			})
		}
		if strings.Contains(source.Text, "NewLoadedModulePostgresRuntime(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewGeneratedCRUDHandlers(db)") &&
			!strings.Contains(source.Text, "NewGeneratedValidatedCRUDHandlers(db") &&
			!strings.Contains(source.Text, "NewGeneratedHookedCRUDHandlers(db") &&
			(strings.Contains(source.Text, "httpapi.NewRouter(") || strings.Contains(source.Text, "httpapi.NewRouterWithOptions(")) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap that only prepares route deps then calls httpapi.NewRouter must use db.NewLoadedModulePostgresRuntimeWithRouter so base owns the final deps-to-router handoff",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithRouter(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") ||
			strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\([^)]*\)\s*\(\s*http\.Handler\s*,\s*error\s*\)\s*\{\s*return\s+httpapi\.NewRouter(?:WithOptions)?\(`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap router runtime helpers must pass httpapi.NewRouter/httpapi.NewRouterWithOptions directly, or use basedb.HTTPHandlerValueFactory / basedb.HTTPHandlerErrorFactory for adapter-only handoff",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(")) &&
			regexp.MustCompile(`GeneratedCRUD(?:Handlers)?\s*:\s*generatedHandlers`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "generated CRUD router bootstrap that only carries generatedHandlers into route deps must use the prepared generated-CRUD router helper path",
			})
		}
		if strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(") &&
			regexp.MustCompile(`GeneratedValidated(?:Handlers)?\s*:\s*generatedValidatedHandlers`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "generated validated router bootstrap that only carries generatedValidatedHandlers into route deps must use the prepared generated-validated router helper path",
			})
		}
		if strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(") &&
			regexp.MustCompile(`GeneratedHooked(?:Handlers)?\s*:\s*generatedHookedHandlers`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "generated hooked router bootstrap that only carries generatedHookedHandlers into route deps must use the prepared generated-hooked router helper path",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*\)\s*\{\s*\w+\.(?:GeneratedCRUDHandlers|GeneratedCRUD|Generated)\s*=\s*\w+\s*\}`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard generated CRUD binder closures must use basedb.BindGeneratedCRUDHandlers",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(") ||
			strings.Contains(source.Text, "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*\)\s*\{\s*\w+\.(?:GeneratedCRUDHandlers|GeneratedCRUD|Generated)\s*=\s*\w+\s*\}`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard generated CRUD binder closures must use basedb.BindGeneratedCRUDHandlers",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*,\s*\w+\s+httpapi\.GeneratedValidatedCRUDHandlers\s*\)\s*\{\s*\w+\.(?:GeneratedCRUDHandlers|GeneratedCRUD|Generated)\s*=\s*\w+\s*\w+\.(?:GeneratedValidatedHandlers|GeneratedValidated)\s*=\s*\w+\s*\}`).MatchString(compactWhitespace(source.Text)) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard generated validated binder closures must use basedb.BindGeneratedValidatedCRUDHandlers",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*,\s*\w+\s+httpapi\.GeneratedHookedCRUDHandlers\s*\)\s*\{\s*\w+\.(?:GeneratedCRUDHandlers|GeneratedCRUD|Generated)\s*=\s*\w+\s*\w+\.(?:GeneratedHookedHandlers|GeneratedHooked)\s*=\s*\w+\s*\}`).MatchString(compactWhitespace(source.Text)) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard generated hooked binder closures must use basedb.BindGeneratedHookedCRUDHandlers",
			})
		}
		if anyStringContains(source.Text,
			"NewLoadedModulePostgresRuntimeWithRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithRouter(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(",
			"NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(",
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(",
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(",
		) && (regexp.MustCompile(`Readiness\s*:\s*basedb\.GORMReadiness\(`).MatchString(source.Text) ||
			regexp.MustCompile(`\.Readiness\s*=\s*basedb\.GORMReadiness\(`).MatchString(source.Text) ||
			strings.Contains(source.Text, "basedb.BindReadiness(")) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue",
			})
		}
		if anyStringContains(source.Text,
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(",
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(",
			"NewLoadedStandardModulePostgresRuntimeWithRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(",
		) && (strings.Contains(source.Text, "basedb.PrepareWithReadiness(") ||
			strings.Contains(source.Text, "basedb.PrepareWithReadinessValue(")) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard Postgres readiness preparation in bootstrap must use basedb.PrepareWithPostgresReadiness or basedb.PrepareWithPostgresReadinessValue",
			})
		}
		if (source.Rel == "cmd/server/main.go" || source.Rel == "internal/bootstrap/app.go") &&
			(strings.Contains(source.Text, "basedb.NewDBBackedValue(") || strings.Contains(source.Text, "basedb.NewCheckedDBBackedValue(")) &&
			(strings.Contains(source.Text, "basedb.AdaptValueBuilder[") || strings.Contains(source.Text, "basedb.AdaptValueBuilderValue[")) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "DB-backed dependency chains that only adapt concrete repositories or stores onto interface builders must use the combined basedb.NewAdapted* helpers",
			})
		}
		if (source.Rel == "cmd/server/main.go" || source.Rel == "internal/bootstrap/app.go") &&
			(strings.Contains(source.Text, "basedb.NewAdaptedDBBackedValue[") || strings.Contains(source.Text, "basedb.NewAdaptedCheckedDBBackedValue[")) &&
			strings.Contains(source.Text, "basedb.BindFirstArg(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "adapted DB-backed dependency chains that only bind one stable first argument must use the combined basedb.NewAdaptedBoundFirstArg* helpers",
			})
		}
		if (source.Rel == "cmd/server/main.go" || source.Rel == "internal/bootstrap/app.go") &&
			(strings.Contains(source.Text, "basedb.NewDBBackedValue(") || strings.Contains(source.Text, "basedb.NewCheckedDBBackedValue(")) &&
			(strings.Contains(source.Text, "basedb.LiftValueBuilder(") || strings.Contains(source.Text, "basedb.BindSecondArg(") || strings.Contains(source.Text, "basedb.BindSecondArgValue(")) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "DB-backed dependency chains that only lift value builders or bind one stable second argument must use the combined basedb.NewLifted* or basedb.NewBoundSecondArg* helpers",
			})
		}
		if source.Rel == "cmd/server/main.go" &&
			strings.Contains(source.Text, "basedb.NewSpecCheckedRepository(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "spec-checked repository construction in cmd/server must use basedb.NewSpecCheckedRepositorySlot plus basedb.LoadSpecCheckedRepositories",
			})
		}
		if anyStringContains(source.Text,
			"NewLoadedModulePostgresRuntimeWithRouter(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(",
			"NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(",
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(",
			"NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(",
		) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+config\.Config\s*\)\s*httpx\.ServerConfig\s*\{\s*return\s+\w+\.HTTP\s*\}`).MatchString(source.Text) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+config\.Config\s*\)\s*string\s*\{\s*return\s+\w+\.DB\.DSN\s*\}`).MatchString(source.Text) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+config\.Config\s*\)\s*bool\s*\{\s*return\s+\w+\.Env\s*==\s*"dev"\s*\}`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard Postgres runtime config handoff must use basedb.NewLoadedStandard* helpers plus config.Config runtime methods",
			})
		}
		if anyStringContains(source.Text,
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(",
			"NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(",
			"NewLoadedStandardModulePostgresRuntimeWithRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(",
			"NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(",
		) {
			configSource := findSourceByRel(sources, "internal/config/config.go")
			if configSource == nil ||
				!strings.Contains(configSource.Text, "StandardPostgresRuntimeSettings") ||
				!strings.Contains(configSource.Text, "LoadStandardPostgresRuntimeSettings(") {
				violations = append(violations, basevalidation.Violation{
					File:    "internal/config/config.go",
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard Postgres runtime config modules must use basedb.LoadStandardPostgresRuntimeSettings and embed basedb.StandardPostgresRuntimeSettings in internal/config/config.go",
				})
			} else if regexp.MustCompile(`func\s+(getEnv|getBoolEnv|getDurationEnv|parseCSV|boolEnv|intEnv|durationEnv)\s*\(`).MatchString(configSource.Text) {
				violations = append(violations, basevalidation.Violation{
					File:    "internal/config/config.go",
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard runtime config modules must use baseenv helpers directly instead of local env helper wrappers in internal/config/config.go",
				})
			}
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*,\s*\w+\s+httpapi\.GeneratedValidatedCRUDHandlers\s*\)\s*\{`).MatchString(source.Text) &&
			strings.Contains(source.Text, "= validatedHandlers.") &&
			!strings.Contains(source.Text, "ProjectGeneratedFields(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "generated validated projection closures must use basedb.ProjectGeneratedFields",
			})
		}
		if (strings.Contains(source.Text, "NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") ||
			strings.Contains(source.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(")) &&
			regexp.MustCompile(`func\s*\(\s*\w+\s+\*httpapi\.\w+\s*,\s*\w+\s+httpapi\.GeneratedCRUDHandlers\s*,\s*\w+\s+httpapi\.GeneratedHookedCRUDHandlers\s*\)\s*\{`).MatchString(source.Text) &&
			strings.Contains(source.Text, "= hookedHandlers.") &&
			!strings.Contains(source.Text, "ProjectGeneratedFields(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "generated hooked projection closures must use basedb.ProjectGeneratedFields",
			})
		}
		if strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(") &&
			!strings.Contains(source.Text, "NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(") &&
			regexp.MustCompile(`type\s+\w+\s+struct\s*\{\s*Config\s+config\.Config\s+Deps\s+httpapi\.Deps\s*\}`).MatchString(source.Text) &&
			regexp.MustCompile(`httpapi\.NewRouter\(\s*\w+\.Deps\s*,\s*\w+\.Config\s*\)`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "registered generated CRUD router bootstrap that only carries config plus deps into httpapi.NewRouter must use db.NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig",
			})
		}
		if strings.Contains(source.Text, "db.DB()") && strings.Contains(source.Text, "PingReadinessCheck(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module bootstrap readiness checks must use db.GORMReadiness or db.GORMHealthCheck instead of extracting sql.DB via db.DB()",
			})
		}
		break
	}
	return violations
}

func findSourceByRel(sources []goSourceFile, rel string) *goSourceFile {
	for i := range sources {
		if filepath.ToSlash(sources[i].Rel) == filepath.ToSlash(rel) {
			return &sources[i]
		}
	}
	return nil
}

func serverEntrypointContractViolations(moduleDir string, sources []goSourceFile) []basevalidation.Violation {
	for _, source := range sources {
		if source.Rel != "cmd/server/main.go" {
			continue
		}
		var violations []basevalidation.Violation
		if strings.Contains(source.Text, ".ListenAndServe(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module server entrypoint must not call ListenAndServe directly; use a base runtime helper",
			})
		}
		if unusedRuntimeConfigCallbackInServerEntrypoint(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "cmd/server runtime prep callbacks that ignore loaded config must use basedb.PrepareWithoutConfig or basedb.PrepareWithoutConfigValue instead of keeping an unused cfg parameter",
			})
		}
		if strings.Contains(source.Text, "basedb.PrepareWithPostgresReadiness(basedb.PrepareWithoutConfig[") ||
			strings.Contains(source.Text, "basedb.PrepareWithPostgresReadinessValue(basedb.PrepareWithoutConfigValue[") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "db-only cmd/server runtime prep with standard Postgres readiness must use basedb.PrepareWithoutConfigWithPostgresReadiness or basedb.PrepareWithoutConfigValueWithPostgresReadiness instead of nesting basedb.PrepareWithPostgresReadiness over basedb.PrepareWithoutConfig",
			})
		}
		if strings.Contains(source.Text, "httpx.RunServerWithSignals") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module server entrypoint must not call httpx.RunServerWithSignals directly; use a base runtime helper",
			})
		}
		serverEntrypointIsAppComposition := strings.Contains(source.Text, "base.NewApp(") &&
			strings.Contains(source.Text, "app.Register(") &&
			strings.Contains(source.Text, "app.Run(")
		if !serverEntrypointIsAppComposition &&
			!strings.Contains(source.Text, "base.RunHostedRuntime(") &&
			!strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			!strings.Contains(source.Text, "base.RunLoadedRegisteredHTTPModule(") &&
			!strings.Contains(source.Text, "base.RunLoadedStandardRegisteredHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module server entrypoint must delegate lifecycle to base.NewApp(base.Config{...}) + app.Register(module), then either app.UseRegisteredHTTPServer(...) + app.Run(), or one of the base/basedb helper paths (base.RunModuleRuntime, base.RunLoadedRegisteredHTTPModule, base.RunLoadedStandardRegisteredHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithRouter, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter, basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule, basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule, basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule, or basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule)",
			})
		}
		if !strings.Contains(source.Text, "base.RunHostedRuntime(") && strings.Contains(source.Text, "base.RunBootstrappedModule(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module server entrypoint must construct bootstrap.NewApp explicitly and pass the runtime to base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunRegisteredRuntime(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "module server entrypoint must not call base.RunRegisteredRuntime directly; use base.RunModuleRuntime(module.Module{}, runtimeApp)",
			})
		}
		if regexp.MustCompile(`service\.Set[A-Za-z0-9_]+Factory\(`).MatchString(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "cmd/server must not mutate process-global service factories; inject providers or clients through module deps instead",
			})
		}
		if slotValueMutatorCallCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "slot-loaded runtime values in cmd/server must be fully configured inside their constructor slot; do not call mutator setters on .Value() results",
			})
		}
		if strings.Contains(source.Text, "basedb.NewSpecCheckedRepository(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "spec-checked repository construction in cmd/server must use basedb.NewSpecCheckedRepositorySlot plus basedb.LoadSpecCheckedRepositories",
			})
		}
		if directRepoConstructorCallCountInServer(source.Text) >= 1 || directRepoStructLiteralCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "repository/store construction in cmd/server must use basedb.NewValueSlot or basedb.NewCheckedValueSlot plus basedb.LoadValues or basedb.LoadCheckedValues instead of direct postgres constructors or repo literals",
			})
		}
		if directCheckedValueConstructorCountInServer(source.Text) >= 2 &&
			!strings.Contains(source.Text, "basedb.LoadCheckedValues(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "batch checked repository/store construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues",
			})
		}
		if directValueConstructorCountInServer(source.Text) >= 2 &&
			!strings.Contains(source.Text, "basedb.LoadValues(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "batch repository/store construction in cmd/server must use basedb.NewValueSlot plus basedb.LoadValues",
			})
		}
		if directRepoBackedServiceLiteralCountInServer(source.Text) >= 2 &&
			!strings.Contains(source.Text, "basedb.NewLiftedDBBackedValueSlot(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "batch repo-backed service construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot plus basedb.LoadValues",
			})
		}
		if directSpecCheckedCRUDResourceConstructorCountInServer(source.Text) >= 2 &&
			!strings.Contains(source.Text, "basedb.LoadCheckedValues(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "batch spec-checked CRUD resource construction in cmd/server must use basedb.NewCheckedValueSlot plus basedb.LoadCheckedValues",
			})
		}
		if directAdaptedValueConstructorCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "adapted repository/store construction in cmd/server must use basedb.NewAdapted*Slot helpers plus basedb.LoadCheckedValues",
			})
		}
		if directCapturedValueConstructorCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "usecase/service construction in cmd/server must use basedb.NewCapturedValueSlot plus basedb.LoadCapturedValues",
			})
		}
		if capturedSlotDBLoaderCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "captured slot loading in cmd/server must use basedb.LoadCapturedValues or basedb.LoadCapturedCheckedValues instead of DB-oriented slot loaders",
			})
		}
		if directHandlerConstructorCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "handler construction in cmd/server must use basedb.NewCapturedValueSlot or basedb.NewAdapted*Slot plus the standard slot loaders",
			})
		}
		if directCapturedCheckedValueConstructorCountInServer(source.Text) >= 1 {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "checked usecase/service construction in cmd/server must use basedb.NewCapturedCheckedValueSlot plus basedb.LoadCapturedCheckedValues",
			})
		}
		if directLiftedOrBoundSecondArgValueConstructorCountInServer(source.Text) >= 2 &&
			!strings.Contains(source.Text, "basedb.NewLiftedDBBackedValueSlot(") &&
			!strings.Contains(source.Text, "basedb.NewBoundSecondArgDBBackedValueSlot(") &&
			!strings.Contains(source.Text, "basedb.NewBoundSecondArgCheckedDBBackedValueSlot(") &&
			!strings.Contains(source.Text, "basedb.NewBoundSecondArgDBBackedValueValueSlot(") &&
			!strings.Contains(source.Text, "basedb.NewBoundSecondArgCheckedDBBackedValueValueSlot(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "batch lifted or bound-second DB-backed construction in cmd/server must use basedb.NewLiftedDBBackedValueSlot or basedb.NewBoundSecondArg*Slot helpers plus basedb.LoadValues or basedb.LoadCheckedValues",
			})
		}
		if strings.Contains(source.Text, "basedb.NewAdaptedBoundFirstArgCheckedDBBackedValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "adapted bound-first DB-backed construction in cmd/server must use basedb.NewAdaptedBoundFirstArgCheckedDBBackedValueSlot plus basedb.LoadCheckedValues",
			})
		}
		if nestedDBDependencyChainInServerEntrypoint(source.Text) {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "DB-backed dependency chains inside cmd/server runtime callbacks must use base db dependency-chain helpers instead of open-coded repository/store constructor handoff",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard Postgres router modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithRouter from cmd/server instead of open-coding NewLoadedStandardModulePostgresRuntimeWithRouter plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered Postgres router modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithRouter from cmd/server instead of open-coding NewLoadedStandardRegisteredPostgresRuntimeWithRouter plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated-CRUD Postgres modules without router config coupling must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated-CRUD Postgres modules without router config coupling must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard prepared generated validated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard prepared generated validated-CRUD Postgres HTTP modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated validated-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated validated-CRUD Postgres HTTP modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunModuleRuntime(") &&
			strings.Contains(source.Text, "basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "standard registered prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of open-coding runtime construction plus base.RunModuleRuntime",
			})
		}
		if strings.Contains(source.Text, "base.RunLoadedStandardRegisteredHTTPModule(") {
			configSource := findSourceByRel(sources, "internal/config/config.go")
			if configSource == nil ||
				!strings.Contains(configSource.Text, "StandardHTTPRuntimeSettings") ||
				!strings.Contains(configSource.Text, "LoadStandardHTTPRuntimeSettings(") {
				violations = append(violations, basevalidation.Violation{
					File:    "internal/config/config.go",
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard HTTP runtime config modules must use base.LoadStandardHTTPRuntimeSettings and embed base.StandardHTTPRuntimeSettings in internal/config/config.go",
				})
			} else if regexp.MustCompile(`func\s+(getEnv|getBoolEnv|getDurationEnv|parseCSV|boolEnv|intEnv|durationEnv)\s*\(`).MatchString(configSource.Text) {
				violations = append(violations, basevalidation.Violation{
					File:    "internal/config/config.go",
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard runtime config modules must use baseenv helpers directly instead of local env helper wrappers in internal/config/config.go",
				})
			}
		}
		if strings.Contains(source.Text, "base.RunLoadedRegisteredHTTPModule(") {
			configSource := findSourceByRel(sources, "internal/config/config.go")
			if configSource != nil &&
				strings.Contains(configSource.Text, "StandardHTTPRuntimeSettings") &&
				strings.Contains(configSource.Text, "LoadStandardHTTPRuntimeSettings(") {
				violations = append(violations, basevalidation.Violation{
					File:    source.Rel,
					Code:    basevalidation.CodeModuleContractMissing,
					Message: "standard HTTP runtime modules must call base.RunLoadedStandardRegisteredHTTPModule instead of base.RunLoadedRegisteredHTTPModule",
				})
			}
		}
		bootstrapSource := findSourceByRel(sources, "internal/bootstrap/app.go")
		if bootstrapSource != nil &&
			strings.Contains(bootstrapSource.Text, "NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(") &&
			(strings.Contains(source.Text, "base.RunBootstrappedModule(") || strings.Contains(source.Text, "bootstrap.NewApp()")) &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "pure generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough",
			})
		}
		if bootstrapSource != nil &&
			(strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(") ||
				strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(")) {
			violations = append(violations, basevalidation.Violation{
				File:    "internal/bootstrap/app.go",
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "pure generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go",
			})
		}
		if bootstrapSource != nil &&
			strings.Contains(bootstrapSource.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(") &&
			(strings.Contains(source.Text, "base.RunBootstrappedModule(") || strings.Contains(source.Text, "bootstrap.NewApp()")) &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue from cmd/server instead of keeping an internal/bootstrap passthrough",
			})
		}
		if bootstrapSource != nil &&
			strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(") {
			violations = append(violations, basevalidation.Violation{
				File:    "internal/bootstrap/app.go",
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue must not keep internal/bootstrap/app.go",
			})
		}
		if bootstrapSource != nil &&
			strings.Contains(bootstrapSource.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(") &&
			(strings.Contains(source.Text, "base.RunBootstrappedModule(") || strings.Contains(source.Text, "bootstrap.NewApp()")) &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules with router-error constructors must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough",
			})
		}
		if bootstrapSource != nil &&
			strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(") {
			violations = append(violations, basevalidation.Violation{
				File:    "internal/bootstrap/app.go",
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule must not keep internal/bootstrap/app.go",
			})
		}
		if bootstrapSource != nil &&
			strings.Contains(bootstrapSource.Text, "NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(") &&
			(strings.Contains(source.Text, "base.RunBootstrappedModule(") || strings.Contains(source.Text, "bootstrap.NewApp()")) &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") &&
			!strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") {
			violations = append(violations, basevalidation.Violation{
				File:    source.Rel,
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated hooked-CRUD Postgres modules must call basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule from cmd/server instead of keeping an internal/bootstrap passthrough",
			})
		}
		if bootstrapSource != nil &&
			(strings.Contains(source.Text, "basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(") ||
				strings.Contains(source.Text, "basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(")) {
			violations = append(violations, basevalidation.Violation{
				File:    "internal/bootstrap/app.go",
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "prepared generated hooked-CRUD Postgres modules that use basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule or basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule must not keep internal/bootstrap/app.go",
			})
		}
		return violations
	}
	return nil
}

func nestedDBDependencyChainInServerEntrypoint(sourceText string) bool {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return false
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if len(duplicateDBDependencyChainNodesForContract(fn.Body)) > 0 {
			return true
		}
	}
	return false
}

func unusedRuntimeConfigCallbackInServerEntrypoint(sourceText string) bool {
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", sourceText, 0)
	if err != nil {
		return false
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncDecl:
			if runtimeConfigParamUnused(typed.Type, typed.Body) {
				err = fmt.Errorf("unused")
				return false
			}
		case *ast.FuncLit:
			if runtimeConfigParamUnused(typed.Type, typed.Body) {
				err = fmt.Errorf("unused")
				return false
			}
		}
		return true
	})
	return err != nil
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
			if capturedValueSlotCallForContract(typed) {
				return false
			}
		case *ast.AssignStmt:
			if directCapturedValueAssignForContract(typed) {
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
	return countDirectHandlerConstructorsForContract(file, false)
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
		if !ok || contractExprIdentName(sel.X) != "basedb" {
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
		if !ok || contractExprIdentName(sel.X) != "basedb" {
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

func runtimeConfigParamUnused(fnType *ast.FuncType, body *ast.BlockStmt) bool {
	if fnType == nil || body == nil || fnType.Params == nil || len(fnType.Params.List) < 2 {
		return false
	}
	cfgField := fnType.Params.List[0]
	if len(cfgField.Names) != 1 || cfgField.Names[0] == nil || cfgField.Names[0].Name != "cfg" {
		return false
	}
	if !configSelectorTypeForContract(cfgField.Type) || !gormDBPointerTypeForContract(fnType.Params.List[1].Type) {
		return false
	}
	cfgPos := cfgField.Names[0].Pos()
	used := false
	ast.Inspect(body, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if ok && ident.Name == "cfg" && ident.Pos() != cfgPos {
			used = true
			return false
		}
		return true
	})
	return !used
}

func configSelectorTypeForContract(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "Config"
}

func gormDBPointerTypeForContract(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "DB"
}

func capturedValueSlotCallForContract(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && contractExprIdentName(sel.X) == "basedb" &&
		(sel.Sel.Name == "NewCapturedValueSlot" || sel.Sel.Name == "NewCapturedCheckedValueSlot")
}

func directCapturedValueAssignForContract(assign *ast.AssignStmt) bool {
	if assign == nil || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	return usecaseOrServiceNewCallForContract(call)
}

func usecaseOrServiceNewCallForContract(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && strings.HasPrefix(sel.Sel.Name, "New") &&
		(contractExprIdentName(sel.X) == "usecase" || contractExprIdentName(sel.X) == "service")
}

func contractExprIdentName(expr ast.Expr) string {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident == nil {
		return ""
	}
	return ident.Name
}

func countDirectHandlerConstructorsForContract(node ast.Node, insideSlot bool) int {
	if node == nil {
		return 0
	}
	count := 0
	if call, ok := node.(*ast.CallExpr); ok {
		if contractHandlerConstructorCall(call) && !insideSlot {
			count++
		}
		if contractSlotFactoryCall(call) {
			insideSlot = true
		}
	}
	ast.Inspect(node, func(child ast.Node) bool {
		if child == nil || child == node {
			return true
		}
		count += countDirectHandlerConstructorsForContract(child, insideSlot)
		return false
	})
	return count
}

func contractHandlerConstructorCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && contractExprIdentName(sel.X) == "handlers" && strings.HasPrefix(sel.Sel.Name, "New")
}

func contractSlotFactoryCall(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && contractExprIdentName(sel.X) == "basedb" && strings.HasSuffix(sel.Sel.Name, "Slot")
}

func duplicateDBDependencyChainNodesForContract(block *ast.BlockStmt) []ast.Node {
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
		if !ok || !dbDependencyChainSourceFactoryCallForContract(call.Fun) {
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

	var nestedViolations []ast.Node
	var helperWrapperViolations []ast.Node
	ast.Inspect(block, func(node ast.Node) bool {
		if lit, ok := node.(*ast.FuncLit); ok && lit.Body != nil {
			nestedViolations = append(nestedViolations, duplicateDBDependencyChainNodesForContract(lit.Body)...)
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok || !duplicatesDBDependencyChainHelperWrapperForContract(call) {
			return true
		}
		helperWrapperViolations = append(helperWrapperViolations, call)
		return true
	})

	useCount := map[string]int{}
	targetUse := map[string]ast.Node{}
	var directTargetUse []ast.Node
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
			if len(typed.Args) != 1 || !dbDependencyChainTargetFactoryCallForContract(typed.Fun) {
				return true
			}
			ident, ok := typed.Args[0].(*ast.Ident)
			if !ok {
				argCall, ok := typed.Args[0].(*ast.CallExpr)
				if ok && dbDependencyChainSourceFactoryCallForContract(argCall.Fun) {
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

func dbDependencyChainSourceFactoryCallForContract(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	name := sel.Sel.Name
	return strings.HasPrefix(name, "New") &&
		(strings.HasSuffix(name, "Repository") || strings.HasSuffix(name, "Store"))
}

func dbDependencyChainTargetFactoryCallForContract(fun ast.Expr) bool {
	sel, ok := selectorExprForContract(fun)
	if !ok || sel.Sel == nil {
		return false
	}
	name := sel.Sel.Name
	if !strings.HasPrefix(name, "New") {
		return false
	}
	return strings.HasSuffix(name, "UseCase") ||
		strings.HasSuffix(name, "Service") ||
		strings.HasSuffix(name, "Handler") ||
		strings.HasSuffix(name, "Workflow")
}

func duplicatesDBDependencyChainHelperWrapperForContract(call *ast.CallExpr) bool {
	if call == nil || len(call.Args) != 3 {
		return false
	}
	sel, ok := selectorExprForContract(call.Fun)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "NewDBBackedValue", "NewCheckedDBBackedValue":
	default:
		return false
	}
	return duplicatesDBDependencyChainBuilderWrapperForContract(call.Args[2])
}

func duplicatesDBDependencyChainBuilderWrapperForContract(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := selectorExprForContract(call.Fun)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "AdaptValueBuilder", "AdaptValueBuilderValue", "LiftValueBuilder", "BindSecondArg", "BindSecondArgValue":
		return true
	default:
		return false
	}
}

func selectorExprForContract(expr ast.Expr) (*ast.SelectorExpr, bool) {
	switch typed := expr.(type) {
	case *ast.SelectorExpr:
		return typed, true
	case *ast.IndexExpr:
		return selectorExprForContract(typed.X)
	case *ast.IndexListExpr:
		return selectorExprForContract(typed.X)
	default:
		return nil, false
	}
}

func positionOrNode(node ast.Node, fallback token.Pos) ast.Node {
	if node != nil {
		return node
	}
	if fallback == token.NoPos {
		return nil
	}
	return &ast.Ident{Name: "_", NamePos: fallback}
}

func importsOwnModuleRoot(moduleDir string, sourcePath string) bool {
	modulePath, err := readModulePath(moduleDir)
	if err != nil || modulePath == "" {
		return false
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, parser.ImportsOnly)
	if err != nil {
		return false
	}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if importPath == modulePath {
			return true
		}
	}
	return false
}

func generatedModuleContractViolations(moduleDir string) []basevalidation.Violation {
	health, err := collectProductionGradeHealth(moduleDir)
	if err != nil {
		return []basevalidation.Violation{{
			File:    ".",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: "module contract health scan failed: " + err.Error(),
		}}
	}
	var violations []basevalidation.Violation
	if health.ResourceDefinitions != health.ResourceContractTests {
		violations = append(violations, basevalidation.Violation{
			File:    "internal/domain",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: fmt.Sprintf("resource definitions (%d) must match generated resource contract tests (%d)", health.ResourceDefinitions, health.ResourceContractTests),
		})
	}
	if health.ResourceDefinitions != health.ResourceRegistries {
		violations = append(violations, basevalidation.Violation{
			File:    "internal/domain",
			Code:    basevalidation.CodeModuleContractMissing,
			Message: fmt.Sprintf("resource definitions (%d) must match generated resource registries (%d)", health.ResourceDefinitions, health.ResourceRegistries),
		})
	}
	if health.RepositorySpecs != health.RepositoryContractTests {
		violations = append(violations, basevalidation.Violation{
			File:    "internal/domain",
			Code:    basevalidation.CodeModuleContractTestMissing,
			Message: fmt.Sprintf("repository specs (%d) must match generated repository contract tests (%d)", health.RepositorySpecs, health.RepositoryContractTests),
		})
	}
	return violations
}

var generatedOwnedCRUDRoles = map[string]struct{}{
	"domain_repository.go": {},
	"dto.go":               {},
	"entity.go":            {},
	"field.go":             {},
	"field_map.go":         {},
	"field_meta.go":        {},
	"filter_field.go":      {},
	"mapper.go":            {},
	"pagination.go":        {},
	"patch_field.go":       {},
	"relations.go":         {},
	"repository_spec.go":   {},
	"resource_registry.go": {},
	"root_fields.go":       {},
	"soft_delete.go":       {},
	"table_name.go":        {},
	"tenant.go":            {},
}

func authoredCRUDArtifactViolations(moduleDir string) []basevalidation.Violation {
	resourceDirs := map[string]struct{}{}
	_ = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipDecisionDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "resource_definition.go" {
			resourceDirs[filepath.Dir(path)] = struct{}{}
		}
		return nil
	})
	var violations []basevalidation.Violation
	for dir := range resourceDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if _, ok := generatedOwnedCRUDRoles[name]; !ok {
				continue
			}
			rel, err := filepath.Rel(moduleDir, filepath.Join(dir, name))
			if err != nil {
				rel = filepath.Join(dir, name)
			}
			violations = append(violations, basevalidation.Violation{
				File:    filepath.ToSlash(rel),
				Code:    basevalidation.CodeModuleContractMissing,
				Message: "resource_definition.go owns this CRUD role; generate the artifact with monkgen or move custom behavior into hooks",
			})
		}
	}
	return violations
}

func goldenModuleContractViolations(moduleDir string, sources []goSourceFile, tests string) []basevalidation.Violation {
	if filepath.Base(filepath.Clean(moduleDir)) != "example" {
		return nil
	}
	texts := sourceTexts(sources, false)
	joined := strings.Join(texts, "\n")
	has := func(pattern string) bool {
		return regexp.MustCompile(pattern).MatchString(joined)
	}
	var violations []basevalidation.Violation
	add := func(file string, message string) {
		violations = append(violations, basevalidation.Violation{
			File:    file,
			Code:    basevalidation.CodeModuleContractMissing,
			Message: message,
		})
	}
	if !has(`(?m)var\s+\w+\s*=\s*(?:metadata|basemetadata)\.ResourceDefinition\s*\{`) {
		add("internal/domain/resource_definition.go", "golden example module must include a simple ResourceDefinition")
	}
	hasSimpleResource, hasTenantResource := goldenResourceScopeCoverage(sources)
	if !hasSimpleResource {
		add("internal/domain/resource_definition.go", "golden example module must include one non-tenant simple resource")
	}
	if !hasTenantResource {
		add("internal/domain/resource_definition.go", "golden example module must include one tenant-scoped resource")
	}
	if !has(`(?m)Relationships\s*:\s*map\[string\](?:metadata|basemetadata)\.RelationshipDefinition\s*\{`) {
		add("internal/domain/resource_definition.go", "golden example module must include relation metadata")
	}
	if has(`(?m)func\s+\w*Field\s*\([^)]*\)\s*(?:metadata|basemetadata)\.FieldDefinition\s*\{`) {
		add("internal/domain/resource_definition.go", "golden example module must compose base metadata field builders instead of local field-builder helpers")
	}
	if !strings.Contains(joined, "baseusecase.BeforeCreateHook") || !strings.Contains(joined, "func (") || !strings.Contains(joined, "BeforeCreate(") {
		add("internal/usecase/hooks.go", "golden example module must include one custom usecase hook")
	}
	hasCustomEndpoint := regexp.MustCompile(`(?m)Path\s*:\s*"[^"]*:ping"`).MatchString(joined) ||
		regexp.MustCompile(`(?m)const\s+\w+\s*=\s*"[^"]*:ping"`).MatchString(joined)
	if !strings.Contains(joined, "httpx.HealthRoute") || !hasCustomEndpoint {
		add("internal/api/httpapi/routes.go", "golden example module must include base health metadata and one custom endpoint")
	}
	if !(strings.Contains(tests, "basecontract.TestStandardModuleContracts") ||
		strings.Contains(tests, "basecontract.TestStandardResourceModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedResourceModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") ||
		strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(")) ||
		!moduleContractUsesRouteMetadataValidator(tests) ||
		(!strings.Contains(tests, "HTTPHandler:") &&
			!strings.Contains(tests, "basecontract.WithHTTPHandler(") &&
			!strings.Contains(tests, "basecontract.WithRegisteredHTTPHandler(") &&
			!strings.Contains(tests, "basecontract.WithGeneratedRegisteredHTTPModuleContracts(") &&
			!strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
			!strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger(")) {
		add("module_contract_test.go", "golden example module must use the shared module, route metadata, and direct HTTP contract tests")
	}
	if !strings.Contains(tests, "basecontract.StandardRouteRuntimeValidators(") &&
		!strings.Contains(tests, "basecontract.StandardRouteRuntimeContract(") &&
		!strings.Contains(tests, "basecontract.StandardRuntimeModuleContract(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestStandardRuntimeModuleContracts(") &&
		!strings.Contains(tests, "basecontract.TestStandardPublishedModuleContracts(") {
		add("module_contract_test.go", "golden example module must use basecontract.StandardRouteRuntimeValidators(...), basecontract.StandardRouteRuntimeContract(...), basecontract.StandardRuntimeModuleContract(...), basecontract.TestStandardRuntimeModuleContracts(...), basecontract.TestStandardPublishedModuleContracts(...), or basecontract.TestGeneratedPublishedRegisteredHTTPModuleContracts(...) for its runtime route contract wiring")
	}
	if !strings.Contains(tests, "app.HTTPHandler()") {
		add("module_contract_test.go", "golden example module must exercise direct HTTP contract coverage through app.HTTPHandler()")
	}
	if !strings.Contains(joined, "RegisterHookBinding(") && !strings.Contains(joined, "RegisterHookBindings(") && !strings.Contains(joined, "RegisterStandardCRUDHookBindings(") {
		add("module.go", "golden example module must register one custom hook through App.RegisterHookBinding, App.RegisterHookBindings, or App.RegisterStandardCRUDHookBindings")
	}
	if !strings.Contains(joined, "RegisterStandardRouteRuntime(") &&
		!strings.Contains(joined, "RegisterStandardRouteRuntimeWithDefaultReadiness(") &&
		!strings.Contains(joined, "RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(") {
		add("module.go", "golden example module must register custom route runtime through App.RegisterStandardRouteRuntime, App.RegisterStandardRouteRuntimeWithDefaultReadiness, or App.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness")
	}
	if !strings.Contains(joined, "StandardHTTPRuntimeSettings") ||
		!strings.Contains(joined, "base.LoadStandardHTTPRuntimeSettings(") {
		add("internal/config/config.go", "golden example module must include a minimal module config through base.StandardHTTPRuntimeSettings plus base.LoadStandardHTTPRuntimeSettings(...)")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "internal", "bootstrap")); err == nil {
		add("internal/bootstrap", "golden example module must not define an internal/bootstrap package")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "internal", "api", "httpapi", "router.go")); err == nil {
		add("internal/api/httpapi/router.go", "golden example module must not define an authored router bootstrap; publish routes through Module.Register and app.HTTPHandler() instead")
	}
	if hasAuthoredExampleHTTPHandlers(moduleDir) {
		add("internal/api/httpapi/handlers", "golden example module must not define an authored HTTP handlers package")
	}
	if !goldenExampleUsesRegisteredHTTPModuleEntrypoint(sources) {
		add("cmd/server/main.go", "golden example module must include a zero-dependency cmd/server entrypoint that either uses base.NewApp(...)+app.Register(...)+app.Run(...) or base.RunLoadedStandardRegisteredHTTPModule")
	}
	if !hasMigrationPair(moduleDir) {
		add("migrations", "golden example module must include one migration up/down pair")
	}
	return violations
}

func goldenExampleUsesRegisteredHTTPModuleEntrypoint(sources []goSourceFile) bool {
	for _, source := range sources {
		if source.Rel != "cmd/server/main.go" || source.Test {
			continue
		}
		if strings.Contains(source.Text, "base.RunLoadedStandardRegisteredHTTPModule(") &&
			strings.Contains(source.Text, "module.Module{}") &&
			strings.Contains(source.Text, "config.Load") {
			return true
		}
		return strings.Contains(source.Text, "cfg, err := config.Load()") &&
			strings.Contains(source.Text, "app := base.NewApp(") &&
			strings.Contains(source.Text, "app.Register(module.Module{})") &&
			strings.Contains(source.Text, "app.Run()")
	}
	return false
}

func hasAuthoredExampleHTTPHandlers(moduleDir string) bool {
	handlerDir := filepath.Join(moduleDir, "internal", "api", "httpapi", "handlers")
	entries, err := os.ReadDir(handlerDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return true
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".gen.go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if strings.HasSuffix(name, ".go") {
			return true
		}
	}
	return false
}

func goldenResourceScopeCoverage(sources []goSourceFile) (bool, bool) {
	var hasSimpleResource bool
	var hasTenantResource bool
	for _, source := range sources {
		if source.Test || !strings.HasSuffix(filepath.ToSlash(source.Rel), "resource_definition.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source.Rel, source.Text, 0)
		if err != nil {
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok || !isMetadataResourceDefinitionLiteral(lit.Type) {
				return true
			}
			hasTenantKey := false
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if ok && key.Name == "Tenant" {
					hasTenantKey = true
					break
				}
			}
			if hasTenantKey {
				hasTenantResource = true
			} else {
				hasSimpleResource = true
			}
			return true
		})
	}
	return hasSimpleResource, hasTenantResource
}

func isMetadataResourceDefinitionLiteral(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "ResourceDefinition" {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && (pkg.Name == "metadata" || pkg.Name == "basemetadata")
}

func hasMigrationPair(moduleDir string) bool {
	entries, err := os.ReadDir(filepath.Join(moduleDir, "migrations"))
	if err != nil {
		return false
	}
	ups := map[string]struct{}{}
	downs := map[string]struct{}{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			ups[strings.TrimSuffix(name, ".up.sql")] = struct{}{}
		case strings.HasSuffix(name, ".down.sql"):
			downs[strings.TrimSuffix(name, ".down.sql")] = struct{}{}
		}
	}
	for version := range ups {
		if _, ok := downs[version]; ok {
			return true
		}
	}
	return false
}

func moduleSwaggerContractViolations(moduleDir string) ([]swaggercontract.Violation, error) {
	resources, err := discoverResourceDefinitions(moduleDir)
	if err != nil {
		return nil, err
	}
	resources, err = filterExposedResources(moduleDir, resources)
	if err != nil {
		return nil, err
	}
	resourceViolations, err := validateOpenAPIArtifacts(moduleDir, resources)
	if err != nil {
		return nil, err
	}
	violations := append([]swaggercontract.Violation{}, resourceViolations...)
	err = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipContractDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !swaggercontract.ArtifactPath(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		violations = append(violations, swaggercontract.ValidateArtifact(rel, data)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dedupeSwaggerViolations(violations), nil
}

func requiresModuleContract(moduleDir string) bool {
	clean := filepath.Clean(moduleDir)
	if filepath.Base(clean) == "base" {
		return false
	}
	if _, err := os.Stat(filepath.Join(clean, "go.mod")); err != nil {
		return false
	}
	return strings.Contains(filepath.ToSlash(clean), "/modules/") || declaresModuleEntrypoint(clean)
}

func declaresModuleEntrypoint(moduleDir string) bool {
	data, err := os.ReadFile(filepath.Join(moduleDir, "module.go"))
	if err != nil {
		return false
	}
	return regexp.MustCompile(`(?m)type\s+Module\s+struct\b`).Match(data)
}

type goSourceFile struct {
	Rel  string
	Text string
	Test bool
}

func readGoSources(moduleDir string) ([]goSourceFile, error) {
	var files []goSourceFile
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipContractDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, goSourceFile{
			Rel:  filepath.ToSlash(rel),
			Text: string(data),
			Test: strings.HasSuffix(d.Name(), "_test.go"),
		})
		return nil
	})
	return files, err
}

func sourceTexts(sources []goSourceFile, tests bool) []string {
	out := make([]string, 0, len(sources))
	for _, source := range sources {
		if source.Test != tests {
			continue
		}
		out = append(out, "// "+source.Rel+"\n"+source.Text)
	}
	return out
}

func discoverCustomRuntimeFiles(moduleDir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipDecisionDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if isAllowedBaseModuleFile(rel) {
			return nil
		}
		if rel == "cmd/server/main.go" {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if isAllowedServerEntrypoint(moduleDir, string(data)) {
				return nil
			}
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}

func discoverRuntimeGoFileCount(moduleDir string) (int, error) {
	var count int
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipDecisionDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		count++
		return nil
	})
	return count, err
}

func customRuntimeOverBudget(customFiles int, runtimeFiles int) bool {
	if customFiles == 0 || runtimeFiles < 10 {
		return false
	}
	return customFiles*10 > runtimeFiles
}

func isAllowedServerEntrypoint(moduleDir string, text string) bool {
	if strings.Contains(text, "base.RunModuleRuntime(") || strings.Contains(text, "base.RunBootstrappedModule(") {
		return true
	}
	return !isModulesDirectoryModule(moduleDir) &&
		strings.Contains(text, "base.NewApp") &&
		strings.Contains(text, ".Register(") &&
		strings.Contains(text, ".UseHTTPServer(") &&
		strings.Contains(text, ".Run()")
}

func isAllowedBaseModuleFile(rel string) bool {
	name := filepath.Base(rel)
	if strings.HasSuffix(name, ".gen.go") ||
		strings.HasSuffix(name, "_gen.go") ||
		strings.HasSuffix(name, "_test.go") {
		return true
	}
	switch name {
	case "resource_definition.go", "module.go":
		return true
	}
	if strings.Contains(rel, "/internal/config/") ||
		strings.HasPrefix(rel, "internal/config/") {
		return true
	}
	if rel == "cmd/permission-manifest/main.go" {
		return true
	}
	return false
}

func isModulesDirectoryModule(moduleDir string) bool {
	root := repositoryRootForModule(moduleDir)
	rel, err := filepath.Rel(root, moduleDir)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	return strings.HasPrefix(rel, "modules/")
}

func shouldSkipDecisionDir(path, name string) bool {
	switch name {
	case ".git", "docs", "migrations", "node_modules", "vendor":
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		return true
	}
	return false
}

func repositoryRootForModule(moduleDir string) string {
	clean := filepath.Clean(moduleDir)
	for {
		if _, err := os.Stat(filepath.Join(clean, "go.work")); err == nil {
			return clean
		}
		if _, err := os.Stat(filepath.Join(clean, "decisions")); err == nil {
			return clean
		}
		parent := filepath.Dir(clean)
		if parent == clean {
			return moduleDir
		}
		clean = parent
	}
}

func moduleNameFromDir(moduleDir string) string {
	name := strings.TrimSpace(filepath.Base(filepath.Clean(moduleDir)))
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "root"
	}
	return name
}

func decisionModuleName(moduleDir string) (string, *basevalidation.Violation) {
	root := repositoryRootForModule(moduleDir)
	if !samePath(moduleDir, root) || !moduleDirHasBaseDocs(moduleDir) {
		return moduleNameFromDir(moduleDir), nil
	}
	marker := filepath.Join(root, ".monkgen-module-name")
	data, err := os.ReadFile(marker)
	if err != nil {
		return "", &basevalidation.Violation{
			File: ".monkgen-module-name", Code: basevalidation.CodeDecisionMissing,
			Message: "repository root decision identity is missing or unreadable",
		}
	}
	name := strings.TrimSpace(string(data))
	if !validModuleIdentity(name) || string(data) != name+"\n" {
		return "", &basevalidation.Violation{
			File: ".monkgen-module-name", Code: basevalidation.CodeDecisionMissing,
			Message: "repository root decision identity must be one lowercase kebab-case line of at most 80 bytes",
		}
	}
	return name, nil
}

func samePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	return leftErr == nil && rightErr == nil && filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

func validModuleIdentity(name string) bool {
	if name == "" || len(name) > 80 {
		return false
	}
	for _, segment := range strings.Split(name, "-") {
		if segment == "" {
			return false
		}
		for _, character := range segment {
			if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' {
				continue
			}
			return false
		}
	}
	return true
}

func firstN(values []string, n int) []string {
	if len(values) <= n {
		return values
	}
	return values[:n]
}

func validateOpenAPIArtifacts(moduleDir string, resources []basemetadata.ResourceDefinition) ([]swaggercontract.Violation, error) {
	if len(resources) == 0 {
		return nil, nil
	}
	var violations []swaggercontract.Violation
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipContractDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".json") && !strings.HasSuffix(rel, ".yaml") {
			return nil
		}
		if !swaggercontract.ArtifactPath(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		violations = append(violations, swaggercontract.ValidateDocumentResources(rel, data, resources)...)
		return nil
	})
	return violations, err
}

func filterExposedResources(moduleDir string, resources []basemetadata.ResourceDefinition) ([]basemetadata.ResourceDefinition, error) {
	exposed, err := discoverExposedListPaths(moduleDir)
	if err != nil {
		return nil, err
	}
	if len(exposed) == 0 {
		return resources, nil
	}
	out := make([]basemetadata.ResourceDefinition, 0, len(resources))
	for _, resource := range resources {
		if _, ok := exposed[resourceListPath(resource)]; ok {
			out = append(out, resource)
		}
	}
	return out, nil
}

func discoverExposedListPaths(moduleDir string) (map[string]struct{}, error) {
	paths := map[string]struct{}{}
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipContractDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.Contains(rel, "internal/api/httpapi") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, path := range basePathLiterals(string(data)) {
			paths[path] = struct{}{}
		}
		for _, path := range swaggerListRouteLiterals(string(data)) {
			paths[path] = struct{}{}
		}
		return nil
	})
	return paths, err
}

func discoverResourceDefinitions(moduleDir string) ([]basemetadata.ResourceDefinition, error) {
	var resources []basemetadata.ResourceDefinition
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir && shouldSkipContractDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if name != "resource_definition.go" && name != "resource_definition.gen.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		resource, ok := parseResourceDefinitionSource(data)
		if ok {
			resources = append(resources, resource)
		}
		return nil
	})
	return resources, err
}

func parseResourceDefinitionSource(data []byte) (basemetadata.ResourceDefinition, bool) {
	text := string(data)
	name := firstStringLiteral(text, `Name:\s*"([^"]+)"`)
	table := firstStringLiteral(text, `TableName:\s*"([^"]+)"`)
	if table == "" {
		table = firstStringLiteral(text, `const\s+TableName\s*=\s*"([^"]+)"`)
	}
	primaryKey := firstStringLiteral(text, `PrimaryKey:\s*"([^"]+)"`)
	fields := parseFieldDefinitions(text)
	if name == "" || len(fields) == 0 {
		return basemetadata.ResourceDefinition{}, false
	}
	return basemetadata.ResourceDefinition{
		Name:       pluralizeLower(name),
		TableName:  table,
		PrimaryKey: primaryKey,
		Fields:     fields,
	}, true
}

func resourceListPath(resource basemetadata.ResourceDefinition) string {
	if table := strings.TrimSpace(resource.TableName); table != "" {
		if strings.HasPrefix(table, "/") {
			return table
		}
		return "/v1/" + strings.ReplaceAll(table, "_", "-")
	}
	name := strings.TrimSpace(resource.Name)
	if strings.HasPrefix(name, "/") {
		return name
	}
	return "/v1/" + name
}

func parseFieldDefinitions(text string) map[string]basemetadata.FieldDefinition {
	fields := map[string]basemetadata.FieldDefinition{}
	fieldBlockPattern := regexp.MustCompile(`(?s)"([^"]+)"\s*:\s*\{([^{}]*)\}`)
	for _, match := range fieldBlockPattern.FindAllStringSubmatch(text, -1) {
		key := match[1]
		block := match[2]
		jsonName := firstStringLiteral(block, `JSONName:\s*"([^"]+)"`)
		if jsonName == "" {
			continue
		}
		fields[key] = basemetadata.FieldDefinition{
			JSONName:     jsonName,
			Responseable: boolLiteral(block, "Responseable"),
			Selectable:   boolLiteral(block, "Selectable"),
			Sensitive:    boolLiteral(block, "Sensitive"),
		}
	}
	return fields
}

func defaultModuleDir(moduleDir string) string {
	if moduleDir == "" {
		return "."
	}
	return moduleDir
}

func firstStringLiteral(text string, pattern string) string {
	re := regexp.MustCompile(pattern)
	match := re.FindStringSubmatch(text)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func boolLiteral(text string, name string) bool {
	re := regexp.MustCompile(name + `:\s*(true|false)`)
	match := re.FindStringSubmatch(text)
	return len(match) == 2 && match[1] == "true"
}

func pluralizeLower(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, "/") {
		return name
	}
	lower := strings.ToLower(name[:1]) + name[1:]
	if strings.HasSuffix(lower, "s") {
		return lower
	}
	if strings.HasSuffix(lower, "y") && len(lower) > 1 {
		return strings.TrimSuffix(lower, "y") + "ies"
	}
	return lower + "s"
}

func basePathLiterals(text string) []string {
	return stringMatches(text, `BasePath:\s*"([^"]+)"`)
}

func swaggerListRouteLiterals(text string) []string {
	matches := stringMatches(text, `@Router\s+(/[^\s{]+)\s+\[get\]`)
	out := make([]string, 0, len(matches))
	for _, path := range matches {
		if strings.Contains(path, "{") {
			continue
		}
		out = append(out, path)
	}
	return out
}

func stringMatches(text string, pattern string) []string {
	re := regexp.MustCompile(pattern)
	raw := re.FindAllStringSubmatch(text, -1)
	out := make([]string, 0, len(raw))
	for _, match := range raw {
		if len(match) >= 2 {
			out = append(out, strings.TrimSpace(match[1]))
		}
	}
	return out
}

func shouldSkipContractDir(path, name string) bool {
	switch name {
	case ".git", "node_modules", "vendor":
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		return true
	}
	return false
}

func boundaryViolationsToValidationViolations(violations []boundary.Violation) []basevalidation.Violation {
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

func swaggerViolationsToValidationViolations(violations []swaggercontract.Violation) []basevalidation.Violation {
	out := make([]basevalidation.Violation, 0, len(violations))
	for _, violation := range violations {
		out = append(out, basevalidation.Violation{
			File:    violation.File,
			Code:    violation.Code,
			Message: violation.Message,
		})
	}
	return out
}

func dedupeSwaggerViolations(violations []swaggercontract.Violation) []swaggercontract.Violation {
	seen := map[string]struct{}{}
	out := make([]swaggercontract.Violation, 0, len(violations))
	for _, violation := range violations {
		key := violation.File + "\x00" + violation.Code + "\x00" + violation.Message
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, violation)
	}
	return out
}

func migrationMetadataErrorsToValidationViolations(errs []migration.ValidationError) []basevalidation.Violation {
	out := make([]basevalidation.Violation, 0, len(errs))
	for _, validationErr := range errs {
		out = append(out, basevalidation.Violation{
			File:    filepath.ToSlash(filepath.Join("migration", validationErr.File)),
			Code:    basevalidation.CodeMigrationPolicy,
			Message: validationErr.Message,
		})
	}
	return out
}

func compactWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func anyStringContains(s string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}
