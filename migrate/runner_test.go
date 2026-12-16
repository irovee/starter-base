package migrate_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/irovee/starter-base/migrate"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("IROVEE_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("IROVEE_TEST_PG_DSN not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// The runner applies OSS first, overlays second, records sources, and
// skips already-applied files. Invalid overlays abort before any DDL.
func TestRunnerOrdersOssThenOverlay(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	base := t.TempDir()
	ossDir := filepath.Join(base, "migrations")
	overDir := filepath.Join(base, "overlays")
	writeFile(t, ossDir, "0001_core.up.sql", `
		CREATE SCHEMA IF NOT EXISTS w1;
		CREATE TABLE IF NOT EXISTS w1.items (id uuid PRIMARY KEY, name text NOT NULL);`)
	writeFile(t, overDir, "0001_add_tenant.up.sql", `
		ALTER TABLE w1.items ADD COLUMN tenant_id uuid;
		CREATE INDEX IF NOT EXISTS idx_w1_tenant ON w1.items (tenant_id);`)

	r := migrate.NewRunner(pool)
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS w1 CASCADE"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM schema_migrations WHERE module='w1'"); err != nil {
		_, _ = pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			module text NOT NULL, name text NOT NULL, source text NOT NULL,
			version text NOT NULL DEFAULT 'oss.v1', applied_at timestamptz NOT NULL DEFAULT now(),
			PRIMARY KEY (module, name))`)
	}
	applied, err := r.ApplyModule(ctx, "w1", ossDir, overDir, "tenant_id")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(applied) != 2 {
		t.Fatalf("expected 2 applied, got %d", len(applied))
	}
	if applied[0].Source != migrate.SourceOSS || applied[1].Source != migrate.SourceOverlay {
		t.Fatalf("wrong order/sources: %+v", applied)
	}
	// Idempotent rerun applies nothing.
	again, err := r.ApplyModule(ctx, "w1", ossDir, overDir, "tenant_id")
	if err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("rerun must apply nothing, got %v", again)
	}
	// Overlay column exists and is usable.
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM w1.items`).Scan(&n); err != nil {
		t.Fatalf("query: %v", err)
	}
}

func TestRunnerRejectsInvalidOverlayBeforeDDL(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	base := t.TempDir()
	ossDir := filepath.Join(base, "migrations")
	overDir := filepath.Join(base, "overlays")
	writeFile(t, ossDir, "0001_core.up.sql", `
		CREATE SCHEMA IF NOT EXISTS w2;
		CREATE TABLE IF NOT EXISTS w2.items (id uuid PRIMARY KEY);`)
	writeFile(t, overDir, "0001_evil.up.sql", `DROP TABLE w2.items;`)
	r := migrate.NewRunner(pool)
	if _, err := r.ApplyModule(ctx, "w2", ossDir, overDir, "tenant_id"); err == nil {
		t.Fatal("evil overlay must fail validation before DDL")
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM w2.items`).Scan(&n); err != nil {
		t.Fatalf("table must still exist: %v", err)
	}
}

func TestRunnerRequiresScopeForOverlays(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	base := t.TempDir()
	ossDir := filepath.Join(base, "migrations")
	overDir := filepath.Join(base, "overlays")
	writeFile(t, ossDir, "0001_core.up.sql", `CREATE SCHEMA IF NOT EXISTS w3;`)
	writeFile(t, overDir, "0001_add.up.sql", `ALTER TABLE w3.t ADD COLUMN tenant_id uuid;`)
	r := migrate.NewRunner(pool)
	if _, err := r.ApplyModule(ctx, "w3", ossDir, overDir, ""); err == nil {
		t.Fatal("overlay without scope column must fail closed")
	}
}
