package baseconfig

import (
	"testing"
	"time"
)

func TestLoadStrictConfigReportsMissingRequiredAndRedactsSecrets(t *testing.T) {
	// CWR-101: sensitive configuration values are represented only by their redacted form in diagnostic reports.
	report := Load(MapSource{"TOKEN": "secret"}, []Field{
		{Key: "DSN", Required: true},
		{Key: "TOKEN", Required: true, Sensitive: true},
	})
	if report.Err() == nil {
		t.Fatal("expected missing required config error")
	}
	if len(report.Values) != 1 || report.Values[0].Redacted != "****" {
		t.Fatalf("expected redacted token, got %#v", report)
	}
}

func TestLoadStrictConfigParsesDefaults(t *testing.T) {
	report := Load(MapSource{}, []Field{
		Duration("TIMEOUT", "5s"),
		Bool("ENABLED", "true"),
		Int("LIMIT", "10"),
	})
	if err := report.Err(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	if report.Values[0].Value != 5*time.Second || report.Values[1].Value != true || report.Values[2].Value != 10 {
		t.Fatalf("unexpected parsed values: %#v", report.Values)
	}
}

func TestConfigFieldConstructorsBuildStrictContract(t *testing.T) {
	report := Load(MapSource{
		"DSN":    "postgres://user:pass@localhost/db",
		"SECRET": "top-secret",
	}, []Field{
		RequiredString("DSN"),
		OptionalString("MODE", "release"),
		SensitiveString("SECRET", true),
	})
	if err := report.Err(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	if report.Values[1].Value != "release" {
		t.Fatalf("expected default mode, got %#v", report.Values)
	}
	if report.Values[2].Redacted != "****" {
		t.Fatalf("expected secret redaction, got %#v", report.Values[2])
	}
}

func TestLoadWithProfileRejectsInsecureDefaultInProduction(t *testing.T) {
	report := LoadWithProfile(MapSource{}, ProfileProduction, []Field{
		InsecureDefaultString("JWT_SECRET", "dev-secret"),
	})
	if err := report.Err(); err == nil {
		t.Fatal("expected production insecure default error")
	}
}

func TestLoadWithProfileAllowsInsecureDefaultOutsideProduction(t *testing.T) {
	report := LoadWithProfile(MapSource{}, ProfileDevelopment, []Field{
		InsecureDefaultString("JWT_SECRET", "dev-secret"),
	})
	if err := report.Err(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(report.Values) != 1 || report.Values[0].Value != "dev-secret" {
		t.Fatalf("expected dev default, got %#v", report.Values)
	}
}
