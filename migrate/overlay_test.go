package migrate_test

import (
	"os"
	"testing"

	"github.com/irovee/starter-base/migrate"
)

func readTestFile(t *testing.T, path string) (string, error) {
	t.Helper()
	b, err := os.ReadFile(path)
	return string(b), err
}

func TestOverlayAllowsAddColumnAndIndex(t *testing.T) {
	f, err := migrate.ValidateOverlay("notification", "0001_add_tenant.up.sql", `
ALTER TABLE notification.templates ADD COLUMN tenant_id uuid;
CREATE INDEX IF NOT EXISTS idx_templates_tenant ON notification.templates (tenant_id);
`)
	if err != nil {
		t.Fatalf("allowlisted statements must pass: %v", err)
	}
	if len(f.Adds) != 2 || len(f.Drops) != 0 {
		t.Fatalf("unexpected classification: %+v", f)
	}
}

func TestOverlayAllowsPairedDropAdd(t *testing.T) {
	_, err := migrate.ValidateOverlayScoped("notification", "0001_add_tenant.up.sql", `
ALTER TABLE notification.contacts DROP CONSTRAINT uq_notification_contacts_email;
ALTER TABLE notification.contacts ADD CONSTRAINT uq_notification_contacts_tenant_email UNIQUE (tenant_id, email);
`, "tenant_id")
	if err != nil {
		t.Fatalf("paired drop+add must pass: %v", err)
	}
}

func TestOverlayRejectsBareDrop(t *testing.T) {
	_, err := migrate.ValidateOverlay("notification", "0002_bad.up.sql", `
ALTER TABLE notification.contacts DROP CONSTRAINT uq_notification_contacts_email;
`)
	if err == nil {
		t.Fatal("bare DROP CONSTRAINT must fail")
	}
}

func TestOverlayRejectsAddWithoutTenant(t *testing.T) {
	_, err := migrate.ValidateOverlayScoped("notification", "0003_bad.up.sql", `
ALTER TABLE notification.contacts ADD CONSTRAINT uq_other UNIQUE (email);
`, "tenant_id")
	if err == nil {
		t.Fatal("ADD CONSTRAINT without tenant_id must fail")
	}
}

func TestOverlayRejectsAddConstraintWithoutScope(t *testing.T) {
	// OSS default: no scope column configured, every ADD CONSTRAINT fails.
	// This keeps the OSS tree free of scoping concepts entirely.
	_, err := migrate.ValidateOverlay("notification", "0007_bad.up.sql", `
ALTER TABLE notification.contacts ADD CONSTRAINT uq_x UNIQUE (email);
`)
	if err == nil {
		t.Fatal("ADD CONSTRAINT without configured scope must fail")
	}
}

func TestOverlayRejectsCreateTable(t *testing.T) {
	_, err := migrate.ValidateOverlay("notification", "0004_bad.up.sql", `
CREATE TABLE notification.evil (id uuid PRIMARY KEY);
`)
	if err == nil {
		t.Fatal("CREATE TABLE in overlay must fail")
	}
}

func TestOverlayRejectsAlterColumn(t *testing.T) {
	_, err := migrate.ValidateOverlay("notification", "0005_bad.up.sql", `
ALTER TABLE notification.templates ALTER COLUMN name SET NOT NULL;
`)
	if err == nil {
		t.Fatal("ALTER COLUMN in overlay must fail")
	}
}

func TestOverlayRejectsDropTable(t *testing.T) {
	_, err := migrate.ValidateOverlay("notification", "0006_bad.up.sql", `
DROP TABLE notification.templates;
`)
	if err == nil {
		t.Fatal("DROP TABLE in overlay must fail")
	}
}

func TestOverlayValidatesRealEEFiles(t *testing.T) {
	for _, f := range []string{
		"../../irovee-ee/modules/notification/db/overlays/0001_add_tenant.up.sql",
	} {
		sql, err := readTestFile(t, f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if _, err := migrate.ValidateOverlayScoped("notification", f, sql, "tenant_id"); err != nil {
			t.Fatalf("real overlay %s must validate: %v", f, err)
		}
	}
}
