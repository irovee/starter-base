package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteRepositoryFileEmitsExplicitDefaultSort(t *testing.T) {
	dir := t.TempDir()
	if err := writeRepositoryFile(dir, "sample", "Document", "TableName", []fieldInfo{{Column: "id"}, {Column: "updated_at"}}); err != nil {
		t.Fatalf("write repository file: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "domain_repository.gen.go"))
	if err != nil {
		t.Fatalf("read repository file: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"DefaultSort: []query.Sort[FilterField]{",
		`{Field: FilterField("id"), Desc: true}`,
		"OptimisticLock: repository.OptimisticLockConfig{",
		"Enabled: true",
		`Column:  "updated_at"`,
		"FilterField",
		"repository.Spec[Document, string, FilterField]",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in generated repository:\n%s", want, text)
		}
	}
	if strings.Contains(text, `FilterField("created_at")`) {
		t.Fatalf("UUIDv7 repositories must not add created_at to default sort:\n%s", text)
	}
	for _, forbidden := range []string{
		"SearchField",
		"NewRepositoryFromSpec(",
		"panic(",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("generated repository contains forbidden %q:\n%s", forbidden, text)
		}
	}
}

func TestWriteRepositoryFileOmitsOptimisticLockWithoutUpdatedAt(t *testing.T) {
	dir := t.TempDir()
	if err := writeRepositoryFile(dir, "sample", "Document", "TableName", []fieldInfo{{Column: "id"}}); err != nil {
		t.Fatalf("write repository file: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "domain_repository.gen.go"))
	if err != nil {
		t.Fatalf("read repository file: %v", err)
	}
	if strings.Contains(string(body), "OptimisticLock: repository.OptimisticLockConfig{") {
		t.Fatalf("did not expect optimistic lock in generated repository:\n%s", string(body))
	}
}

func TestWriteRepositorySpecTestFileValidatesContract(t *testing.T) {
	dir := t.TempDir()
	if err := writeRepositorySpecTestFile(dir, "sample"); err != nil {
		t.Fatalf("write repository spec test file: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "repository_spec.gen_test.go"))
	if err != nil {
		t.Fatalf("read repository spec test file: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"func TestRepositorySpecContract(t *testing.T)",
		"basecontract.TestRepositoryContract(t, func() error {",
		"return repository.ValidateSpecContract(RepositorySpec)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in generated repository spec test:\n%s", want, text)
		}
	}
}
