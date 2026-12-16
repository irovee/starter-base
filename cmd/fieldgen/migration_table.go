package main

import (
	"fmt"
	"strings"
)

func buildCreateTableSQL(tableName string, fields []fieldInfo) (string, error) {
	ordered := make([]fieldInfo, 0, len(fields))
	for _, f := range fields {
		if f.Column == "id" {
			ordered = append(ordered, f)
		}
	}
	for _, f := range fields {
		if f.Column != "id" {
			ordered = append(ordered, f)
		}
	}
	lines := make([]string, 0, len(ordered))
	seen := make(map[string]struct{}, len(fields))
	for _, f := range ordered {
		if f.Relation {
			continue
		}
		colType := sqlTypeForField(f)
		if colType == "" && fieldIsTime(f) {
			colType = "TIMESTAMPTZ"
		}
		if colType == "" {
			continue
		}
		if _, ok := seen[f.Column]; ok {
			return "", fmt.Errorf("duplicate column %q in table %q; fix generator inputs", f.Column, tableName)
		}
		seen[f.Column] = struct{}{}
		colName := formatSQLColumn(f.Column)
		line := fmt.Sprintf("    %s %s", colName, colType)
		if f.GormPrimaryKey {
			line += " PRIMARY KEY"
		}
		if f.GormNotNull && !f.GormPrimaryKey {
			line += " NOT NULL"
		}
		if f.GormDefault != "" {
			line += " DEFAULT " + formatSQLDefault(f, f.GormDefault)
		} else if f.Column == "created_at" || f.Column == "updated_at" {
			line += " DEFAULT NOW()"
		}
		lines = append(lines, line)
	}
	var b strings.Builder
	// Supporting foreign-key and workload-policy indexes are emitted by the
	// dedicated generated index migration for this table.
	b.WriteString("-- base:allow-missing-fk-index\n")
	b.WriteString("-- base:allow-missing-policy-index\n")
	if hasVectorField(fields) {
		b.WriteString("CREATE EXTENSION IF NOT EXISTS vector;\n\n")
	}
	b.WriteString(fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (\n%s\n);\n", tableName, strings.Join(lines, ",\n")))
	return b.String(), nil
}
