// Command uuidcutover inventories and verifies internal identifier columns in
// one module database. It is intentionally read-only; maintenance migrations
// consume its JSON output and are applied through the normal migration jobs.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type column struct {
	Schema       string `json:"schema"`
	Table        string `json:"table"`
	Column       string `json:"column"`
	DataType     string `json:"data_type"`
	Nullable     bool   `json:"nullable"`
	OwnerSchema  string `json:"owner_schema,omitempty"`
	OwnerTable   string `json:"owner_table,omitempty"`
	OwnerColumn  string `json:"owner_column,omitempty"`
	NonV7Values  int64  `json:"non_v7_values"`
	DistinctRows int64  `json:"distinct_values"`
}

type report struct {
	Module  string   `json:"module"`
	Columns []column `json:"columns"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func main() {
	var dsn, module, mode string
	flag.StringVar(&dsn, "dsn", "", "PostgreSQL DSN for one module database")
	flag.StringVar(&module, "module", "", "stable module key")
	flag.StringVar(&mode, "mode", "inventory", "inventory or verify")
	flag.Parse()
	if dsn == "" || module == "" || (mode != "inventory" && mode != "verify") {
		fmt.Fprintln(os.Stderr, "usage: uuidcutover -dsn <postgres-dsn> -module <key> -mode <inventory|verify>")
		os.Exit(2)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		fatal(err)
	}
	defer db.Close()
	r, err := inspect(context.Background(), db, module)
	if err != nil {
		fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		fatal(err)
	}
	if mode == "verify" {
		for _, c := range r.Columns {
			if c.DataType != "uuid" || c.NonV7Values != 0 {
				os.Exit(1)
			}
		}
	}
}

func inspect(ctx context.Context, db *sql.DB, module string) (report, error) {
	rows, err := db.QueryContext(ctx, `
SELECT c.table_schema, c.table_name, c.column_name, c.data_type,
       c.is_nullable = 'YES',
       COALESCE(f.owner_schema, ''), COALESCE(f.owner_table, ''), COALESCE(f.owner_column, '')
FROM information_schema.columns c
LEFT JOIN (
  SELECT kcu.table_schema, kcu.table_name, kcu.column_name,
         ccu.table_schema owner_schema, ccu.table_name owner_table, ccu.column_name owner_column
  FROM information_schema.table_constraints tc
  JOIN information_schema.key_column_usage kcu
    ON kcu.constraint_schema = tc.constraint_schema AND kcu.constraint_name = tc.constraint_name
  JOIN information_schema.constraint_column_usage ccu
    ON ccu.constraint_schema = tc.constraint_schema AND ccu.constraint_name = tc.constraint_name
  WHERE tc.constraint_type = 'FOREIGN KEY'
) f ON f.table_schema = c.table_schema AND f.table_name = c.table_name AND f.column_name = c.column_name
WHERE c.table_schema NOT IN ('pg_catalog', 'information_schema')
  AND (c.column_name = 'id' OR c.column_name = 'tenant_id' OR c.column_name LIKE '%\_id' ESCAPE '\')
ORDER BY c.table_schema, c.table_name, c.ordinal_position`)
	if err != nil {
		return report{}, fmt.Errorf("inventory identifier columns: %w", err)
	}
	defer rows.Close()
	r := report{Module: module}
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.Schema, &c.Table, &c.Column, &c.DataType, &c.Nullable, &c.OwnerSchema, &c.OwnerTable, &c.OwnerColumn); err != nil {
			return report{}, err
		}
		if !identifier.MatchString(c.Schema) || !identifier.MatchString(c.Table) || !identifier.MatchString(c.Column) {
			return report{}, fmt.Errorf("unsafe database identifier in catalog")
		}
		query := fmt.Sprintf(`SELECT count(DISTINCT %s::text), count(*) FILTER (WHERE %s IS NOT NULL AND NOT (%s::text ~ '^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$')) FROM %s.%s`, quote(c.Column), quote(c.Column), quote(c.Column), quote(c.Schema), quote(c.Table))
		if err := db.QueryRowContext(ctx, query).Scan(&c.DistinctRows, &c.NonV7Values); err != nil {
			return report{}, fmt.Errorf("inspect %s.%s.%s: %w", c.Schema, c.Table, c.Column, err)
		}
		r.Columns = append(r.Columns, c)
	}
	return r, rows.Err()
}

func quote(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
