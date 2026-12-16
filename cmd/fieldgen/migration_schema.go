package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func writeIncrementalSchemaMigration(dir string, tableName string, fields []fieldInfo) error {
	existing, err := collectExistingTableSchema(dir, tableName)
	if err != nil {
		return err
	}
	upSQL := buildIncrementalSchemaSQL(tableName, fields, existing)
	if strings.TrimSpace(upSQL) == "" {
		return nil
	}
	sig := shortSchemaHash(upSQL)
	name := fmt.Sprintf("sync_schema_%s_%s", tableName, sig)
	skip, err := migrationFileExists(dir, name)
	if err != nil {
		return err
	}
	if skip {
		return nil
	}
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	upPath := filepath.Join(dir, fmt.Sprintf("%s_%s.up.sql", version, name))
	downPath := filepath.Join(dir, fmt.Sprintf("%s_%s.down.sql", version, name))
	if err := os.WriteFile(upPath, []byte(upSQL), 0o644); err != nil {
		return err
	}
	downSQL := "-- base:irreversible\n-- no-op rollback for incremental schema sync migration\n"
	return os.WriteFile(downPath, []byte(downSQL), 0o644)
}

func shortSchemaHash(s string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(sum[:])[:10]
}

func collectExistingTableSchema(dir string, tableName string) (existingTableSchema, error) {
	out := existingTableSchema{
		Columns:     map[string]struct{}{},
		Indexes:     map[string]struct{}{},
		Constraints: map[string]struct{}{},
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	tableToken := strings.ToLower(tableName)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return out, err
		}
		sql := string(data)
		lower := strings.ToLower(sql)
		if !strings.Contains(lower, tableToken) {
			continue
		}
		for _, col := range extractCreateTableColumns(sql, tableName) {
			out.Columns[col] = struct{}{}
		}
		for _, col := range extractAlterTableAddColumns(sql, tableName) {
			out.Columns[col] = struct{}{}
		}
		for _, idx := range extractIndexNames(sql) {
			out.Indexes[idx] = struct{}{}
		}
		for _, c := range extractTableConstraintNames(sql, tableName) {
			out.Constraints[c] = struct{}{}
		}
	}
	return out, nil
}

func buildIncrementalSchemaSQL(tableName string, fields []fieldInfo, existing existingTableSchema) string {
	columnAdds := collectMissingColumnAdds(tableName, fields, existing)
	normal := collectNormalIndexes(tableName, fields)
	unique := collectUniqueIndexes(tableName, fields)
	constraints := collectFKConstraints(tableName, fields)

	indexAdds := make([]string, 0, len(normal)+len(unique))
	for _, idx := range normal {
		if _, ok := existing.Indexes[strings.ToLower(idx.Name)]; ok {
			continue
		}
		indexAdds = append(indexAdds, renderIndexSQL(tableName, fields, idx, false))
	}
	for _, idx := range unique {
		if _, ok := existing.Indexes[strings.ToLower(idx.Name)]; ok {
			continue
		}
		indexAdds = append(indexAdds, renderIndexSQL(tableName, fields, idx, true))
	}
	for _, statement := range vectorIndexSQL(tableName, fields) {
		name := strings.Fields(statement)[5]
		if _, ok := existing.Indexes[strings.ToLower(name)]; !ok {
			indexAdds = append(indexAdds, statement)
		}
	}

	constraintAdds := make([]string, 0, len(constraints))
	for _, c := range constraints {
		if _, ok := existing.Constraints[strings.ToLower(c.Name)]; ok {
			continue
		}
		var b strings.Builder
		b.WriteString("IF to_regclass('" + c.RefTable + "') IS NOT NULL THEN\n")
		b.WriteString("      IF NOT EXISTS (\n")
		b.WriteString("        SELECT 1 FROM pg_constraint WHERE conname = '" + c.Name + "'\n")
		b.WriteString("      ) THEN\n")
		columns := c.Columns
		if len(columns) == 0 {
			columns = []string{c.Column}
		}
		refColumns := c.RefColumns
		if len(refColumns) == 0 {
			refColumns = []string{c.RefColumn}
		}
		b.WriteString("        ALTER TABLE " + tableName + " ADD CONSTRAINT " + c.Name + " FOREIGN KEY (" + strings.Join(columns, ", ") + ") REFERENCES " + c.RefTable + "(" + strings.Join(refColumns, ", ") + ")")
		if c.OnDelete != "" {
			b.WriteString(" ON DELETE " + strings.ToUpper(c.OnDelete))
		}
		if c.OnUpdate != "" {
			b.WriteString(" ON UPDATE " + strings.ToUpper(c.OnUpdate))
		}
		b.WriteString(";\n")
		b.WriteString("      END IF;\n")
		b.WriteString("    END IF;")
		constraintAdds = append(constraintAdds, b.String())
	}

	if len(columnAdds) == 0 && len(indexAdds) == 0 && len(constraintAdds) == 0 {
		return ""
	}

	var b strings.Builder
	// Supporting indexes are emitted by dedicated generated index migrations.
	b.WriteString("-- base:allow-missing-fk-index\n")
	b.WriteString("-- base:allow-missing-policy-index\n")
	if hasVectorField(fields) {
		b.WriteString("CREATE EXTENSION IF NOT EXISTS vector;\n\n")
	}
	for _, add := range columnAdds {
		if strings.Contains(add, " NOT NULL") {
			b.WriteString("-- base:not-null-backfill\n")
			break
		}
	}
	b.WriteString("DO $$\nBEGIN\n")
	b.WriteString("  IF to_regclass('" + tableName + "') IS NOT NULL THEN\n")
	for _, add := range columnAdds {
		if strings.Contains(add, " NOT NULL") && !strings.Contains(add, " DEFAULT ") {
			b.WriteString("    IF EXISTS (SELECT 1 FROM " + tableName + " LIMIT 1) THEN\n")
			b.WriteString("      RAISE EXCEPTION '" + tableName + " requires an explicit backfill before required columns can be added';\n")
			b.WriteString("    END IF;\n")
			break
		}
	}
	for _, add := range columnAdds {
		b.WriteString("    " + add + "\n")
	}
	for _, add := range indexAdds {
		b.WriteString("    " + add + "\n")
	}
	for _, add := range constraintAdds {
		b.WriteString("    " + add + "\n")
	}
	b.WriteString("  END IF;\n")
	b.WriteString("END $$;\n")
	return b.String()
}

func collectMissingColumnAdds(tableName string, fields []fieldInfo, existing existingTableSchema) []string {
	adds := make([]string, 0)
	for _, f := range fields {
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
		col := strings.ToLower(f.Column)
		if _, ok := existing.Columns[col]; ok {
			continue
		}
		colName := formatSQLColumn(f.Column)
		line := fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s", tableName, colName, colType)
		if f.GormNotNull && !f.GormPrimaryKey {
			line += " NOT NULL"
		}
		if f.GormDefault != "" {
			line += " DEFAULT " + formatSQLDefault(f, f.GormDefault)
		} else if f.Column == "created_at" || f.Column == "updated_at" {
			line += " DEFAULT NOW()"
		}
		line += ";"
		adds = append(adds, line)
	}
	return adds
}

func extractCreateTableColumns(sql string, tableName string) []string {
	pattern := `(?is)create\s+table\s+(?:if\s+not\s+exists\s+)?(?:\"?[a-z0-9_]+\"?\.)?\"?` + regexp.QuoteMeta(tableName) + `\"?\s*\((.*?)\);`
	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(sql, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		lines := strings.Split(m[1], "\n")
		for _, line := range lines {
			line = strings.TrimSpace(strings.TrimSuffix(line, ","))
			if line == "" {
				continue
			}
			upper := strings.ToUpper(line)
			if strings.HasPrefix(upper, "CONSTRAINT ") || strings.HasPrefix(upper, "PRIMARY KEY") || strings.HasPrefix(upper, "UNIQUE ") || strings.HasPrefix(upper, "FOREIGN KEY") {
				continue
			}
			if id := leadingIdentifier(line); id != "" {
				out = append(out, strings.ToLower(id))
			}
		}
	}
	return out
}

func extractAlterTableAddColumns(sql string, tableName string) []string {
	pattern := `(?is)alter\s+table\s+(?:if\s+exists\s+)?(?:\"?[a-z0-9_]+\"?\.)?\"?` + regexp.QuoteMeta(tableName) + `\"?\s+add\s+column(?:\s+if\s+not\s+exists)?\s+(\"?[a-z0-9_]+\"?)`
	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(sql, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		id := strings.TrimSpace(m[1])
		id = strings.Trim(id, "\"")
		if id != "" {
			out = append(out, strings.ToLower(id))
		}
	}
	return out
}

func extractIndexNames(sql string) []string {
	re := regexp.MustCompile(`(?is)create\s+(?:unique\s+)?index(?:\s+if\s+not\s+exists)?\s+(\"?[a-z0-9_]+\"?)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := strings.Trim(strings.TrimSpace(m[1]), "\"")
		if name != "" {
			out = append(out, strings.ToLower(name))
		}
	}
	return out
}

func extractConstraintNames(sql string) []string {
	re := regexp.MustCompile(`(?is)(?:add\s+constraint|constraint)\s+(\"?[a-z0-9_]+\"?)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := strings.Trim(strings.TrimSpace(m[1]), "\"")
		if name != "" {
			out = append(out, strings.ToLower(name))
		}
	}
	return out
}

func extractTableConstraintNames(sql, tableName string) []string {
	table := `(?:\"?[a-z0-9_]+\"?\.)?\"?` + regexp.QuoteMeta(tableName) + `\"?`
	alter := regexp.MustCompile(`(?is)alter\s+table\s+(?:if\s+exists\s+)?` + table + `\s+add\s+constraint\s+\"?[a-z0-9_]+\"?`)
	create := regexp.MustCompile(`(?is)create\s+table\s+(?:if\s+not\s+exists\s+)?` + table + `\s*\((.*?)\);`)
	fragments := append(alter.FindAllString(sql, -1), create.FindAllString(sql, -1)...)
	return extractConstraintNames(strings.Join(fragments, "\n"))
}

func leadingIdentifier(line string) string {
	re := regexp.MustCompile(`^\"?([a-zA-Z0-9_]+)\"?\b`)
	m := re.FindStringSubmatch(line)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}
