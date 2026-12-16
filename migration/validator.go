package migration

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
)

var migrationNameRE = regexp.MustCompile(`^([0-9]+)_(.+)\.(up|down)\.sql$`)
var createIndexRE = regexp.MustCompile(`(?i)\bcreate\s+(unique\s+)?index\s+(concurrently\s+)?(if\s+not\s+exists\s+)?("?[\w]+"?)\s+on\b`)
var createIndexColumnsRE = regexp.MustCompile(`(?is)\bcreate\s+(?:unique\s+)?index\s+(?:concurrently\s+)?(?:if\s+not\s+exists\s+)?"?[\w]+"?\s+on\s+("?[\w]+"?)\s*\(([^)]+)\)`)
var createTableStatementRE = regexp.MustCompile(`(?i)\bcreate\s+table\b`)
var dropObjectStatementRE = regexp.MustCompile(`(?i)\bdrop\s+(table|index|type)\b`)
var addColumnStatementRE = regexp.MustCompile(`(?i)\badd\s+column\b`)
var dropColumnStatementRE = regexp.MustCompile(`(?i)\bdrop\s+column\b`)
var namedConstraintRE = regexp.MustCompile(`(?i)\bconstraint\s+("?[\w]+"?)\s+(foreign\s+key|check|unique)\b`)
var addNotNullColumnRE = regexp.MustCompile(`(?i)\balter\s+table\b[\s\S]*?\badd\s+column\b[\s\S]*?\bnot\s+null\b`)
var createTableRE = regexp.MustCompile(`(?is)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?(?:"?[\w]+"?\.)?("?[\w]+"?)\s*\((.*)\)`)
var alterTableFKRE = regexp.MustCompile(`(?is)\balter\s+table\s+(?:if\s+exists\s+)?"?([\w]+)"?[\s\S]*?\bforeign\s+key\s*\(([^)]+)\)`)
var tableFKRE = regexp.MustCompile(`(?is)\bforeign\s+key\s*\(([^)]+)\)\s+references\b`)
var inlineReferencesRE = regexp.MustCompile(`(?is)\breferences\s+"?[\w]+"?\s*\(`)
var alterTableAddColumnRE = regexp.MustCompile(`(?is)\balter\s+table\s+(?:if\s+exists\s+)?"?([\w]+)"?[\s\S]*?\badd\s+column\s+(?:if\s+not\s+exists\s+)?("?[\w]+"?)`)
var alterTableSetNotNullRE = regexp.MustCompile(`(?is)\balter\s+table\s+(?:if\s+exists\s+)?"?([\w]+)"?[\s\S]*?\balter\s+column\s+("?[\w]+"?)\s+set\s+not\s+null\b`)
var persistentRoutineStatementRE = regexp.MustCompile(`(?is)\bcreate\s+(?:or\s+replace\s+)?(?:function|procedure)\b|\bcreate\s+(?:event\s+)?trigger\b`)

const persistentRoutineViolation = "module-owned database functions, procedures, and triggers are forbidden"

// ValidationError describes one migration contract violation.
//
// Ownership:
//   - File identifies the migration file or resource/table area.
//   - Message describes the release-gate violation in human-readable form.
type ValidationError struct {
	File    string
	Message string
}

// ValidateMetadataDir verifies that resource metadata is represented by the
// migration SQL schema contract.
//
// Specification-as-code:
//   - ResourceDefinition fields, tenant settings, and queryable columns must be
//     backed by migration SQL.
//   - Filterable and sortable columns require supporting indexes.
func ValidateMetadataDir(dir string, resources []basemetadata.ResourceDefinition) ([]ValidationError, error) {
	upSQL, err := readUpMigrationSQL(dir)
	if err != nil {
		return nil, err
	}
	return ValidateMetadataSQL(upSQL, resources), nil
}

// ValidateMetadataSQL verifies that resource metadata is represented by the
// supplied migration SQL files. The files map key is used only in error output.
func ValidateMetadataSQL(files map[string]string, resources []basemetadata.ResourceDefinition) []ValidationError {
	columns := migrationColumnsFromFiles(files)
	indexes := migrationIndexes(files)
	var errs []ValidationError
	for _, resource := range resources {
		table := normalizeSQLName(resource.TableName)
		if table == "" {
			continue
		}
		resourceFile := table
		tableColumns, ok := columns[table]
		if !ok {
			errs = append(errs, ValidationError{File: resourceFile, Message: "metadata table is missing from migrations"})
			continue
		}
		for _, field := range resource.Fields {
			column := normalizeSQLName(field.DBColumn)
			if column == "" {
				continue
			}
			if _, ok := tableColumns[column]; !ok {
				errs = append(errs, ValidationError{File: resourceFile, Message: "metadata column is missing from migrations: " + column})
				continue
			}
			if (field.Filterable || field.Sortable) && resource.IndexPolicy != basemetadata.IndexPolicyWorkload {
				if !indexes.hasPrefix(table, []string{column}) {
					errs = append(errs, ValidationError{File: resourceFile, Message: "filter/sort column requires supporting index: " + column})
				}
			}
		}
		if resource.Tenant != nil && resource.Tenant.Enabled {
			column := normalizeSQLName(resource.Tenant.Column)
			if column == "" {
				column = "tenant_id"
			}
			if _, ok := tableColumns[column]; !ok {
				errs = append(errs, ValidationError{File: resourceFile, Message: "scope column is missing from migrations"})
			}
		}
	}
	return errs
}

// ValidateDir validates golang-migrate style SQL migration files.
//
// Release contract:
//   - Up/down migration pairs must be present.
//   - Destructive statements and unsafe schema changes are reported before
//     deployment.
//
// AI-MAINTENANCE-NOTE:
// This validator should report violations, not rewrite SQL.
func ValidateDir(dir string) ([]ValidationError, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	versions := map[string]map[string]string{}
	versionNames := map[string]string{}
	upSQL := map[string]string{}
	var errs []ValidationError
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationNameRE.FindStringSubmatch(entry.Name())
		if match == nil {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "migration file name must match <version>_<name>.(up|down).sql"})
			continue
		}
		path := filepath.Join(dir, entry.Name())
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(body)) == "" {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "migration file is empty"})
		}
		bodyText := string(body)
		generatedBaseline := strings.HasPrefix(bodyText, "-- Code generated by monkgen baseline. DO NOT EDIT.")
		if unsafeDrop(bodyText) && !strings.Contains(strings.ToLower(bodyText), "base:allow-drop") {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "unsafe DROP requires base:allow-drop annotation"})
		}
		if nonTransactionalStatement(bodyText) && !strings.Contains(strings.ToLower(bodyText), "base:non-transactional") {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "non-transactional statement requires base:non-transactional annotation"})
		}
		// A generated baseline is an exact schema snapshot, not a replayable
		// incremental migration. Preserve source database names and statements;
		// its safety is established by clean apply/down/reapply validation.
		if !generatedBaseline {
			for _, violation := range idempotencyViolations(bodyText) {
				errs = append(errs, ValidationError{File: entry.Name(), Message: violation})
			}
			for _, violation := range indexNameViolations(bodyText) {
				errs = append(errs, ValidationError{File: entry.Name(), Message: violation})
			}
			for _, violation := range constraintNameViolations(bodyText) {
				errs = append(errs, ValidationError{File: entry.Name(), Message: violation})
			}
		}
		if addNotNullColumn(bodyText) && !strings.Contains(strings.ToLower(bodyText), "base:not-null-backfill") {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "ADD COLUMN NOT NULL requires base:not-null-backfill annotation"})
		}
		version := match[1]
		name := match[2]
		direction := match[3]
		if direction == "up" {
			upSQL[entry.Name()] = bodyText
		}
		if direction == "down" && noOpRollback(bodyText) && !strings.Contains(strings.ToLower(bodyText), "base:irreversible") {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "no-op down migration requires base:irreversible annotation"})
		}
		if versionNames[version] != "" && versionNames[version] != name {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "duplicate migration version uses different names"})
		}
		versionNames[version] = name
		if versions[version] == nil {
			versions[version] = map[string]string{}
		}
		if versions[version][direction] != "" {
			errs = append(errs, ValidationError{File: entry.Name(), Message: "duplicate migration version and direction"})
		}
		versions[version][direction] = entry.Name()
	}
	for version, files := range versions {
		if files["up"] == "" {
			errs = append(errs, ValidationError{File: version, Message: "missing up migration"})
		}
		if files["down"] == "" {
			errs = append(errs, ValidationError{File: version, Message: "missing down migration"})
		}
	}
	indexes := migrationIndexes(upSQL)
	for file, sql := range upSQL {
		normalized := strings.ToLower(sql)
		if !strings.Contains(normalized, "base:allow-missing-fk-index") {
			for _, fk := range migrationForeignKeys(sql) {
				if !indexes.hasPrefix(fk.table, fk.columns) {
					errs = append(errs, ValidationError{File: file, Message: "foreign key column requires supporting index"})
				}
			}
		}
		if !strings.Contains(normalized, "base:allow-missing-policy-index") {
			for _, required := range migrationRequiredIndexes(sql) {
				if !indexes.hasPrefix(required.table, []string{required.column}) {
					errs = append(errs, ValidationError{File: file, Message: required.message})
				}
			}
		}
	}
	return errs, nil
}

// ValidateNoPersistentRoutines recursively scans authored SQL beneath root.
// Anonymous DO blocks, built-in function calls, extension-owned routines, and
// cleanup DROP statements are allowed; modules may not create persistent
// functions, procedures, or triggers.
func ValidateNoPersistentRoutines(root string) ([]ValidationError, error) {
	var errs []ValidationError
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".sql") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if persistentRoutineStatementRE.MatchString(stripSQLComments(string(body))) {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				rel = path
			}
			errs = append(errs, ValidationError{File: rel, Message: persistentRoutineViolation})
		}
		return nil
	})
	return errs, err
}

// IsPersistentRoutineViolation identifies the global hard-gate violation so
// validation profiles cannot suppress it.
func IsPersistentRoutineViolation(err ValidationError) bool {
	return err.Message == persistentRoutineViolation
}

func readUpMigrationSQL(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	upSQL := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationNameRE.FindStringSubmatch(entry.Name())
		if match == nil || match[3] != "up" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		upSQL[entry.Name()] = string(body)
	}
	return upSQL, nil
}

type requiredIndex struct {
	table   string
	column  string
	message string
}

func migrationRequiredIndexes(sql string) []requiredIndex {
	var required []requiredIndex
	for table, columns := range migrationColumns(sql) {
		for column := range columns {
			message := requiredIndexMessage(column)
			if message == "" {
				continue
			}
			required = append(required, requiredIndex{
				table:   table,
				column:  column,
				message: message,
			})
		}
	}
	return required
}

func requiredIndexMessage(column string) string {
	switch column {
	case "deleted_at":
		return "soft-delete column requires supporting index"
	case "created_at", "updated_at":
		return "cursor/sort column requires supporting index"
	default:
		return ""
	}
}

// TableColumns returns the normalized table-to-column inventory parsed from
// migration SQL files. Enterprise tenant wrappers use it to enforce
// scope-column policy without duplicating SQL parsing.
func TableColumns(files map[string]string) map[string][]string {
	out := map[string][]string{}
	for table, columns := range migrationColumnsFromFiles(files) {
		names := make([]string, 0, len(columns))
		for column := range columns {
			names = append(names, column)
		}
		out[table] = names
	}
	return out
}

// TableNotNullColumns returns the normalized table-to-column inventory of
// NOT NULL (or primary-key-implied) columns parsed from migration SQL files.
func TableNotNullColumns(files map[string]string) map[string][]string {
	set := migrationNotNullColumnsFromFiles(files)
	out := map[string][]string{}
	for table, columns := range set {
		names := make([]string, 0, len(columns))
		for column := range columns {
			names = append(names, column)
		}
		out[table] = names
	}
	return out
}

// HasSupportingIndex reports whether the migration SQL declares an index with
// the given column prefix on the table. Enterprise wrappers use it for
// scope-column index policy.
func HasSupportingIndex(files map[string]string, table string, columns ...string) bool {
	return migrationIndexes(files).hasPrefix(table, columns)
}

func migrationColumns(sql string) map[string]map[string]struct{} {
	tables := map[string]map[string]struct{}{}
	for _, statement := range splitSQLStatements(sql) {
		if match := createTableRE.FindStringSubmatch(statement); match != nil {
			table := normalizeSQLName(match[1])
			if table == "" {
				continue
			}
			if tables[table] == nil {
				tables[table] = map[string]struct{}{}
			}
			for _, part := range splitTopLevelComma(match[2]) {
				column := createTableColumnName(part)
				if column != "" {
					tables[table][column] = struct{}{}
				}
			}
			continue
		}
		if match := alterTableAddColumnRE.FindStringSubmatch(statement); match != nil {
			table := normalizeSQLName(match[1])
			column := normalizeSQLName(match[2])
			if table == "" || column == "" {
				continue
			}
			if tables[table] == nil {
				tables[table] = map[string]struct{}{}
			}
			tables[table][column] = struct{}{}
		}
	}
	return tables
}

func migrationColumnsFromFiles(files map[string]string) map[string]map[string]struct{} {
	out := map[string]map[string]struct{}{}
	for _, sql := range files {
		for table, columns := range migrationColumns(sql) {
			if out[table] == nil {
				out[table] = map[string]struct{}{}
			}
			for column := range columns {
				out[table][column] = struct{}{}
			}
		}
	}
	return out
}

type notNullColumnSet map[string]map[string]struct{}

func (s notNullColumnSet) has(table string, column string) bool {
	table = normalizeSQLName(table)
	column = normalizeSQLName(column)
	if table == "" || column == "" {
		return false
	}
	_, ok := s[table][column]
	return ok
}

func (s notNullColumnSet) add(table string, column string) {
	table = normalizeSQLName(table)
	column = normalizeSQLName(column)
	if table == "" || column == "" {
		return
	}
	if s[table] == nil {
		s[table] = map[string]struct{}{}
	}
	s[table][column] = struct{}{}
}

func migrationNotNullColumnsFromFiles(files map[string]string) notNullColumnSet {
	out := notNullColumnSet{}
	for _, sql := range files {
		for table, columns := range migrationNotNullColumns(sql) {
			for column := range columns {
				out.add(table, column)
			}
		}
	}
	return out
}

func migrationNotNullColumns(sql string) map[string]map[string]struct{} {
	out := map[string]map[string]struct{}{}
	for _, statement := range splitSQLStatements(sql) {
		if match := createTableRE.FindStringSubmatch(statement); match != nil {
			table := normalizeSQLName(match[1])
			if table == "" {
				continue
			}
			for _, part := range splitTopLevelComma(match[2]) {
				column := createTableColumnName(part)
				if column == "" {
					continue
				}
				lower := strings.ToLower(part)
				if strings.Contains(lower, "not null") || strings.Contains(lower, "primary key") {
					if out[table] == nil {
						out[table] = map[string]struct{}{}
					}
					out[table][column] = struct{}{}
				}
			}
			continue
		}
		if match := alterTableSetNotNullRE.FindStringSubmatch(statement); match != nil {
			table := normalizeSQLName(match[1])
			column := normalizeSQLName(match[2])
			if table == "" || column == "" {
				continue
			}
			if out[table] == nil {
				out[table] = map[string]struct{}{}
			}
			out[table][column] = struct{}{}
		}
	}
	return out
}

func createTableColumnName(part string) string {
	part = strings.TrimSpace(part)
	if part == "" {
		return ""
	}
	first := strings.ToLower(firstSQLIdentifier(part))
	switch first {
	case "", "constraint", "primary", "foreign", "unique", "check", "exclude":
		return ""
	default:
		return first
	}
}

func nonTransactionalStatement(sql string) bool {
	sql = strings.ToLower(sql)
	return strings.Contains(sql, "create index concurrently") ||
		strings.Contains(sql, "drop index concurrently") ||
		strings.Contains(sql, "alter type") && strings.Contains(sql, "add value")
}

func unsafeDrop(sql string) bool {
	sql = strings.ToLower(sql)
	return strings.Contains(sql, "drop table") ||
		strings.Contains(sql, "drop column") ||
		strings.Contains(sql, "drop type") ||
		strings.Contains(sql, "drop index")
}

func idempotencyViolations(sql string) []string {
	var violations []string
	for _, statement := range splitSQLStatements(sql) {
		normalized := stripSQLComments(statement)
		if strings.TrimSpace(normalized) == "" {
			continue
		}
		lower := strings.ToLower(normalized)
		if createTableStatementRE.MatchString(normalized) && !strings.Contains(lower, "create table if not exists") {
			violations = append(violations, "CREATE TABLE requires IF NOT EXISTS")
		}
		for _, match := range createIndexRE.FindAllStringSubmatch(normalized, -1) {
			if strings.TrimSpace(match[3]) == "" {
				violations = append(violations, "CREATE INDEX requires IF NOT EXISTS")
			}
		}
		if dropObjectStatementRE.MatchString(normalized) && !strings.Contains(lower, "drop table if exists") && !strings.Contains(lower, "drop index if exists") && !strings.Contains(lower, "drop type if exists") {
			violations = append(violations, "DROP TABLE/INDEX/TYPE requires IF EXISTS")
		}
		if addColumnStatementRE.MatchString(normalized) && !strings.Contains(lower, "add column if not exists") {
			violations = append(violations, "ADD COLUMN requires IF NOT EXISTS")
		}
		if dropColumnStatementRE.MatchString(normalized) && !strings.Contains(lower, "drop column if exists") {
			violations = append(violations, "DROP COLUMN requires IF EXISTS")
		}
	}
	return violations
}

func noOpRollback(sql string) bool {
	normalized := strings.TrimSpace(strings.ToLower(stripSQLComments(sql)))
	return normalized == ""
}

func stripSQLComments(sql string) string {
	lines := strings.Split(sql, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func indexNameViolations(sql string) []string {
	matches := createIndexRE.FindAllStringSubmatch(sql, -1)
	violations := make([]string, 0, len(matches))
	for _, match := range matches {
		unique := strings.TrimSpace(match[1]) != ""
		name := strings.Trim(strings.TrimSpace(match[4]), `"`)
		lowerName := strings.ToLower(name)
		if unique {
			if !strings.HasPrefix(lowerName, "uniq_") && !strings.HasPrefix(lowerName, "uq_") {
				violations = append(violations, "unique index name must start with uniq_ or uq_")
			}
			continue
		}
		if !strings.HasPrefix(lowerName, "idx_") {
			violations = append(violations, "index name must start with idx_")
		}
	}
	return violations
}

func constraintNameViolations(sql string) []string {
	matches := namedConstraintRE.FindAllStringSubmatch(sql, -1)
	violations := make([]string, 0, len(matches))
	for _, match := range matches {
		name := strings.Trim(strings.TrimSpace(match[1]), `"`)
		kind := strings.ToLower(strings.Join(strings.Fields(match[2]), " "))
		prefix := ""
		switch kind {
		case "foreign key":
			prefix = "fk_"
		case "check":
			prefix = "chk_"
		case "unique":
			prefix = "uq_"
		}
		if prefix != "" && !strings.HasPrefix(strings.ToLower(name), prefix) {
			violations = append(violations, "constraint name must start with "+prefix)
		}
	}
	return violations
}

func addNotNullColumn(sql string) bool {
	for _, statement := range strings.Split(sql, ";") {
		if addNotNullColumnRE.MatchString(statement) {
			return true
		}
	}
	return false
}

type fkRef struct {
	table   string
	columns []string
}

type indexSet map[string][][]string

func migrationIndexes(files map[string]string) indexSet {
	indexes := indexSet{}
	for _, sql := range files {
		for _, match := range createIndexColumnsRE.FindAllStringSubmatch(sql, -1) {
			table := normalizeSQLName(match[1])
			columns := normalizeColumnList(match[2])
			if table == "" || len(columns) == 0 {
				continue
			}
			indexes[table] = append(indexes[table], columns)
		}
	}
	return indexes
}

func (s indexSet) hasPrefix(table string, columns []string) bool {
	table = normalizeSQLName(table)
	for _, indexed := range s[table] {
		if len(indexed) < len(columns) {
			continue
		}
		match := true
		for i := range columns {
			if indexed[i] != columns[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func migrationForeignKeys(sql string) []fkRef {
	var refs []fkRef
	for _, statement := range splitSQLStatements(sql) {
		if match := createTableRE.FindStringSubmatch(statement); match != nil {
			table := normalizeSQLName(match[1])
			for _, part := range splitTopLevelComma(match[2]) {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if tableMatch := tableFKRE.FindStringSubmatch(part); tableMatch != nil {
					refs = append(refs, fkRef{table: table, columns: normalizeColumnList(tableMatch[1])})
					continue
				}
				if inlineReferencesRE.MatchString(part) {
					column := firstSQLIdentifier(part)
					if column != "" {
						refs = append(refs, fkRef{table: table, columns: []string{column}})
					}
				}
			}
			continue
		}
		if match := alterTableFKRE.FindStringSubmatch(statement); match != nil {
			refs = append(refs, fkRef{table: normalizeSQLName(match[1]), columns: normalizeColumnList(match[2])})
		}
	}
	return refs
}

func splitSQLStatements(sql string) []string {
	return strings.Split(sql, ";")
}

func splitTopLevelComma(s string) []string {
	var parts []string
	start := 0
	depth := 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func normalizeColumnList(raw string) []string {
	parts := strings.Split(raw, ",")
	columns := make([]string, 0, len(parts))
	for _, part := range parts {
		column := normalizeSQLName(part)
		if column != "" {
			columns = append(columns, column)
		}
	}
	return columns
}

func firstSQLIdentifier(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	return normalizeSQLName(fields[0])
}

func normalizeSQLName(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, `"`)
	raw = strings.TrimSpace(raw)
	if idx := strings.LastIndex(raw, "."); idx >= 0 {
		raw = raw[idx+1:]
	}
	return strings.ToLower(strings.Trim(raw, `"`))
}

// MustValidateDir returns an error when ValidateDir finds any violations.
func MustValidateDir(dir string) error {
	errs, err := ValidateDir(dir)
	if err != nil {
		return err
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("migration validation failed: %s: %s", errs[0].File, errs[0].Message)
}
