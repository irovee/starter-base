package staticcheck

import (
	"os"
	"path/filepath"
	"testing"
)

func writeStaticCheckFile(t *testing.T, dir string, name string, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir staticcheck file dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write staticcheck file: %v", err)
	}
}

func assertCode(t *testing.T, report Report, code string) {
	t.Helper()
	for _, violation := range report.Violations {
		if violation.Code == code {
			return
		}
	}
	t.Fatalf("expected violation code %q, got %#v", code, report.Violations)
}
