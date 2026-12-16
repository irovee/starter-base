// Package generated validates generated artifacts without depending on monkgen's
// command-line entrypoints.
package generated

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Violation describes one generated artifact mismatch between a source module
// and the same module after regeneration.
type Violation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DriftViolations compares generated artifacts in originalDir and generatedDir.
// The caller is responsible for preparing generatedDir, usually by copying the
// module and running monkgen generate in that copy.
//
// AI-MAINTENANCE-NOTE:
// This function reports drift only. It must not repair the caller's working
// tree or rewrite generated files.
func DriftViolations(originalDir string, generatedDir string) ([]Violation, error) {
	paths, err := ArtifactPaths(originalDir, generatedDir)
	if err != nil {
		return nil, err
	}
	violations := []Violation{}
	for _, rel := range paths {
		originalPath := filepath.Join(originalDir, rel)
		generatedPath := filepath.Join(generatedDir, rel)
		originalData, originalErr := os.ReadFile(originalPath)
		generatedData, generatedErr := os.ReadFile(generatedPath)
		switch {
		case os.IsNotExist(originalErr) && generatedErr == nil:
			violations = append(violations, violation(rel, CodeFileMissing, "generated file is missing; run monkgen generate"))
		case originalErr == nil && os.IsNotExist(generatedErr):
			violations = append(violations, violation(rel, CodeFileExtra, "generated file is no longer produced; remove stale generated artifact"))
		case originalErr != nil:
			return nil, originalErr
		case generatedErr != nil:
			return nil, generatedErr
		case string(originalData) != string(generatedData):
			violations = append(violations, violation(rel, CodeFileStale, "generated file is stale; run monkgen generate"))
		}
	}
	return violations, nil
}

// ArtifactPaths returns the union of generated artifact paths found under the
// compared roots.
//
// Extension:
//   - When adding a new generated artifact kind, update IsArtifact, manifest
//     validation, and idempotency validation together.
func ArtifactPaths(originalDir string, generatedDir string) ([]string, error) {
	seen := map[string]struct{}{}
	for _, root := range []string{originalDir, generatedDir} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if isInactiveArtifactDirectory(root, path, d.Name()) {
					return filepath.SkipDir
				}
				if path != root {
					if _, statErr := os.Stat(filepath.Join(path, "go.mod")); statErr == nil {
						return filepath.SkipDir
					} else if !os.IsNotExist(statErr) {
						return statErr
					}
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if IsArtifact(rel) && !isAuthoredMigration(path, rel) {
				seen[filepath.ToSlash(rel)] = struct{}{}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	paths := make([]string, 0, len(seen))
	for rel := range seen {
		paths = append(paths, filepath.FromSlash(rel))
	}
	sort.Strings(paths)
	return paths, nil
}

func isInactiveArtifactDirectory(root, path, name string) bool {
	switch name {
	case ".git", "docs", "node_modules", "vendor":
		return true
	}
	rel, err := filepath.Rel(root, path)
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

func isAuthoredMigration(path, rel string) bool {
	rel = filepath.ToSlash(rel)
	if !strings.HasPrefix(rel, "migrations/") {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), "-- base:authored-migration")
}

// IsArtifact reports whether rel is a generated artifact managed by monkgen.
//
// Specification-as-code:
//   - This is the central generated-file ownership predicate for drift and
//     manifest checks.
func IsArtifact(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "modules/") {
		return false
	}
	base := filepath.Base(rel)
	if strings.HasSuffix(base, ".gen.go") || strings.HasSuffix(base, ".gen_test.go") {
		return true
	}
	if strings.HasPrefix(rel, "internal/api/httpapi/handlers/") && strings.HasSuffix(base, ".swagger.gen.go") {
		return true
	}
	if strings.HasPrefix(rel, "migrations/") && (strings.HasSuffix(base, ".up.sql") || strings.HasSuffix(base, ".down.sql")) {
		return true
	}
	return false
}

func violation(file string, code string, message string) Violation {
	return Violation{
		File:    filepath.ToSlash(file),
		Code:    code,
		Message: message,
	}
}
