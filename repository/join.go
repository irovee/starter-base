package repository

import "github.com/irovee/starter-base/basemetadata"

// JoinSQL builds a left join statement from table/alias and join columns.
func JoinSQL(table, alias, parent, remote string) string {
	if table == "" || alias == "" || parent == "" || remote == "" {
		return ""
	}
	return "LEFT JOIN " + table + " AS " + Ident(alias) + " ON " + ColumnRef(alias, remote) + " = " + Ident(parent)
}

// SelectAllColumns builds aliased select columns for a relation.
func SelectAllColumns[T interface{ Column() string }](alias string, fields []T) []string {
	if alias == "" || len(fields) == 0 {
		return nil
	}
	cols := make([]string, 0, len(fields))
	for _, field := range fields {
		col := field.Column()
		if col == "" {
			continue
		}
		cols = append(cols, SelectRelationAlias(alias, col))
	}
	return cols
}

// SelectAllColumnsFromDefinition builds aliased select columns from a resource definition.
func SelectAllColumnsFromDefinition(alias string, def basemetadata.ResourceDefinition) []string {
	if alias == "" {
		return nil
	}
	cols := make([]string, 0, len(def.Fields))
	for _, name := range basemetadata.SelectableFieldNames(def) {
		cols = append(cols, SelectRelationAlias(alias, name))
	}
	return cols
}
