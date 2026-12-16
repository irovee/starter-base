package migrate_test

import (
	"context"
	"testing"

	"github.com/irovee/starter-base/migrate"
)

const hardenOrg = "0198f1a4-7c0e-7d00-8d00-8d008d008d00"

// Harden is the §6 step-2 provisioner: explicit org in, duplicates
// proved absent, SET NOT NULL, atomically. Anything else refuses.
func TestHardenTenantColumn(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	r := migrate.NewRunner(pool)
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS hz CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA hz;
		CREATE TABLE hz.widgets (id uuid PRIMARY KEY, name text NOT NULL, tenant_id uuid);
		INSERT INTO hz.widgets (id, name) VALUES (gen_random_uuid(), 'a'), (gen_random_uuid(), 'b')`); err != nil {
		t.Fatal(err)
	}
	if err := r.HardenTenantColumn(ctx, "hz", "widgets", "tenant_id", hardenOrg, [][]string{{"name"}}); err != nil {
		t.Fatalf("harden: %v", err)
	}
	var nullable string
	if err := pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns
		WHERE table_schema='hz' AND table_name='widgets' AND column_name='tenant_id'`).Scan(&nullable); err != nil {
		t.Fatal(err)
	}
	if nullable != "NO" {
		t.Fatalf("tenant_id must be NOT NULL after harden, got %q", nullable)
	}
	var filled int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM hz.widgets WHERE tenant_id = $1::uuid`, hardenOrg).Scan(&filled); err != nil {
		t.Fatal(err)
	}
	if filled != 2 {
		t.Fatalf("both rows must backfill, got %d", filled)
	}
	// Idempotent re-run.
	if err := r.HardenTenantColumn(ctx, "hz", "widgets", "tenant_id", hardenOrg, [][]string{{"name"}}); err != nil {
		t.Fatalf("re-harden must succeed: %v", err)
	}
}

func TestHardenRefuses(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	r := migrate.NewRunner(pool)
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS hz2 CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA hz2;
		CREATE TABLE hz2.widgets (id uuid PRIMARY KEY, name text NOT NULL, tenant_id uuid, partner_id uuid);
		INSERT INTO hz2.widgets (id, name) VALUES (gen_random_uuid(), 'dup'), (gen_random_uuid(), 'dup')`); err != nil {
		t.Fatal(err)
	}
	// Duplicates abort AND roll back (backfill undone, still nullable).
	if err := r.HardenTenantColumn(ctx, "hz2", "widgets", "tenant_id", hardenOrg, [][]string{{"name"}}); err == nil {
		t.Fatal("duplicate scoped keys must abort harden")
	}
	var nulls int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM hz2.widgets WHERE tenant_id IS NULL`).Scan(&nulls); err != nil {
		t.Fatal(err)
	}
	if nulls != 2 {
		t.Fatalf("aborted harden must roll back the backfill, %d NULLs left (want 2)", nulls)
	}
	// Partner columns are never hardened.
	if err := r.HardenTenantColumn(ctx, "hz2", "widgets", "partner_id", hardenOrg, nil); err == nil {
		t.Fatal("partner harden must refuse")
	}
	// Explicit org required; identifiers must be plain.
	if err := r.HardenTenantColumn(ctx, "hz2", "widgets", "tenant_id", "not-a-uuid", nil); err == nil {
		t.Fatal("bad org must refuse")
	}
	if err := r.HardenTenantColumn(ctx, "hz2; DROP TABLE x", "widgets", "tenant_id", hardenOrg, nil); err == nil {
		t.Fatal("injection-shaped module must refuse")
	}
}

// Partner harden backfills per row from the tenants join (uniform fills
// would misattribute), then surveys, then SET NOT NULL — atomically.
// Unattributable rows abort with the backfill rolled back.
func TestHardenPartnerColumn(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	r := migrate.NewRunner(pool)
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS hz3 CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA hz3;
		CREATE TABLE hz3.tenants (id uuid PRIMARY KEY, partner_id uuid);
		CREATE TABLE hz3.widgets (id uuid PRIMARY KEY, name text NOT NULL, tenant_id uuid, partner_id uuid);
		INSERT INTO hz3.tenants (id, partner_id) VALUES
			('0198f1a4-7c0e-7d00-8d00-8d008d008d00', '0198f1a4-7c0e-7d00-8d00-8d008d008d00'),
			('0198f1a4-7c0e-7a1a-8a1a-8a1a8a1a8a1a', '0198f1a4-7c0e-7cc1-8cc1-8cc18cc18cc1');
		INSERT INTO hz3.widgets (id, name, tenant_id) VALUES
			(gen_random_uuid(), 'w1', '0198f1a4-7c0e-7d00-8d00-8d008d008d00'),
			(gen_random_uuid(), 'w2', '0198f1a4-7c0e-7a1a-8a1a-8a1a8a1a8a1a')`); err != nil {
		t.Fatal(err)
	}
	if err := r.HardenPartnerColumn(ctx, "hz3", "widgets", "hz3.tenants", "id", "partner_id", [][]string{{"name"}}); err != nil {
		t.Fatalf("harden: %v", err)
	}
	var p1, nn string
	if err := pool.QueryRow(ctx, `SELECT partner_id::text, is_nullable FROM hz3.widgets w
		JOIN information_schema.columns c ON c.table_schema='hz3' AND c.table_name='widgets' AND c.column_name='partner_id'
		WHERE w.name='w2'`).Scan(&p1, &nn); err != nil {
		t.Fatal(err)
	}
	if p1 != "0198f1a4-7c0e-7cc1-8cc1-8cc18cc18cc1" || nn != "NO" {
		t.Fatalf("join backfill + NOT NULL: got %s/%s", p1, nn)
	}
}

// Unattributable rows (unknown tenant, NULL assignment) abort the
// partner harden with the backfill rolled back.
func TestHardenPartnerRefusesOrphans(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	r := migrate.NewRunner(pool)
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS hz4 CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA hz4;
		CREATE TABLE hz4.tenants (id uuid PRIMARY KEY, partner_id uuid);
		CREATE TABLE hz4.widgets (id uuid PRIMARY KEY, name text NOT NULL, tenant_id uuid, partner_id uuid);
		INSERT INTO hz4.tenants (id, partner_id) VALUES ('0198f1a4-7c0e-7d00-8d00-8d008d008d00', NULL);
		INSERT INTO hz4.widgets (id, name, tenant_id) VALUES
			(gen_random_uuid(), 'ok', '0198f1a4-7c0e-7d00-8d00-8d008d008d00'),
			(gen_random_uuid(), 'ghost', '0198f1a4-7c0e-7aa9-8aa9-8aa98aa98aa9')`); err != nil {
		t.Fatal(err)
	}
	if err := r.HardenPartnerColumn(ctx, "hz4", "widgets", "hz4.tenants", "id", "partner_id", [][]string{{"name"}}); err == nil {
		t.Fatal("unattributable rows must abort partner harden")
	}
	var nulls int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM hz4.widgets WHERE partner_id IS NULL`).Scan(&nulls); err != nil {
		t.Fatal(err)
	}
	if nulls != 2 {
		t.Fatalf("aborted harden must roll back, %d NULLs left (want 2)", nulls)
	}
}
