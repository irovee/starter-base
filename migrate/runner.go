package migrate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Runner executes OSS migrations then extension overlays per module,
// recording each file with its source. Version pins declared by the
// caller are enforced: an overlay built against a different OSS
// version fails before any DDL runs.
type Runner struct {
	pool *pgxpool.Pool
}

// NewRunner binds the runner to a pool. The schema_migrations table
// is created on first run.
func NewRunner(pool *pgxpool.Pool) *Runner { return &Runner{pool: pool} }

// Applied records one migration file and its source.
type Applied struct {
	Module  string
	Name    string
	Source  Source
	Version string
}

// EnsureTable creates the bookkeeping table if missing.
func (r *Runner) EnsureTable(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		module text NOT NULL, name text NOT NULL, source text NOT NULL,
		version text NOT NULL DEFAULT 'oss.v1', applied_at timestamptz NOT NULL DEFAULT now(),
		PRIMARY KEY (module, name)
	)`)
	return err
}

// IsApplied reports whether a module file already ran.
func (r *Runner) IsApplied(ctx context.Context, module, name string) (bool, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE module=$1 AND name=$2`, module, name).Scan(&n)
	return n > 0, err
}

// ApplyDir runs every *.up.sql in dir in sorted order, recording each
// with the given source. Already-applied files are skipped; validation
// failures abort before any file in the dir runs.
func (r *Runner) ApplyDir(ctx context.Context, module, dir string, source Source, scopeColumn string) ([]Applied, error) {
	if err := r.EnsureTable(ctx); err != nil {
		return nil, fmt.Errorf("migrate: ensure table: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("migrate: read dir %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".up.sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	// Validate overlays up front: nothing runs if any file is invalid.
	for _, f := range files {
		if source == SourceOverlay {
			b, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				return nil, fmt.Errorf("migrate: read %s: %w", f, err)
			}
			if _, err := ValidateOverlayScoped(module, f, string(b), scopeColumn); err != nil {
				return nil, err
			}
		}
	}
	var applied []Applied
	for _, f := range files {
		done, err := r.IsApplied(ctx, module, f)
		if err != nil {
			return nil, fmt.Errorf("migrate: check %s: %w", f, err)
		}
		if done {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, fmt.Errorf("migrate: read %s: %w", f, err)
		}
		if _, err := r.pool.Exec(ctx, string(b)); err != nil {
			return nil, fmt.Errorf("migrate: apply %s: %w", module+"/"+f, err)
		}
		if _, err := r.pool.Exec(ctx, `INSERT INTO schema_migrations (module, name, source) VALUES ($1,$2,$3)`,
			module, f, string(source)); err != nil {
			return nil, fmt.Errorf("migrate: record %s: %w", f, err)
		}
		applied = append(applied, Applied{Module: module, Name: f, Source: source})
	}
	return applied, nil
}

// validIdent admits plain [schema.]table spellings for operator-run
// DDL only. Anything else fails closed — identifiers are never request
// input, but the provisioner still refuses to interpolate garbage.
// qiHarden quotes harden column references that collide with Postgres
// reserved words (carried legacy names like "primary"). Mirrors QI in
// starter-base/resource and qi in the translator/movelib.
func qiHarden(s string) string {
	switch s {
	case "primary", "user", "order", "group", "select", "table",
		"column", "where", "from", "default", "check", "key",
		"references", "index", "unique", "not", "null", "and", "or",
		"as", "on", "into", "values", "set", "all", "any", "do",
		"end", "for":
		return `"` + s + `"`
	}
	return s
}

func validIdent(s string) bool {
	if s == "" {
		return false
	}
	dots := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			dots++
			if dots > 1 || i == 0 || i == len(s)-1 {
				return false
			}
			continue
		}
		if !(c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

// HardenTenantColumn is the §6 step-2 provisioner: backfill tenant_id
// from an explicit org mapping, prove no duplicates under each scoped
// uniqueness set, then SET NOT NULL — atomically (abort rolls the
// backfill back). Empty org, non-tenant columns, and NULLs left over
// all refuse. In particular partner columns are never hardened here:
// partner_id stays nullable by design (NULL = direct); explicit routing
// is enforced by the decorator, not by DDL. Already-NOT-NULL columns
// are a no-op (DDL state is the record; no bookkeeping row needed).
func (r *Runner) HardenTenantColumn(ctx context.Context, module, table, column, orgID string, uniqueKeyCols [][]string) error {
	if column != "tenant_id" {
		return fmt.Errorf("migrate: harden refuses non-tenant column %q (partner columns stay nullable by design)", column)
	}
	if !validIdent(module) || !validIdent(table) {
		return fmt.Errorf("migrate: harden refuses non-identifier module/table %q.%q", module, table)
	}
	if len(orgID) != 36 {
		return fmt.Errorf("migrate: harden requires an explicit platform org UUID, got %q", orgID)
	}
	qt := module + "." + table
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migrate: harden begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "UPDATE "+qt+" SET tenant_id = $1::uuid WHERE tenant_id IS NULL", orgID); err != nil {
		return fmt.Errorf("migrate: harden backfill %s: %w", qt, err)
	}
	var nulls int
	if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+qt+" WHERE tenant_id IS NULL").Scan(&nulls); err != nil {
		return fmt.Errorf("migrate: harden null survey %s: %w", qt, err)
	}
	if nulls > 0 {
		return fmt.Errorf("migrate: harden refuses %s with %d NULL tenant_id rows remaining", qt, nulls)
	}
	for _, cols := range uniqueKeyCols {
		if len(cols) == 0 {
			continue
		}
		for _, c := range cols {
			if !validIdent(c) {
				return fmt.Errorf("migrate: harden refuses non-identifier unique column %q", c)
			}
		}
		group := "tenant_id"
		for _, c := range cols {
			group += ", " + qiHarden(c)
		}
		var dups int
		q := "SELECT COUNT(*) FROM (SELECT " + group + " FROM " + qt + " GROUP BY " + group + " HAVING COUNT(*) > 1) d"
		if err := tx.QueryRow(ctx, q).Scan(&dups); err != nil {
			return fmt.Errorf("migrate: harden duplicate survey %s: %w", qt, err)
		}
		if dups > 0 {
			return fmt.Errorf("migrate: harden refuses %s: %d duplicate (%s) groups would violate the rescoped constraint", qt, dups, group)
		}
	}
	if _, err := tx.Exec(ctx, "ALTER TABLE "+qt+" ALTER COLUMN tenant_id SET NOT NULL"); err != nil {
		return fmt.Errorf("migrate: harden not-null %s: %w", qt, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("migrate: harden commit: %w", err)
	}
	return nil
}

// HardenPartnerColumn is the partner-side step-2 provisioner: backfill
// partner_id per row from the tenants table join (uniform fills would
// misattribute legacy rows), prove no duplicates under each scoped
// uniqueness set, SET NOT NULL — atomically. Unattributable rows
// (unknown tenant or NULL assignment) abort the harden instead of
// inventing a partner. tenantIDCol/tenantPartnerCol name the tenants
// side (usually id/partner_id); the business side is always the
// standard tenant_id/partner_id pair.
func (r *Runner) HardenPartnerColumn(ctx context.Context, module, table, tenantsTable, tenantIDCol, tenantPartnerCol string, uniqueKeyCols [][]string) error {
	for label, v := range map[string]string{"module": module, "table": table, "tenants": tenantsTable, "tenant-id-col": tenantIDCol, "partner-col": tenantPartnerCol} {
		if !validIdent(v) {
			return fmt.Errorf("migrate: harden refuses non-identifier %s %q", label, v)
		}
	}
	qt := module + "." + table
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migrate: harden begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The ::uuid cast on the business side is deliberate: legacy
	// tenant columns are VARCHAR while tenants tables are native uuid.
	// Malformed legacy values abort the harden here instead of joining
	// wrong — fail closed on the all-UUID invariant. Native-uuid
	// columns cast to themselves, so pilot tables are unaffected.
	backfill := fmt.Sprintf("UPDATE %s AS b SET partner_id = t.%s FROM %s t WHERE b.tenant_id::uuid = t.%s AND b.partner_id IS NULL",
		qt, tenantPartnerCol, tenantsTable, tenantIDCol)
	if _, err := tx.Exec(ctx, backfill); err != nil {
		return fmt.Errorf("migrate: harden partner backfill %s: %w", qt, err)
	}
	var nulls int
	if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+qt+" WHERE partner_id IS NULL").Scan(&nulls); err != nil {
		return fmt.Errorf("migrate: harden null survey %s: %w", qt, err)
	}
	if nulls > 0 {
		return fmt.Errorf("migrate: harden refuses %s with %d unattributable partner_id rows (unknown tenant or NULL assignment)", qt, nulls)
	}
	for _, cols := range uniqueKeyCols {
		if len(cols) == 0 {
			continue
		}
		for _, c := range cols {
			if !validIdent(c) {
				return fmt.Errorf("migrate: harden refuses non-identifier unique column %q", c)
			}
		}
		group := "tenant_id, partner_id"
		for _, c := range cols {
			group += ", " + qiHarden(c)
		}
		var dups int
		q := "SELECT COUNT(*) FROM (SELECT " + group + " FROM " + qt + " GROUP BY " + group + " HAVING COUNT(*) > 1) d"
		if err := tx.QueryRow(ctx, q).Scan(&dups); err != nil {
			return fmt.Errorf("migrate: harden duplicate survey %s: %w", qt, err)
		}
		if dups > 0 {
			return fmt.Errorf("migrate: harden refuses %s: %d duplicate (%s) groups would violate the rescoped constraint", qt, dups, group)
		}
	}
	if _, err := tx.Exec(ctx, "ALTER TABLE "+qt+" ALTER COLUMN partner_id SET NOT NULL"); err != nil {
		return fmt.Errorf("migrate: harden not-null %s: %w", qt, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("migrate: harden commit: %w", err)
	}
	return nil
}

// ApplyModule runs OSS migrations then overlays for one module, in
// order. OSS dir missing is fine (nothing to do); the overlay dir is
// optional. Overlay content without scopeColumn fails closed.
func (r *Runner) ApplyModule(ctx context.Context, module, ossDir, overlayDir, scopeColumn string) ([]Applied, error) {
	var all []Applied
	oss, err := r.ApplyDir(ctx, module, ossDir, SourceOSS, "")
	if err != nil {
		return nil, err
	}
	all = append(all, oss...)
	if overlayDir != "" {
		if _, err := os.Stat(overlayDir); err == nil {
			if scopeColumn == "" {
				return nil, fmt.Errorf("migrate: overlay dir without scope column for %s", module)
			}
			over, err := r.ApplyDir(ctx, module, overlayDir, SourceOverlay, scopeColumn)
			if err != nil {
				return nil, err
			}
			all = append(all, over...)
		}
	}
	return all, nil
}
