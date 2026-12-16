package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateMigrationsForReportScansSQLWithoutMigrationsDirectory(t *testing.T) {
	moduleDir := t.TempDir()
	schemaDir := filepath.Join(moduleDir, "schema")
	if err := os.MkdirAll(schemaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(schemaDir, "baseline.sql"), []byte(`
CREATE FUNCTION forbidden_business_rule() RETURNS trigger AS $$
BEGIN
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
`), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := validateMigrationsForReport(moduleDir, "migrations", "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" || len(report.Violations) != 1 {
		t.Fatalf("expected hard-gate failure, got status=%s violations=%v", report.Status, report.Violations)
	}
}
