package generated

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteManifestRecordsGeneratedArtifacts(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", generatedHeader("comment"))

	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	manifest, err := ReadManifest(dir)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if manifest.Version != ManifestVersion || manifest.Generator != GeneratorName || manifest.GeneratorVersion != GeneratorVersion {
		t.Fatalf("unexpected manifest header: %#v", manifest)
	}
	if len(manifest.Files) != 1 || manifest.Files[0].Path != "internal/domain/comment/mapper.gen.go" || manifest.Files[0].SHA256 == "" {
		t.Fatalf("unexpected manifest files: %#v", manifest.Files)
	}
}

func TestValidateManifestDetectsStaleArtifact(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", generatedHeader("comment")+"const Version = 1\n")
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", generatedHeader("comment")+"const Version = 2\n")

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != CodeManifestDrift {
		t.Fatalf("expected manifest drift, got %#v", violations)
	}
}

func TestValidateManifestRejectsSwaggerConflictCopy(t *testing.T) {
	dir := t.TempDir()
	canonical := "internal/api/httpapi/handlers/routes.swagger.gen.go"
	writeGeneratedTestFile(t, dir, canonical, generatedHeader("handlers"))
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	conflictCopy := "internal/api/httpapi/handlers/routes (1).swagger.gen.go"
	writeGeneratedTestFile(t, dir, conflictCopy, generatedHeader("handlers"))

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeManifestUntrackedFile) {
		t.Fatalf("expected untracked conflict-copy violation, got %#v", violations)
	}
}

func TestValidateManifestDetectsMissingManifest(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", "package comment\n")

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != CodeManifestMissing {
		t.Fatalf("expected missing manifest, got %#v", violations)
	}
}

func TestValidateManifestIgnoresInactiveRepositoryTrees(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", generatedHeader("comment"))
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeGeneratedTestFile(t, dir, filepath.Join(inactive, "legacy", "mapper.gen.go"), generatedHeader("legacy"))
	}

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("inactive repository trees produced manifest violations: %#v", violations)
	}
}

func TestValidateManifestStillGovernsNestedArchivePackageOwnership(t *testing.T) {
	dir := t.TempDir()
	generatedPath := "active/archive/mapper.gen.go"
	writeGeneratedTestFile(t, dir, generatedPath, generatedHeader("archive"))
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	writeGeneratedTestFile(t, dir, "active/archive/mapper.go", "package archive\n")

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeArtifactOwnership) {
		t.Fatalf("nested active archive package escaped ownership validation: %#v", violations)
	}
}

func TestValidateManifestRejectsInvalidSchema(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", generatedHeader("comment"))
	writeGeneratedTestFile(t, dir, ManifestFile, `{
  "version": 1,
  "generator": "monkgen",
  "generator_version": "base.v1",
  "files": [
    {"path":"internal/domain/comment/mapper.gen.go","sha256":"bad","size":1},
    {"path":"internal/domain/comment/mapper.gen.go","sha256":"bad","size":1}
  ]
}`)

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeManifestSchema) || !hasGeneratedViolation(violations, CodeManifestDuplicateFile) {
		t.Fatalf("expected schema and duplicate violations, got %#v", violations)
	}
}

func TestValidateManifestRejectsMissingGeneratedHeader(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/mapper.gen.go", "package comment\n")
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeHeaderMissing) {
		t.Fatalf("expected generated header violation, got %#v", violations)
	}
}

func TestValidateManifestRejectsAuthoredDuplicateForGeneratedRole(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/entity.gen.go", generatedHeader("comment"))
	writeGeneratedTestFile(t, dir, "internal/domain/comment/entity.go", "package comment\n")
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeArtifactOwnership) {
		t.Fatalf("expected generated artifact ownership violation, got %#v", violations)
	}
}

func TestValidateManifestRejectsAuthoredDuplicateForGeneratedTenantSetter(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/tenant.gen.go", generatedHeader("comment"))
	writeGeneratedTestFile(t, dir, "internal/domain/comment/tenant.go", "package comment\n")
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if !hasGeneratedViolation(violations, CodeArtifactOwnership) {
		t.Fatalf("expected generated artifact ownership violation, got %#v", violations)
	}
}

func TestValidateManifestAllowsResourceDefinitionSourceBesideGeneratedProjection(t *testing.T) {
	dir := t.TempDir()
	writeGeneratedTestFile(t, dir, "internal/domain/comment/resource_definition.gen.go", generatedHeader("comment"))
	writeGeneratedTestFile(t, dir, "internal/domain/comment/resource_definition.go", "package comment\n")
	if err := WriteManifest(dir); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	violations, err := ValidateManifest(dir)
	if err != nil {
		t.Fatalf("validate manifest: %v", err)
	}
	if hasGeneratedViolation(violations, CodeArtifactOwnership) {
		t.Fatalf("unexpected generated artifact ownership violation: %#v", violations)
	}
}

func generatedHeader(pkg string) string {
	return "// Code generated by monkgen. DO NOT EDIT.\n// Generator: monkgen base.v1\npackage " + pkg + "\n"
}

func hasGeneratedViolation(violations []Violation, code string) bool {
	for _, violation := range violations {
		if violation.Code == code {
			return true
		}
	}
	return false
}

func writeGeneratedTestFile(t *testing.T, dir string, rel string, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
