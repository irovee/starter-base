// Package boundary validates that runtime packages do not import generator-only
// or CI-only base packages.
package boundary

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	basevalidation "github.com/irovee/starter-base/validation"
)

type Violation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Options struct {
	ModuleDir string
}

func ValidateModule(opts Options) ([]Violation, error) {
	moduleDir := opts.ModuleDir
	if moduleDir == "" {
		moduleDir = "."
	}
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	modulePath, err := readModulePath(absModuleDir)
	if err != nil {
		return nil, err
	}
	var violations []Violation
	err = filepath.WalkDir(absModuleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != absModuleDir && shouldSkipDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(absModuleDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !runtimeSourcePath(rel, modulePath) {
			return nil
		}
		fileViolations, err := validateFile(path, rel, modulePath)
		if err != nil {
			return err
		}
		violations = append(violations, fileViolations...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return violations, nil
}

func validateFile(path, rel string, modulePath string) ([]Violation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var violations []Violation
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			importPath = strings.Trim(imp.Path.Value, `"`)
		}
		if forbiddenRuntimeImport(importPath) {
			violations = append(violations, Violation{
				File:    rel,
				Line:    fset.Position(imp.Pos()).Line,
				Code:    basevalidation.CodeRuntimeImportBoundary,
				Message: "runtime source must not import generator, contract, or validation tooling package " + importPath,
			})
		}
		if forbiddenCrossModuleInternalImport(importPath, modulePath) {
			violations = append(violations, Violation{
				File:    rel,
				Line:    fset.Position(imp.Pos()).Line,
				Code:    basevalidation.CodeModuleInternalImportBoundary,
				Message: "module runtime source must not import another module's internal package " + importPath,
			})
		}
	}
	return violations, nil
}

func readModulePath(moduleDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module ")), nil
		}
	}
	return "", nil
}

func runtimeSourcePath(rel string, modulePath string) bool {
	rel = filepath.ToSlash(rel)
	if modulePath == "github.com/irovee/starter-base" && baseOwnedToolingPath(rel) {
		return false
	}
	if strings.HasPrefix(rel, "cmd/") {
		return true
	}
	if strings.HasPrefix(rel, "internal/") {
		return true
	}
	if strings.HasPrefix(rel, "modules/base/cmd/") ||
		strings.HasPrefix(rel, "modules/base/generated/") ||
		strings.HasPrefix(rel, "modules/base/migration/") ||
		strings.HasPrefix(rel, "modules/base/production/") ||
		strings.HasPrefix(rel, "modules/base/swaggercontract/") ||
		strings.HasPrefix(rel, "modules/base/validation/") {
		return false
	}
	return strings.HasPrefix(rel, "modules/")
}

func baseOwnedToolingPath(rel string) bool {
	for _, prefix := range []string{
		"basecontract/",
		"cmd/",
		"generated/",
		"migration/",
		"production/",
		"swaggercontract/",
		"validation/",
	} {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

func forbiddenRuntimeImport(importPath string) bool {
	if strings.HasPrefix(importPath, "github.com/irovee/starter-base/cmd/") {
		return true
	}
	for _, forbidden := range []string{
		"/generated",
		"/migration",
		"/production",
		"/swaggercontract",
		"/validation",
	} {
		if strings.Contains(importPath, forbidden) {
			return true
		}
	}
	return false
}

func forbiddenCrossModuleInternalImport(importPath string, modulePath string) bool {
	if modulePath == "" || !strings.Contains(importPath, "/internal/") {
		return false
	}
	return !strings.HasPrefix(importPath, modulePath+"/internal/")
}

func shouldSkipDir(path, name string) bool {
	switch name {
	case ".git", "docs", "node_modules", "vendor":
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		return true
	}
	return false
}
