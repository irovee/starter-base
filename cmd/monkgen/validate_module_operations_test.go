package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	basevalidation "github.com/irovee/starter-base/validation"
)

func TestModuleOperationsValidationAcceptsCompleteInventory(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{
		"current": true,
		"legacy":  false,
	}, `version: v1
kind: module_operations_adoption
modules:
  - name: current
    status: conformant
  - name: legacy
    status: legacy_adapter
    owner: legacy-team
    reason: migration remains in progress
    review_by: "2027-03-31"
    exit_criteria: publish the operational descriptor
`)

	report, err := moduleOperationsValidationReportAt(repositoryRoot, "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("expected no violations, got %#v", report.Violations)
	}
}

func TestModuleOperationsValidationRejectsMissingAndStaleEntries(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{"present": false}, `version: v1
kind: module_operations_adoption
modules:
  - name: stale
    status: not_applicable
    owner: platform-team
    reason: fixture
`)

	report, err := moduleOperationsValidationReportAt(repositoryRoot, "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	assertModuleOperationsCodes(t, report.Violations,
		basevalidation.CodeModuleOperationsInventoryMissing,
		basevalidation.CodeModuleOperationsInventoryStale,
	)
}

func TestModuleOperationsValidationRejectsProviderStatusMismatch(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{
		"missing-provider": false,
		"untracked":        true,
	}, `version: v1
kind: module_operations_adoption
modules:
  - name: missing-provider
    status: conformant
  - name: untracked
    status: legacy_adapter
    owner: legacy-team
    reason: migration remains in progress
    review_by: "2027-03-31"
    exit_criteria: publish the operational descriptor
`)

	report, err := moduleOperationsValidationReportAt(repositoryRoot, "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	assertModuleOperationsCodes(t, report.Violations,
		basevalidation.CodeModuleOperationsProviderMissing,
		basevalidation.CodeModuleOperationsProviderUntracked,
	)
}

func TestModuleOperationsValidationRejectsInvalidAndExpiredExceptions(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{
		"expired": false,
		"invalid": false,
	}, `version: v1
kind: module_operations_adoption
modules:
  - name: expired
    status: legacy_adapter
    owner: legacy-team
    reason: migration remains in progress
    review_by: "2026-08-01"
    exit_criteria: publish the operational descriptor
  - name: invalid
    status: legacy_adapter
`)

	report, err := moduleOperationsValidationReportAt(repositoryRoot, "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	assertModuleOperationsCodes(t, report.Violations,
		basevalidation.CodeModuleOperationsExceptionExpired,
		basevalidation.CodeModuleOperationsExceptionInvalid,
	)
}

func TestModuleOperationsValidationRejectsOrphanCronKey(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{
		"current": true,
	}, `version: v1
kind: module_operations_adoption
modules:
  - name: current
    status: conformant
`)
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "modules", "current", "module.go"), "package fixture\n\ntype Module struct{}\n\nfunc (Module) OperationalDescriptor() int {\n\t_ = map[string]string{\"Key\": \"current.queue.drain\"}\n\treturn 0\n}\n")
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "modules", "current", "config.env.yaml"), "module: current\nenv:\n  - {name: CURRENT_ROGUE_TIMER_CRON, kind: config}\n")

	report, err := moduleOperationsValidationReportAt(filepath.Join(repositoryRoot, "modules", "current"), "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	assertModuleOperationsCodes(t, report.Violations,
		basevalidation.CodeModuleOperationsCronBypass,
	)
}

func TestModuleOperationsValidationAcceptsDeclaredCronPrefix(t *testing.T) {
	repositoryRoot := newModuleOperationsFixture(t, map[string]bool{
		"current": true,
	}, `version: v1
kind: module_operations_adoption
modules:
  - name: current
    status: conformant
`)
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "modules", "current", "module.go"), "package fixture\n\ntype Module struct{}\n\nfunc (Module) OperationalDescriptor() int {\n\t_ = struct {\n\t\tKey      string\n\t\tSchedule *struct{}\n\t}{Key: \"current.queue.drain\", Schedule: &struct{}{}}\n\treturn 0\n}\n")
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "modules", "current", "config.env.yaml"), "module: current\nenv:\n  - {name: CURRENT_QUEUE_DRAIN_CRON, kind: config}\n")

	report, err := moduleOperationsValidationReportAt(filepath.Join(repositoryRoot, "modules", "current"), "", time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, violation := range report.Violations {
		if violation.Code == basevalidation.CodeModuleOperationsCronBypass {
			t.Fatalf("expected no cron bypass violation, got %#v", violation)
		}
	}
}

func newModuleOperationsFixture(t *testing.T, modules map[string]bool, inventory string) string {
	t.Helper()
	repositoryRoot := t.TempDir()
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "go.work"), "go 1.22\n")
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "architecture", "base", "module_operations_adoption.yaml"), inventory)
	writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "architecture", "base", "operational_table_adoption.yaml"), "version: v2\nkind: operational_table_adoption\ntables: []\n")
	for name, provider := range modules {
		source := "package fixture\n\ntype Module struct{}\n"
		if provider {
			source += "\nfunc (Module) OperationalDescriptor() int { return 0 }\n"
		}
		writeModuleOperationsFixtureFile(t, filepath.Join(repositoryRoot, "modules", name, "module.go"), source)
	}
	return repositoryRoot
}

func writeModuleOperationsFixtureFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertModuleOperationsCodes(t *testing.T, violations []basevalidation.Violation, expected ...string) {
	t.Helper()
	codes := make(map[string]bool, len(violations))
	for _, violation := range violations {
		codes[violation.Code] = true
	}
	for _, code := range expected {
		if !codes[code] {
			t.Errorf("expected violation code %q, got %#v", code, violations)
		}
	}
}
