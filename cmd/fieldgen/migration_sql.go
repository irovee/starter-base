package main

import (
	"go/ast"
	"strings"
)

func formatSQLDefault(f fieldInfo, def string) string {
	if def == "" {
		return def
	}
	if isBooleanColumn(f) && isEmptyStringLiteral(def) {
		return "FALSE"
	}
	if isQuotedLiteral(def) || isNumericLiteral(def) || isBooleanLiteral(def) || isSQLKeywordDefault(def) || strings.Contains(def, "(") || strings.Contains(def, ")") || strings.Contains(def, "::") {
		return def
	}
	colType := sqlTypeForField(f)
	if strings.HasPrefix(colType, "VARCHAR") || colType == "TEXT" {
		return "'" + def + "'"
	}
	return def
}

func isBooleanColumn(f fieldInfo) bool {
	return strings.EqualFold(sqlTypeForField(f), "BOOLEAN")
}

func isEmptyStringLiteral(def string) bool {
	return def == "''" || def == "\"\""
}

func isQuotedLiteral(def string) bool {
	return (strings.HasPrefix(def, "'") && strings.HasSuffix(def, "'")) || (strings.HasPrefix(def, "\"") && strings.HasSuffix(def, "\""))
}

func isNumericLiteral(def string) bool {
	if def == "" {
		return false
	}
	for i, r := range def {
		if i == 0 && (r == '-' || r == '+') {
			continue
		}
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func isBooleanLiteral(def string) bool {
	switch strings.ToLower(def) {
	case "true", "false":
		return true
	default:
		return false
	}
}

func isSQLKeywordDefault(def string) bool {
	switch strings.ToUpper(def) {
	case "NULL", "CURRENT_TIMESTAMP", "NOW()", "LOCALTIME", "LOCALTIMESTAMP":
		return true
	default:
		return false
	}
}

func formatSQLColumn(name string) string {
	if name == "" {
		return name
	}
	if isSQLReservedWord(name) {
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
	return name
}

func isSQLReservedWord(name string) bool {
	switch strings.ToUpper(name) {
	case "ALL", "ANALYSE", "ANALYZE", "AND", "ANY", "ARRAY", "AS", "ASC", "ASYMMETRIC",
		"AUTHORIZATION", "BINARY", "BOTH", "CASE", "CAST", "CHECK", "COLLATE", "COLUMN",
		"CONSTRAINT", "CREATE", "CROSS", "CURRENT_DATE", "CURRENT_ROLE", "CURRENT_TIME",
		"CURRENT_TIMESTAMP", "CURRENT_USER", "DEFAULT", "DEFERRABLE", "DESC", "DISTINCT",
		"DO", "ELSE", "END", "EXCEPT", "FALSE", "FOR", "FOREIGN", "FREEZE", "FROM",
		"FULL", "GRANT", "GROUP", "HAVING", "ILIKE", "IN", "INITIALLY", "INNER", "INTERSECT",
		"INTO", "IS", "ISNULL", "JOIN", "LEADING", "LEFT", "LIKE", "LIMIT", "LOCALTIME",
		"LOCALTIMESTAMP", "NATURAL", "NEW", "NOT", "NOTNULL", "NULL", "OFF", "OFFSET",
		"OLD", "ON", "ONLY", "OR", "ORDER", "OUTER", "OVERLAPS", "PLACING", "PRIMARY",
		"REFERENCES", "RIGHT", "SELECT", "SESSION_USER", "SIMILAR", "SOME", "SYMMETRIC",
		"TABLE", "THEN", "TO", "TRAILING", "TRUE", "UNION", "UNIQUE", "USER", "USING",
		"VARIADIC", "VERBOSE", "WHEN", "WHERE", "WINDOW", "WITH":
		return true
	default:
		return false
	}
}

func sqlTypeForField(f fieldInfo) string {
	if f.GormType != "" {
		return strings.ToUpper(f.GormType)
	}
	switch t := f.TypeExpr.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			if f.GormSize != "" {
				return "VARCHAR(" + f.GormSize + ")"
			}
			return "TEXT"
		case "int", "int32", "uint", "uint32":
			return "INTEGER"
		case "int64", "uint64":
			return "BIGINT"
		case "float32", "float64":
			return "DOUBLE PRECISION"
		case "bool":
			return "BOOLEAN"
		}
	case *ast.SelectorExpr:
		if fieldIsTime(f) {
			return "TIMESTAMPTZ"
		}
	case *ast.StarExpr:
		// Support pointer fields (e.g. *time.Time) by resolving the element type.
		f2 := f
		f2.TypeExpr = t.X
		return sqlTypeForField(f2)
	}
	return ""
}
