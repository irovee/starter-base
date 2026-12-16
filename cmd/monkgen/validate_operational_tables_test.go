package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOperationalTableAdoptionRequiresLegacyTableEntry(t *testing.T) {
	root := t.TempDir()
	writeOperationalFixture(t, filepath.Join(root, operationalTableAdoptionInventory), "version: v2\nkind: operational_table_adoption\ntables: []\n")
	writeOperationalFixture(t, filepath.Join(root, "modules", "payment", "migrations", "000001.up.sql"), "CREATE TABLE payment_event_outbox (id text primary key);\n")
	violations := validateOperationalTableAdoption(root, time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC))
	if len(violations) != 1 {
		t.Fatalf("expected one violation, got %#v", violations)
	}
}

func TestOperationalTableAdoptionAcceptsDocumentedLegacyTable(t *testing.T) {
	root := t.TempDir()
	writeOperationalFixture(t, filepath.Join(root, operationalTableAdoptionInventory), `version: v2
kind: operational_table_adoption
tables:
  - module: payment
    current_table: payment_event_outbox
    target_table: event_outbox
    disposition: legacy_compatibility_pending_cutover
    owner: payment-team
    review_by: "2027-03-31"
    exit_criteria: backfill reconcile rollback and certify cutover
    mapping: exact mapping
    backfill: additive backfill
    compatibility: reads only
    reconciliation: counts and digests
    rollback: canonical reconstruction
    deletion_criteria: owner certified expiry
`)
	writeOperationalFixture(t, filepath.Join(root, "modules", "payment", "migrations", "000001.up.sql"), "CREATE TABLE payment_event_outbox (id text primary key);\n")
	violations := validateOperationalTableAdoption(root, time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC))
	if len(violations) != 0 {
		t.Fatalf("expected no violations, got %#v", violations)
	}
}

func TestOperationalTableAdoptionRejectsIncompleteLegacyGate(t *testing.T) {
	root := t.TempDir()
	writeOperationalFixture(t, filepath.Join(root, operationalTableAdoptionInventory), `version: v2
kind: operational_table_adoption
tables:
  - module: payment
    current_table: payment_event_outbox
    target_table: event_outbox
    disposition: legacy_compatibility_pending_cutover
    owner: payment-team
    review_by: "2027-03-31"
    exit_criteria: cut over
`)
	writeOperationalFixture(t, filepath.Join(root, "modules", "payment", "migrations", "000001.up.sql"), "CREATE TABLE payment_event_outbox (id text primary key);\n")
	violations := validateOperationalTableAdoption(root, time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC))
	if len(violations) != 1 {
		t.Fatalf("expected one violation, got %#v", violations)
	}
}

func TestOperationalTableAdoptionAcceptsCertifiedRetiredTable(t *testing.T) {
	root := t.TempDir()
	writeOperationalFixture(t, filepath.Join(root, operationalTableAdoptionInventory), `version: v2
kind: operational_table_adoption
tables:
  - module: payment
    current_table: payment_event_outbox
    target_table: event_outbox
    disposition: certified_retired
    owner: payment-team
    certification: migration 000007 completed backfill, cutover, reconciliation and retirement
`)
	writeOperationalFixture(t, filepath.Join(root, "modules", "payment", "migrations", "000001.up.sql"), "CREATE TABLE payment_event_outbox (id text primary key);\n")
	violations := validateOperationalTableAdoption(root, time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC))
	if len(violations) != 0 {
		t.Fatalf("expected no violations, got %#v", violations)
	}
}

func TestOperationalTableAdoptionAcceptsExplainedDomainTable(t *testing.T) {
	root := t.TempDir()
	writeOperationalFixture(t, filepath.Join(root, operationalTableAdoptionInventory), `version: v2
kind: operational_table_adoption
tables:
  - module: payment
    current_table: payment_idempotency_keys
    target_table: idempotency_keys
    disposition: keep_domain
    owner: payment-team
    explanation: stores payment command replay outcomes that are part of the aggregate
`)
	writeOperationalFixture(t, filepath.Join(root, "modules", "payment", "migrations", "000001.up.sql"), "CREATE TABLE payment_idempotency_keys (id text primary key);\n")
	violations := validateOperationalTableAdoption(root, time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC))
	if len(violations) != 0 {
		t.Fatalf("expected no violations, got %#v", violations)
	}
}

func writeOperationalFixture(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}
