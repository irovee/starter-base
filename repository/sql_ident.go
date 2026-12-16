package repository

import "strings"

// Ident quotes an SQL identifier unless it already appears quoted.
//
// Dotted identifiers are quoted segment-by-segment. Callers must still pass only
// metadata-approved identifiers; this helper is not an authorization layer.
//
// SECURITY-CONTRACT:
// Quoting is not validation. Resolve public fields through metadata/query
// allowlists before calling this helper.
func Ident(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return name
	}
	if strings.Contains(name, "\"") {
		return name
	}
	if strings.Contains(name, ".") {
		parts := strings.Split(name, ".")
		for i, part := range parts {
			parts[i] = Ident(part)
		}
		return strings.Join(parts, ".")
	}
	return `"` + name + `"`
}

// ColumnRef returns a quoted table.column reference.
//
// AI-MAINTENANCE-NOTE:
// Do not concatenate request fields into SQL and then call ColumnRef. The input
// must already be metadata-approved.
func ColumnRef(table string, column string) string {
	column = strings.TrimSpace(column)
	if column == "" {
		return column
	}
	if table == "" || strings.Contains(column, ".") {
		return Ident(column)
	}
	return Ident(table) + "." + Ident(column)
}

// TableStar returns a quoted table.* reference.
func TableStar(table string) string {
	table = strings.TrimSpace(table)
	if table == "" {
		return "*"
	}
	return Ident(table) + ".*"
}

// SelectAlias returns a quoted SELECT expression with an alias.
func SelectAlias(table string, column string, alias string) string {
	return ColumnRef(table, column) + " AS " + Ident(alias)
}

// SelectRelationAlias returns the alias form GORM uses for nested relation
// hydration.
func SelectRelationAlias(alias string, column string) string {
	return SelectAlias(alias, column, alias+"__"+column)
}

// RawQualifiedColumn returns an unquoted table.column string for APIs that
// expect raw GORM column paths.
func RawQualifiedColumn(table string, column string) string {
	column = strings.TrimSpace(column)
	if column == "" {
		return column
	}
	if table == "" || strings.Contains(column, ".") {
		return column
	}
	return table + "." + column
}
