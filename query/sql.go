package query

import "strings"

// Direction is the normalized SQL sort direction used by query builders.
type Direction string

const (
	// ASC sorts values in ascending order.
	ASC Direction = "ASC"
	// DESC sorts values in descending order.
	DESC Direction = "DESC"
)

// OrderClause returns a normalized ORDER BY fragment for an already-validated
// column or SQL expression.
func OrderClause(column string, desc bool) string {
	if desc {
		return strings.TrimSpace(column) + " " + string(DESC)
	}
	return strings.TrimSpace(column) + " " + string(ASC)
}

// ComparisonClause returns a parameterized comparison fragment for an
// already-validated column and operator.
func ComparisonClause(column string, op string) string {
	return strings.TrimSpace(column) + " " + strings.TrimSpace(op) + " ?"
}
