package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/irovee/starter-base/generated"
	"github.com/irovee/starter-base/swaggercontract"
	basevalidation "github.com/irovee/starter-base/validation"
)

func validateCompatibility(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return err
	}
	violations, err := compatibilityViolations(absModuleDir)
	if err != nil {
		return err
	}
	report := newValidationReport("compatibility", absModuleDir, violations)
	if err := emitValidationReport(report, jsonOutput, fmt.Sprintf("compatibility validation passed: %s", absModuleDir)); err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	return fmt.Errorf("compatibility validation failed: %d violation(s)", len(violations))
}

func compatibilityViolations(moduleDir string) ([]productionViolation, error) {
	var violations []productionViolation
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleDir {
				name := d.Name()
				if name == ".git" || name == "vendor" || name == "node_modules" {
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
			return err
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if name == "search_field.gen.go" {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatLegacySearchFieldFile, "generated search_field.gen.go is no longer supported"))
			return nil
		}
		if !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".yaml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		if strings.TrimSpace(text) == "" && strings.HasSuffix(name, ".go") {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatEmptyGoFile, "empty Go file is not a valid base artifact"))
		}
		if strings.HasSuffix(name, ".go") && containsGoIdentifier(data, "SearchField") {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatLegacySearchField, "use FilterField as the generated query key"))
		}
		if strings.HasSuffix(name, ".go") && strings.Contains(text, "NewRepositoryFromSpec(") {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatUncheckedRepositoryConstructor, "use NewRepositoryFromSpecChecked and return the error"))
		}
		if rel == "internal/api/httpapi/crud_routes.gen.go" && (strings.Contains(text, "NewCRUDUseCase(") || strings.Contains(text, "CRUDUseCaseConfig[")) {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatGeneratedCRUDRouteUsecase, "generated CRUD routes must use httpx.NewCRUDDomainResource directly instead of rebuilding CRUD use cases"))
		}
		if swaggercontract.ArtifactPath(rel) {
			for _, violation := range swaggercontract.ValidateArtifact(rel, data) {
				violations = append(violations, compatibilityViolation(violation.File, violation.Code, violation.Message))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	violations = append(violations, generatedContractViolations(moduleDir)...)
	violations = append(violations, documentationContractViolations(moduleDir)...)
	return violations, nil
}

func containsGoIdentifier(source []byte, identifier string) bool {
	fileSet := token.NewFileSet()
	file := fileSet.AddFile("compatibility.go", fileSet.Base(), len(source))
	var lexer scanner.Scanner
	lexer.Init(file, source, nil, scanner.ScanComments)
	for {
		_, tok, literal := lexer.Scan()
		if tok == token.EOF {
			return false
		}
		if tok == token.IDENT && literal == identifier {
			return true
		}
	}
}

func generatedContractViolations(moduleDir string) []productionViolation {
	var violations []productionViolation
	health, err := collectProductionGradeHealth(moduleDir)
	if err != nil {
		return []productionViolation{compatibilityViolation(".", basevalidation.CodeCompatHealthScanFailed, err.Error())}
	}
	if health.ResourceDefinitions != health.ResourceContractTests {
		violations = append(violations, compatibilityViolation("internal/domain", basevalidation.CodeCompatResourceContractTests, fmt.Sprintf("resource definitions (%d) must match resource contract tests (%d)", health.ResourceDefinitions, health.ResourceContractTests)))
	}
	if health.RepositorySpecs != health.RepositoryContractTests {
		violations = append(violations, compatibilityViolation("internal/domain", basevalidation.CodeCompatRepositoryContractTests, fmt.Sprintf("repository specs (%d) must match repository contract tests (%d)", health.RepositorySpecs, health.RepositoryContractTests)))
	}
	if health.ResourceDefinitions > 0 {
		manifestViolations, err := generated.ValidateManifest(moduleDir)
		if err != nil {
			violations = append(violations, compatibilityViolation(generated.ManifestFile, basevalidation.CodeCompatGeneratedManifestError, err.Error()))
		}
		for _, violation := range manifestViolations {
			violations = append(violations, compatibilityViolation(violation.File, violation.Code, violation.Message))
		}
	}
	return violations
}

func documentationContractViolations(moduleDir string) []productionViolation {
	required := []string{
		"docs/base/README.md",
		"docs/base/ARCHITECTURE.md",
		"docs/base/CONTRACTS.md",
		"docs/base/AI_GUIDE.md",
		"docs/base/EXTENSION_RULES.md",
		"docs/base/PRODUCTION_CHECKLIST.md",
		"docs/base/DECISIONS.md",
	}
	var violations []productionViolation
	for _, rel := range required {
		if _, err := os.Stat(filepath.Join(moduleDir, rel)); err != nil && moduleDirHasBaseDocs(moduleDir) {
			violations = append(violations, compatibilityViolation(rel, basevalidation.CodeCompatBaseDocMissing, "required base production documentation is missing"))
		}
	}
	return violations
}

func compatibilityViolation(file string, code string, message string) productionViolation {
	return productionViolation{
		File:    filepath.ToSlash(file),
		Code:    code,
		Message: message,
	}
}
