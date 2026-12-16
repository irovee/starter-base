package db

import "testing"

func TestOpenPostgresRejectsEmptyDSNWithHint(t *testing.T) {
	_, err := OpenPostgres("", false, "AUTH_DB_DSN is required")
	if err == nil {
		t.Fatal("expected missing DSN error")
	}
	if err.Error() != "AUTH_DB_DSN is required" {
		t.Fatalf("expected configured hint, got %q", err.Error())
	}
}

func TestOpenPostgresRejectsEmptyDSNWithDefaultHint(t *testing.T) {
	_, err := OpenPostgres("", false, "")
	if err == nil {
		t.Fatal("expected missing DSN error")
	}
	if err.Error() != "database DSN is required" {
		t.Fatalf("expected default hint, got %q", err.Error())
	}
}
