package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var integrityIdentifier = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func validateIntegrityAttrs(attrs gormAttrs) error {
	for _, c := range attrs.Checks {
		if !integrityIdentifier.MatchString(c.Name) || strings.TrimSpace(c.Expression) == "" {
			return fmt.Errorf("check requires an explicit SQL identifier and expression: %q", c.Name)
		}
		// This validates the declaration boundary, not PostgreSQL's expression
		// grammar. The database remains the authority for expression semantics.
		if strings.ContainsAny(c.Expression, ";\x00") || strings.Contains(c.Expression, "--") || strings.Contains(c.Expression, "/*") || strings.Contains(c.Expression, "*/") {
			return fmt.Errorf("check %s must contain one expression without statements/comments", c.Name)
		}
	}
	for _, spec := range attrs.UniqueSpecs {
		if spec.Scope == "" {
			continue
		}
		if !integrityIdentifier.MatchString(spec.Name) || (spec.Scope != "all_rows" && spec.Scope != "active_rows") {
			return fmt.Errorf("unique index %q has invalid explicit scope %q", spec.Name, spec.Scope)
		}
		if spec.Scope == "all_rows" && spec.Where != "" {
			return fmt.Errorf("all_rows index %s cannot have a predicate", spec.Name)
		}
	}
	return nil
}

func hasExplicitIntegrity(fields []fieldInfo) bool {
	for _, f := range fields {
		if len(f.Checks) > 0 {
			return true
		}
		for _, spec := range f.UniqueSpecs {
			if spec.Scope != "" {
				return true
			}
		}
	}
	return false
}

func validateIntegrityFields(fields []fieldInfo) error {
	checks := map[string]string{}
	indexes := map[string]indexSpec{}
	for _, f := range fields {
		if err := validateIntegrityAttrs(gormAttrs{Checks: f.Checks, UniqueSpecs: f.UniqueSpecs}); err != nil {
			return err
		}
		for _, c := range f.Checks {
			if old, exists := checks[c.Name]; exists && old != c.Expression {
				return fmt.Errorf("conflicting check %s", c.Name)
			}
			checks[c.Name] = c.Expression
		}
		for _, spec := range f.UniqueSpecs {
			if spec.Name == "" {
				continue
			}
			name := strings.TrimPrefix(strings.TrimPrefix(spec.Name, "ux_"), "uniq_")
			if old, exists := indexes[name]; exists && (old.Scope != spec.Scope || ((old.Scope != "" || spec.Scope != "") && old.Where != spec.Where)) {
				return fmt.Errorf("composite unique index %s has conflicting scopes/predicates", spec.Name)
			}
			indexes[name] = spec
		}
	}
	return nil
}

// Explicit integrity uses the same renderers as ordinary generation, but tracks
// definitions rather than names and owns a reversible additive migration pair.
// Historical files are read only. Invalid populated upgrades fail transactionally;
// the generator never deletes or repairs conflicting business rows.
func writeExplicitIntegrityMigrations(dir, table string, fields []fieldInfo) error {
	if err := validateIntegrityFields(fields); err != nil {
		return err
	}
	implicitNames := map[string]bool{}
	for _, c := range collectFKConstraints(table, fields) {
		implicitNames[c.Name] = true
	}
	for _, c := range collectEnumConstraints(table, fields) {
		implicitNames[c.Name] = true
	}
	for _, f := range fields {
		for _, c := range f.Checks {
			if implicitNames[c.Name] {
				return fmt.Errorf("check %s collides with a generated FK/enum constraint", c.Name)
			}
		}
	}
	exists, err := migrationExists(dir, "create_"+table, table)
	if err != nil {
		return err
	}
	if !exists {
		up, err := buildCreateTableSQL(table, fields)
		if err != nil {
			return err
		}
		if err := writeIntegrityPair(dir, "create_"+table, up, "DROP TABLE IF EXISTS "+table+";\n"); err != nil {
			return err
		}
	}
	existing, err := collectExistingTableSchema(dir, table)
	if err != nil {
		return err
	}
	oldIndexes, oldConstraints, err := collectIntegrityDefinitions(dir, table)
	if err != nil {
		return err
	}
	var up, down []string
	columnAdds := collectMissingColumnAdds(table, fields, existing)
	for _, add := range columnAdds {
		if strings.Contains(add, " NOT NULL") {
			up = append(up, "-- base:not-null-backfill")
			if !strings.Contains(add, " DEFAULT ") {
				up = append(up, "DO $$ BEGIN IF EXISTS (SELECT 1 FROM "+table+" LIMIT 1) THEN RAISE EXCEPTION '"+table+" requires an explicit backfill before required columns can be added'; END IF; END $$;")
			}
		}
		up = append(up, add)
		column := extractAlterTableAddColumns(add, table)[0]
		down = append([]string{"ALTER TABLE " + table + " DROP COLUMN IF EXISTS " + formatSQLColumn(column) + ";"}, down...)
	}
	for _, idx := range collectNormalIndexes(table, fields) {
		if _, ok := existing.Indexes[strings.ToLower(idx.Name)]; ok {
			continue
		}
		up = append(up, requireIndexAbsentSQL(idx.Name), renderIndexSQL(table, fields, idx, false))
		down = append([]string{"DROP INDEX IF EXISTS " + idx.Name + ";"}, down...)
	}
	for _, idx := range collectUniqueIndexes(table, fields) {
		wanted := renderIndexSQL(table, fields, idx, true)
		old, ok := oldIndexes[idx.Name]
		if ok && (idx.Scope == "" || old == wanted) {
			continue
		}
		if _, named := existing.Indexes[strings.ToLower(idx.Name)]; named && !ok {
			return fmt.Errorf("cannot prove existing definition of index %s on %s", idx.Name, table)
		}
		undo := "DROP INDEX IF EXISTS " + idx.Name + ";"
		if ok {
			guard, err := requireIndexDefinitionSQL(old)
			if err != nil {
				return err
			}
			up = append(up, guard, "DROP INDEX IF EXISTS "+idx.Name+";")
			undo += "\n" + old
		}
		up = append(up, requireIndexAbsentSQL(idx.Name), wanted)
		down = append([]string{undo}, down...)
	}
	for _, statement := range vectorIndexSQL(table, fields) {
		name := strings.Fields(statement)[5]
		if _, ok := existing.Indexes[strings.ToLower(name)]; ok {
			continue
		}
		up = append(up, requireIndexAbsentSQL(name), statement)
		down = append([]string{"DROP INDEX IF EXISTS " + name + ";"}, down...)
	}
	wantedConstraints := integrityConstraintDefinitions(table, fields)
	names := make([]string, 0, len(wantedConstraints))
	for name := range wantedConstraints {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		wanted := wantedConstraints[name]
		old, ok := oldConstraints[name]
		if ok && old == wanted {
			continue
		}
		if _, named := existing.Constraints[strings.ToLower(name)]; named && !ok {
			return fmt.Errorf("cannot prove existing definition of constraint %s on %s", name, table)
		}
		undo := "ALTER TABLE " + table + " DROP CONSTRAINT IF EXISTS " + name + ";"
		if ok {
			up = append(up, "ALTER TABLE "+table+" DROP CONSTRAINT "+name+";")
			undo += "\n" + old
		}
		// Plain ALTER fails on a missing parent or unexpected existing constraint;
		// it cannot silently skip tenant integrity based on another table's name.
		up = append(up, wanted)
		down = append([]string{undo}, down...)
	}
	if len(up) == 0 {
		return nil
	}
	body := "BEGIN;\n" + strings.Join(up, "\n") + "\nCOMMIT;\n"
	return writeIntegrityPair(dir, "sync_integrity_"+table+"_"+shortSchemaHash(body), body, "BEGIN;\n"+strings.Join(down, "\n")+"\nCOMMIT;\n")
}

func canonicalIndexSQL(sql string) string {
	if strings.Contains(sql, " IF NOT EXISTS ") {
		return sql
	}
	return strings.Replace(sql, "INDEX ", "INDEX IF NOT EXISTS ", 1)
}

func requireIndexAbsentSQL(name string) string {
	return "DO $$ BEGIN IF to_regclass('" + name + "') IS NOT NULL THEN RAISE EXCEPTION 'Unexpected existing index: " + name + "'; END IF; END $$;"
}

func requireIndexDefinitionSQL(statement string) (string, error) {
	pattern := regexp.MustCompile(`^(CREATE (?:UNIQUE )?INDEX) IF NOT EXISTS ([a-z0-9_]+) ON ([a-z0-9_]+) \(([^)]+)\)(?: WHERE (.*))?;$`)
	m := pattern.FindStringSubmatch(statement)
	if m == nil {
		return "", fmt.Errorf("cannot certify prior index definition: %s", statement)
	}
	// pg_get_indexdef emits a schema-qualified btree definition. Only a known
	// canonical definition may be replaced; drift requires operator review.
	unique := "false"
	if strings.Contains(m[1], "UNIQUE") {
		unique = "true"
	}
	prefix := " ON "
	suffix := "." + m[3] + " USING btree (" + m[4] + ")"
	if m[5] != "" {
		suffix += " WHERE (" + m[5] + ")"
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	return "DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_index WHERE indexrelid=to_regclass(" + quote(m[2]) + ") AND indisvalid AND indisunique=" + unique + " AND substring(pg_get_indexdef(indexrelid) from ' ON .*$')=" + quote(prefix) + " || quote_ident(current_schema()) || " + quote(suffix) + ") THEN RAISE EXCEPTION 'Index definition drift: " + m[2] + "'; END IF; END $$;", nil
}

func integrityConstraintDefinitions(table string, fields []fieldInfo) map[string]string {
	out := map[string]string{}
	for _, f := range fields {
		for _, c := range f.Checks {
			out[c.Name] = "ALTER TABLE " + table + " ADD CONSTRAINT " + c.Name + " CHECK (" + c.Expression + ");"
		}
	}
	for _, c := range collectEnumConstraints(table, fields) {
		out[c.Name] = "ALTER TABLE " + table + " ADD CONSTRAINT " + c.Name + " CHECK (" + c.Column + " IN (" + strings.Join(c.Values, ", ") + "));"
	}
	for _, c := range collectFKConstraints(table, fields) {
		columns, refColumns := c.Columns, c.RefColumns
		if len(columns) == 0 {
			columns = []string{c.Column}
		}
		if len(refColumns) == 0 {
			refColumns = []string{c.RefColumn}
		}
		sql := "ALTER TABLE " + table + " ADD CONSTRAINT " + c.Name + " FOREIGN KEY (" + strings.Join(columns, ", ") + ") REFERENCES " + c.RefTable + "(" + strings.Join(refColumns, ", ") + ")"
		if c.OnDelete != "" {
			sql += " ON DELETE " + strings.ToUpper(c.OnDelete)
		}
		if c.OnUpdate != "" {
			sql += " ON UPDATE " + strings.ToUpper(c.OnUpdate)
		}
		out[c.Name] = sql + ";"
	}
	return out
}

// Parse only the generator's documented statement forms, scoped to the target
// table. Unknown definitions fail closed when an explicitly managed name exists.
func collectIntegrityDefinitions(dir, table string) (map[string]string, map[string]string, error) {
	indexes, constraints := map[string]string{}, map[string]string{}
	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	pattern := regexp.MustCompile(`(?im)(CREATE (?:UNIQUE )?INDEX (?:IF NOT EXISTS )?([a-z0-9_]+) ON ` + regexp.QuoteMeta(table) + `\s+[^;]+;)|(ALTER TABLE ` + regexp.QuoteMeta(table) + ` ADD CONSTRAINT ([a-z0-9_]+) [^;]+;)|(DROP INDEX (?:IF EXISTS )?([a-z0-9_]+);)|(ALTER TABLE ` + regexp.QuoteMeta(table) + ` DROP CONSTRAINT (?:IF EXISTS )?([a-z0-9_]+);)`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range pattern.FindAllStringSubmatch(string(data), -1) {
			switch {
			case m[2] != "":
				indexes[m[2]] = canonicalIndexSQL(m[1])
			case m[4] != "":
				constraints[m[4]] = m[3]
			case m[6] != "":
				delete(indexes, m[6])
			case m[8] != "":
				delete(constraints, m[8])
			}
		}
	}
	return indexes, constraints, nil
}

func writeIntegrityPair(dir, name, up, down string) error {
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, version+"_"+name+".up.sql"), []byte("-- base:allow-drop\n-- base:allow-missing-fk-index\n-- base:allow-missing-policy-index\n"+up), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, version+"_"+name+".down.sql"), []byte("-- base:allow-drop\n"+down), 0o644)
}
