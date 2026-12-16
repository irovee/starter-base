package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func hasVectorField(fields []fieldInfo) bool {
	for _, field := range fields {
		if field.Vector != nil {
			return true
		}
	}
	return false
}

func vectorIndexSQL(tableName string, fields []fieldInfo) []string {
	var out []string
	for _, field := range fields {
		if field.Vector == nil {
			continue
		}
		opclass := map[string]string{"cosine": "vector_cosine_ops", "l2": "vector_l2_ops", "inner_product": "vector_ip_ops"}[field.Vector.Distance]
		if field.Vector.Index == "hnsw" {
			out = append(out, fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s USING hnsw (%s %s);", vectorIndexName(tableName, field.Column), tableName, formatSQLColumn(field.Column), opclass))
		}
		if field.Vector.Index == "hnsw_partial" {
			for _, dimension := range field.Vector.AllowedDimensions {
				name := vectorDimensionIndexName(tableName, field.Column, dimension)
				castType := "vector"
				projectionOpclass := opclass
				if dimension > 2000 {
					castType = "halfvec"
					projectionOpclass = map[string]string{"cosine": "halfvec_cosine_ops", "l2": "halfvec_l2_ops", "inner_product": "halfvec_ip_ops"}[field.Vector.Distance]
				}
				out = append(out, fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s USING hnsw ((%s::%s(%d)) %s) WHERE dimension = %d AND deleted_at IS NULL;", name, tableName, formatSQLColumn(field.Column), castType, dimension, projectionOpclass, dimension))
			}
		}
	}
	return out
}

func vectorDimensionIndexName(tableName, column string, dimension int) string {
	return fmt.Sprintf("idx_%s_%s_%d_hnsw", tableName, column, dimension)
}

func vectorIndexName(tableName, column string) string {
	return fmt.Sprintf("idx_%s_%s_hnsw", tableName, column)
}

func writeIndexMigrations(dir string, tableName string, fields []fieldInfo) error {
	indexSQL := buildIndexSQL(tableName, fields)
	if indexSQL == "" {
		return nil
	}
	name := "add_indexes_" + tableName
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
	if err := os.WriteFile(upPath, []byte(indexSQL), 0o644); err != nil {
		return err
	}
	downSQL := buildIndexDownSQL(tableName, fields)
	if strings.TrimSpace(downSQL) != "" {
		downSQL = "-- base:allow-drop\n" + downSQL
	}
	if err := os.WriteFile(downPath, []byte(downSQL), 0o644); err != nil {
		return err
	}
	return nil
}

func collectUniqueIndexes(tableName string, fields []fieldInfo) []sqlIndex {
	type uniqueIndexCol struct {
		Scope    string
		Column   string
		Priority int
		Order    int
		Where    string
	}
	indexes := map[string][]uniqueIndexCol{}
	order := 0
	for _, f := range fields {
		if f.Relation {
			continue
		}
		specs := f.UniqueSpecs
		if len(specs) == 0 {
			if f.UniqueIndex != "" {
				specs = []indexSpec{{Name: f.UniqueIndex, Priority: f.UniquePriority}}
			} else if f.Unique {
				specs = []indexSpec{{Name: fmt.Sprintf("uniq_%s_%s", tableName, f.Column), Priority: f.UniquePriority}}
			}
		}
		for _, spec := range specs {
			name := spec.Name
			if name == "" {
				name = fmt.Sprintf("uniq_%s_%s", tableName, f.Column)
			}
			if strings.HasPrefix(name, "idx_") {
				name = "uniq_" + strings.TrimPrefix(name, "idx_")
			} else if strings.HasPrefix(name, "ux_") {
				name = "uniq_" + strings.TrimPrefix(name, "ux_")
			}
			indexes[name] = append(indexes[name], uniqueIndexCol{
				Scope:    spec.Scope,
				Column:   f.Column,
				Priority: spec.Priority,
				Order:    order,
				Where:    spec.Where,
			})
			order++
		}
	}
	if len(indexes) == 0 {
		return nil
	}
	names := make([]string, 0, len(indexes))
	for name := range indexes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]sqlIndex, 0, len(names))
	for _, name := range names {
		cols := indexes[name]
		sort.Slice(cols, func(i, j int) bool {
			pi := cols[i].Priority
			pj := cols[j].Priority
			if pi == 0 {
				pi = 1000 + cols[i].Order
			}
			if pj == 0 {
				pj = 1000 + cols[j].Order
			}
			if pi == pj {
				return cols[i].Order < cols[j].Order
			}
			return pi < pj
		})
		colNames := make([]string, 0, len(cols))
		where := ""
		for _, col := range cols {
			colNames = append(colNames, formatSQLColumn(col.Column))
			if where == "" && col.Where != "" {
				where = col.Where
			}
		}
		out = append(out, sqlIndex{
			Scope:   cols[0].Scope,
			Name:    name,
			Columns: colNames,
			Where:   where,
		})
	}
	return out
}

func buildIndexSQL(tableName string, fields []fieldInfo) string {
	indexes := collectNormalIndexes(tableName, fields)
	uniqueIndexes := collectUniqueIndexes(tableName, fields)
	vectorIndexes := vectorIndexSQL(tableName, fields)
	if len(indexes) == 0 && len(uniqueIndexes) == 0 && len(vectorIndexes) == 0 {
		return ""
	}
	var b strings.Builder
	for _, idx := range indexes {
		b.WriteString(renderIndexSQL(tableName, fields, idx, false) + "\n")
	}
	for _, idx := range uniqueIndexes {
		b.WriteString(renderIndexSQL(tableName, fields, idx, true) + "\n")
	}
	for _, stmt := range vectorIndexes {
		b.WriteString(stmt + "\n")
	}
	return b.String()
}

func renderIndexSQL(tableName string, fields []fieldInfo, idx sqlIndex, unique bool) string {
	kind := ""
	predicates := []string{}
	if unique {
		kind = "UNIQUE "
		if hasColumn(fields, "deleted_at") && idx.Scope != "all_rows" && !isTenantReferenceIdentityIndex(idx) {
			predicates = append(predicates, "deleted_at IS NULL")
		}
	}
	if idx.Where != "" {
		where := idx.Where
		if unique {
			where = "(" + where + ")"
		}
		predicates = append(predicates, where)
	}
	predicate := ""
	if len(predicates) > 0 {
		predicate = " WHERE " + strings.Join(predicates, " AND ")
	}
	return fmt.Sprintf("CREATE %sINDEX IF NOT EXISTS %s ON %s (%s)%s;", kind, idx.Name, tableName, strings.Join(idx.Columns, ", "), predicate)
}

func isTenantReferenceIdentityIndex(index sqlIndex) bool {
	return len(index.Columns) >= 2 && index.Columns[0] == "id" && index.Columns[len(index.Columns)-1] == "tenant_id"
}

func buildIndexDownSQL(tableName string, fields []fieldInfo) string {
	indexes := collectNormalIndexes(tableName, fields)
	indexes = append(indexes, collectUniqueIndexes(tableName, fields)...)
	if len(indexes) == 0 && !hasVectorField(fields) {
		return ""
	}
	var b strings.Builder
	for i, idx := range indexes {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("DROP INDEX IF EXISTS %s;\n", idx.Name))
	}
	for _, field := range fields {
		if field.Vector != nil && field.Vector.Index == "hnsw" {
			b.WriteString("\nDROP INDEX IF EXISTS " + vectorIndexName(tableName, field.Column) + ";\n")
		}
		if field.Vector != nil && field.Vector.Index == "hnsw_partial" {
			for _, dimension := range field.Vector.AllowedDimensions {
				b.WriteString("\nDROP INDEX IF EXISTS " + vectorDimensionIndexName(tableName, field.Column, dimension) + ";\n")
			}
		}
	}
	return b.String()
}

func collectNormalIndexes(tableName string, fields []fieldInfo) []sqlIndex {
	type normalIndexCol struct {
		Column    string
		Priority  int
		Order     int
		Where     string
		Direction string
	}
	indexes := map[string][]normalIndexCol{}
	order := 0
	for _, f := range fields {
		if f.Relation {
			continue
		}
		specs := f.IndexSpecs
		if len(specs) == 0 && f.Index {
			specs = []indexSpec{{Name: f.IndexName, Priority: f.IndexPriority}}
		}
		for _, spec := range specs {
			name := spec.Name
			if name == "" {
				name = fmt.Sprintf("idx_%s_%s", tableName, f.Column)
			}
			indexes[name] = append(indexes[name], normalIndexCol{
				Column:    f.Column,
				Priority:  spec.Priority,
				Order:     order,
				Where:     spec.Where,
				Direction: spec.Direction,
			})
			order++
		}
	}
	for _, f := range fields {
		if f.Relation || len(f.FKColumns) < 2 {
			continue
		}
		name := fmt.Sprintf("idx_%s_%s", tableName, strings.Join(f.FKColumns, "_"))
		if _, exists := indexes[name]; exists {
			continue
		}
		for priority, column := range f.FKColumns {
			indexes[name] = append(indexes[name], normalIndexCol{
				Column:   column,
				Priority: priority + 1,
				Order:    order,
			})
			order++
		}
	}
	for _, f := range fields {
		if f.Relation || !requiresPolicyIndex(f.Column) || suppressesPolicyIndex(fields, f.Column) {
			continue
		}
		name := fmt.Sprintf("idx_%s_%s", tableName, f.Column)
		alreadyCovered := false
		for _, cols := range indexes {
			if len(cols) == 1 && cols[0].Column == f.Column {
				alreadyCovered = true
				break
			}
		}
		if alreadyCovered {
			continue
		}
		if _, ok := indexes[name]; ok {
			continue
		}
		indexes[name] = append(indexes[name], normalIndexCol{
			Column: f.Column,
			Order:  order,
		})
		order++
	}
	if len(indexes) == 0 {
		return nil
	}
	names := make([]string, 0, len(indexes))
	for name := range indexes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]sqlIndex, 0, len(names))
	for _, name := range names {
		cols := indexes[name]
		sort.Slice(cols, func(i, j int) bool {
			pi := cols[i].Priority
			pj := cols[j].Priority
			if pi == 0 {
				pi = 1000 + cols[i].Order
			}
			if pj == 0 {
				pj = 1000 + cols[j].Order
			}
			if pi == pj {
				return cols[i].Order < cols[j].Order
			}
			return pi < pj
		})
		colNames := make([]string, 0, len(cols))
		where := ""
		for _, col := range cols {
			column := formatSQLColumn(col.Column)
			if col.Direction == "ASC" || col.Direction == "DESC" {
				column += " " + col.Direction
			}
			colNames = append(colNames, column)
			if where == "" && strings.TrimSpace(col.Where) != "" {
				where = col.Where
			}
		}
		out = append(out, sqlIndex{
			Name:    name,
			Columns: colNames,
			Where:   where,
		})
	}
	return out
}

func suppressesPolicyIndex(fields []fieldInfo, column string) bool {
	if column == "tenant_id" {
		return false
	}
	// Workload policy is projected by clearing unnamed field indexes. Audit
	// columns under the default policy retain their generated index marker.
	for _, field := range fields {
		if field.Column == column {
			return !field.Index && (column == "created_at" || column == "updated_at" || column == "deleted_at")
		}
	}
	return false
}

func requiresPolicyIndex(column string) bool {
	switch column {
	case "tenant_id", "deleted_at", "created_at", "updated_at":
		return true
	default:
		return false
	}
}
