package boundary

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateModuleRejectsRuntimeToolingImport(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "internal/api/handler.go", `package api

import "github.com/irovee/starter-base/generated"

var _ = generated.ValidateModule
`)

	violations, err := ValidateModule(Options{ModuleDir: dir})
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != "runtime_import_boundary" {
		t.Fatalf("unexpected violations: %#v", violations)
	}
}

func TestValidateModuleRejectsAnyBaseCommandImport(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "internal/api/handler.go", `package api

import "github.com/irovee/starter-base/cmd/genensure"

var _ = genensure.Run
`)

	violations, err := ValidateModule(Options{ModuleDir: dir})
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != "runtime_import_boundary" {
		t.Fatalf("unexpected violations: %#v", violations)
	}
}

func TestValidateModuleAllowsToolingImportInTests(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "internal/api/handler_test.go", `package api

import "github.com/irovee/starter-base/generated"

var _ = generated.ValidateModule
`)

	violations, err := ValidateModule(Options{ModuleDir: dir})
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("unexpected violations: %#v", violations)
	}
}

func TestValidateModuleRejectsCrossModuleInternalImport(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module github.com/yourorg/school\n\ngo 1.23\n")
	writeFile(t, dir, "internal/api/handler.go", `package api

import "github.com/yourorg/pebblemonk-shopping/internal/usecase"

var _ usecase.CartCommandUseCase
`)

	violations, err := ValidateModule(Options{ModuleDir: dir})
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(violations) != 1 || violations[0].Code != "module_internal_import_boundary" {
		t.Fatalf("unexpected violations: %#v", violations)
	}
}

func TestValidateModuleAllowsSameModuleInternalImport(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module github.com/yourorg/school\n\ngo 1.23\n")
	writeFile(t, dir, "cmd/server/main.go", `package main

import "github.com/yourorg/school/internal/bootstrap"

var _ = bootstrap.Run
`)

	violations, err := ValidateModule(Options{ModuleDir: dir})
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("unexpected violations: %#v", violations)
	}
}

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}
