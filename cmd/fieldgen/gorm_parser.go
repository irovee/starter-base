package main

import (
	"strconv"
	"strings"
)

func parseGormAttrs(tag string) gormAttrs {
	var out gormAttrs
	if tag == "" {
		return out
	}
	lastSpecKind := ""
	lastSpecIdx := -1
	parts := strings.Split(tag, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, ":") {
			kv := strings.SplitN(part, ":", 2)
			key := strings.ToLower(strings.TrimSpace(kv[0]))
			val := strings.TrimSpace(kv[1])
			switch key {
			case "check":
				name, expression, _ := strings.Cut(val, ",")
				out.Checks = append(out.Checks, checkConstraint{Name: strings.TrimSpace(name), Expression: strings.TrimSpace(expression)})
			case "column":
				out.Column = val
			case "type":
				out.Type = val
			case "size":
				out.Size = val
			case "default":
				out.Default = val
			case "fk", "foreignkey", "foreign_key":
				table, columns := parseForeignKeyTarget(val)
				out.FKTable = table
				out.FKColumns = columns
				if len(columns) > 0 {
					out.FKColumn = columns[0]
				}
			case "fk_columns", "foreign_key_columns":
				out.FKLocalColumns = splitColumns(val)
			case "on_delete", "ondelete":
				out.FKOnDelete = val
			case "on_update", "onupdate":
				out.FKOnUpdate = val
			case "uniqueindex", "unique_index":
				name, priority, where := parseIndexTag(val)
				out.UniqueSpecs = append(out.UniqueSpecs, indexSpec{Name: name, Priority: priority, Where: where, Scope: parseIndexScope(val)})
				lastSpecKind = "unique"
				lastSpecIdx = len(out.UniqueSpecs) - 1
				if name != "" {
					out.UniqueIndex = name
				}
				if priority > 0 {
					out.UniquePriority = priority
				}
				out.Unique = true
			case "index":
				out.Index = true
				name, priority, where := parseIndexTag(val)
				out.IndexSpecs = append(out.IndexSpecs, indexSpec{Name: name, Priority: priority, Where: where})
				lastSpecKind = "index"
				lastSpecIdx = len(out.IndexSpecs) - 1
				if name != "" {
					out.IndexName = name
				}
				if priority > 0 {
					out.IndexPriority = priority
				}
			case "priority":
				if p := parsePositiveInt(val); p > 0 {
					if lastSpecKind == "unique" && lastSpecIdx >= 0 && lastSpecIdx < len(out.UniqueSpecs) {
						out.UniqueSpecs[lastSpecIdx].Priority = p
						out.UniquePriority = p
					} else if lastSpecKind == "index" && lastSpecIdx >= 0 && lastSpecIdx < len(out.IndexSpecs) {
						out.IndexSpecs[lastSpecIdx].Priority = p
						out.IndexPriority = p
					}
				}
			}
			continue
		}
		normalized := strings.ReplaceAll(strings.ToLower(part), " ", "")
		switch normalized {
		case "primarykey", "primary_key":
			out.PrimaryKey = true
		case "notnull":
			out.NotNull = true
		case "index":
			out.Index = true
			out.IndexSpecs = append(out.IndexSpecs, indexSpec{})
			lastSpecKind = "index"
			lastSpecIdx = len(out.IndexSpecs) - 1
		case "unique":
			out.Unique = true
		case "uniqueindex", "unique_index":
			out.Unique = true
			out.UniqueSpecs = append(out.UniqueSpecs, indexSpec{})
			lastSpecKind = "unique"
			lastSpecIdx = len(out.UniqueSpecs) - 1
		}
		if strings.Contains(normalized, "notnull") {
			out.NotNull = true
		}
	}
	if len(out.IndexSpecs) > 0 {
		out.Index = true
	}
	if len(out.UniqueSpecs) > 0 {
		out.Unique = true
	}
	return out
}

func parseForeignKeyTarget(raw string) (string, []string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.Contains(raw, "(") && strings.HasSuffix(raw, ")") {
		parts := strings.SplitN(raw, "(", 2)
		table := strings.TrimSpace(parts[0])
		columns := splitColumns(strings.TrimSuffix(strings.TrimSpace(parts[1]), ")"))
		if len(columns) == 0 {
			columns = []string{"id"}
		}
		return table, columns
	}
	if strings.Contains(raw, ".") {
		parts := strings.SplitN(raw, ".", 2)
		table := strings.TrimSpace(parts[0])
		col := strings.TrimSpace(parts[1])
		if col == "" {
			col = "id"
		}
		return table, []string{col}
	}
	return raw, []string{"id"}
}

func splitColumns(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func parseIndexTag(raw string) (string, int, string) {
	if raw == "" {
		return "", 0, ""
	}
	parts := strings.Split(raw, ",")
	name := ""
	priority := 0
	where := ""
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, ":") {
			kv := strings.SplitN(part, ":", 2)
			key := strings.ToLower(strings.TrimSpace(kv[0]))
			val := strings.TrimSpace(kv[1])
			if key == "priority" {
				priority = parsePositiveInt(val)
			} else if key == "where" {
				where = val
			}
			continue
		}
		if i == 0 {
			name = part
		}
	}
	return name, priority, where
}

func parsePositiveInt(raw string) int {
	if raw == "" {
		return 0
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val < 0 {
		return 0
	}
	return val
}

func parseIndexScope(raw string) string {
	scope := ""
	found := false
	for _, part := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), ":")
		if ok && strings.EqualFold(key, "scope") {
			if found || strings.TrimSpace(value) == "" {
				return "invalid_scope_declaration"
			}
			scope = strings.TrimSpace(value)
			found = true
		}
	}
	return scope
}
