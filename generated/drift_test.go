package generated

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDriftViolationsDetectsStaleArtifact(t *testing.T) {
	original := t.TempDir()
	regenerated := t.TempDir()
	writeFile(t, original, "internal/domain/comment/mapper.gen.go", `package comment
const Version = "old"
`)
	writeFile(t, regenerated, "internal/domain/comment/mapper.gen.go", `package comment
const Version = "new"
`)

	violations, err := DriftViolations(original, regenerated)
	if err != nil {
		t.Fatalf("drift violations: %v", err)
	}
	assertViolationCode(t, violations, CodeFileStale)
}

func TestDriftViolationsDetectsMissingArtifact(t *testing.T) {
	original := t.TempDir()
	regenerated := t.TempDir()
	writeFile(t, regenerated, "internal/domain/comment/mapper.gen.go", `package comment`)

	violations, err := DriftViolations(original, regenerated)
	if err != nil {
		t.Fatalf("drift violations: %v", err)
	}
	assertViolationCode(t, violations, CodeFileMissing)
}

func TestDriftViolationsDetectsExtraArtifact(t *testing.T) {
	original := t.TempDir()
	regenerated := t.TempDir()
	writeFile(t, original, "internal/domain/comment/mapper.gen.go", `package comment`)

	violations, err := DriftViolations(original, regenerated)
	if err != nil {
		t.Fatalf("drift violations: %v", err)
	}
	assertViolationCode(t, violations, CodeFileExtra)
}

func TestDriftViolationsIgnoresNestedModules(t *testing.T) {
	original := t.TempDir()
	regenerated := t.TempDir()
	writeFile(t, original, "modules/auth/internal/domain/user/mapper.gen.go", `package user`)

	violations, err := DriftViolations(original, regenerated)
	if err != nil {
		t.Fatalf("drift violations: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected nested module artifacts ignored, got %#v", violations)
	}
}

func TestIsArtifactIncludesGeneratedContracts(t *testing.T) {
	cases := []string{
		"internal/domain/comment/mapper.gen.go",
		"internal/domain/comment/resource_definition.gen_test.go",
		"internal/api/httpapi/dto/comment_request.gen.go",
		"internal/api/httpapi/handlers/routes.swagger.gen.go",
		"migrations/000001_create_comments.up.sql",
		"migrations/000001_create_comments.down.sql",
	}
	for _, tc := range cases {
		if !IsArtifact(tc) {
			t.Fatalf("expected %s to be a generated artifact", tc)
		}
	}
}

func TestIsArtifactExcludesHandWrittenAndNestedModuleFiles(t *testing.T) {
	cases := []string{
		"internal/domain/comment/comment.go",
		"internal/domain/comment/generate.go",
		"internal/api/httpapi/dto/comment.go",
		"internal/api/httpapi/handlers/comment.go",
		"modules/auth/internal/domain/user/mapper.gen.go",
	}
	for _, tc := range cases {
		if IsArtifact(tc) {
			t.Fatalf("expected %s to be ignored", tc)
		}
	}
}

func TestArtifactPathsExcludesMarkedAuthoredMigration(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "migrations/000002_constraints.up.sql", "-- base:authored-migration\nALTER TABLE things ADD CONSTRAINT valid CHECK (id > 0);\n")

	paths, err := ArtifactPaths(dir, dir)
	if err != nil {
		t.Fatalf("artifact paths: %v", err)
	}
	if len(paths) != 0 {
		t.Fatalf("expected authored migration to be excluded, got %v", paths)
	}
}

func TestArtifactPathsExcludesOnlyInactiveRepositoryTrees(t *testing.T) {
	dir := t.TempDir()
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeFile(t, dir, filepath.Join(inactive, "legacy", "mapper.gen.go"), "package legacy\n")
	}
	writeFile(t, dir, "active/archive/mapper.gen.go", "package active\n")

	paths, err := ArtifactPaths(dir, dir)
	if err != nil {
		t.Fatalf("artifact paths: %v", err)
	}
	if len(paths) != 1 || filepath.ToSlash(paths[0]) != "active/archive/mapper.gen.go" {
		t.Fatalf("unexpected active artifact paths: %v", paths)
	}
}

func TestArtifactPathsExcludesIndependentNestedGoModules(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "internal/domain/entity.gen.go", GeneratedHeader+"\n// Generator: monkgen base.v1\npackage domain\n")
	writeFile(t, dir, "future-works/society/go.mod", "module example.com/society\n\ngo 1.23\n")
	writeFile(t, dir, "future-works/society/internal/domain/entity.gen.go", GeneratedHeader+"\n// Generator: monkgen base.v1\npackage domain\n")

	paths, err := ArtifactPaths(dir, dir)
	if err != nil {
		t.Fatalf("artifact paths: %v", err)
	}
	want := []string{filepath.FromSlash("internal/domain/entity.gen.go")}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("unexpected artifact paths: got %v want %v", paths, want)
	}
}

func writeFile(t *testing.T, dir string, name string, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir file dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}

func assertViolationCode(t *testing.T, violations []Violation, code string) {
	t.Helper()
	for _, violation := range violations {
		if violation.Code == code {
			return
		}
	}
	t.Fatalf("expected violation code %q, got %#v", code, violations)
}
