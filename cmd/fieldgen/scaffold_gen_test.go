package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteScaffoldsDoesNotCreateDomainServiceAlias(t *testing.T) {
	dir := t.TempDir()
	fields := []fieldInfo{
		{Name: "ID", Column: "id"},
		{Name: "Name", Column: "name"},
	}

	if err := writeScaffolds(dir, "github.com/yourorg/example", "widget", "Widget", fields, "", eavInfo{}); err != nil {
		t.Fatalf("write scaffolds: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "internal", "domain", "widget", "service.go")); !os.IsNotExist(err) {
		t.Fatalf("domain service alias should not be scaffolded, stat err=%v", err)
	}
	for _, path := range []string{
		filepath.Join(dir, "internal", "domain", "widget", "repository.go"),
		filepath.Join(dir, "internal", "repository", "postgres", "widget_repo.go"),
		filepath.Join(dir, "internal", "api", "httpapi", "handlers", "widget_handler.go"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected scaffold %s: %v", path, err)
		}
	}
}
