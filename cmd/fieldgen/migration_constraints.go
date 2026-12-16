package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func writeConstraintMigrations(dir string, tableName string, fields []fieldInfo) error {
	constraintSQL := buildConstraintSQL(tableName, fields)
	if constraintSQL == "" {
		return nil
	}
	name := "add_constraints_" + tableName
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
	if err := os.WriteFile(upPath, []byte(constraintSQL), 0o644); err != nil {
		return err
	}
	downSQL := buildConstraintDownSQL(tableName, fields)
	if strings.TrimSpace(downSQL) != "" {
		downSQL = "-- base:allow-drop\n" + downSQL
	}
	if err := os.WriteFile(downPath, []byte(downSQL), 0o644); err != nil {
		return err
	}
	return nil
}

func buildConstraintSQL(tableName string, fields []fieldInfo) string {
	constraints := collectFKConstraints(tableName, fields)
	enumConstraints := collectEnumConstraints(tableName, fields)
	if len(constraints) == 0 && len(enumConstraints) == 0 {
		return ""
	}
	var b strings.Builder
	for _, c := range constraints {
		b.WriteString("DO $$\nBEGIN\n")
		b.WriteString("  IF to_regclass('" + tableName + "') IS NOT NULL AND to_regclass('" + c.RefTable + "') IS NOT NULL THEN\n")
		b.WriteString("    IF NOT EXISTS (\n")
		b.WriteString("      SELECT 1 FROM pg_constraint WHERE conname = '" + c.Name + "'\n")
		b.WriteString("    ) THEN\n")
		columns := c.Columns
		if len(columns) == 0 {
			columns = []string{c.Column}
		}
		refColumns := c.RefColumns
		if len(refColumns) == 0 {
			refColumns = []string{c.RefColumn}
		}
		b.WriteString("      ALTER TABLE " + tableName + " ADD CONSTRAINT " + c.Name + " FOREIGN KEY (" + strings.Join(columns, ", ") + ") REFERENCES " + c.RefTable + "(" + strings.Join(refColumns, ", ") + ")")
		if c.OnDelete != "" {
			b.WriteString(" ON DELETE " + strings.ToUpper(c.OnDelete))
		}
		if c.OnUpdate != "" {
			b.WriteString(" ON UPDATE " + strings.ToUpper(c.OnUpdate))
		}
		b.WriteString(";\n")
		b.WriteString("    END IF;\n")
		b.WriteString("  END IF;\nEND $$;\n\n")
	}
	for _, c := range enumConstraints {
		b.WriteString("DO $$\nBEGIN\n")
		b.WriteString("  IF to_regclass('" + tableName + "') IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = '" + c.Name + "') THEN\n")
		b.WriteString("    ALTER TABLE " + tableName + " ADD CONSTRAINT " + c.Name + " CHECK (" + c.Column + " IN (" + strings.Join(c.Values, ", ") + "));\n")
		b.WriteString("  END IF;\nEND $$;\n\n")
	}
	return b.String()
}

func buildConstraintDownSQL(tableName string, fields []fieldInfo) string {
	constraints := collectFKConstraints(tableName, fields)
	enumConstraints := collectEnumConstraints(tableName, fields)
	if len(constraints) == 0 && len(enumConstraints) == 0 {
		return ""
	}
	var b strings.Builder
	for _, c := range constraints {
		b.WriteString("ALTER TABLE " + tableName + " DROP CONSTRAINT IF EXISTS " + c.Name + ";\n")
	}
	for _, c := range enumConstraints {
		b.WriteString("ALTER TABLE " + tableName + " DROP CONSTRAINT IF EXISTS " + c.Name + ";\n")
	}
	return b.String()
}

type enumConstraint struct {
	Name   string
	Column string
	Values []string
}

func collectEnumConstraints(tableName string, fields []fieldInfo) []enumConstraint {
	out := make([]enumConstraint, 0)
	for _, field := range fields {
		if field.Relation || len(field.EnumValues) == 0 {
			continue
		}
		values := make([]string, 0, len(field.EnumValues))
		for _, value := range field.EnumValues {
			values = append(values, "'"+strings.ReplaceAll(value, "'", "''")+"'")
		}
		out = append(out, enumConstraint{Name: fmt.Sprintf("chk_%s_%s", tableName, field.Column), Column: formatSQLColumn(field.Column), Values: values})
	}
	return out
}

func collectFKConstraints(tableName string, fields []fieldInfo) []fkConstraint {
	out := make([]fkConstraint, 0)
	seen := map[string]struct{}{}
	for _, f := range fields {
		if f.Relation || f.FKTable == "" {
			continue
		}
		refCol := f.FKColumn
		if refCol == "" {
			refCol = "id"
		}
		name := fmt.Sprintf("fk_%s_%s", tableName, f.Column)
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, fkConstraint{
			Name:       name,
			Column:     formatSQLColumn(f.Column),
			Columns:    formatSQLColumns(f.FKColumns),
			RefTable:   f.FKTable,
			RefColumn:  formatSQLColumn(refCol),
			RefColumns: formatSQLColumns(f.FKRefColumns),
			OnDelete:   f.FKOnDelete,
			OnUpdate:   f.FKOnUpdate,
		})
	}
	return out
}

func formatSQLColumns(columns []string) []string {
	out := make([]string, 0, len(columns))
	for _, column := range columns {
		out = append(out, formatSQLColumn(column))
	}
	return out
}
