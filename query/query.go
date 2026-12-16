package query

import (
	"fmt"
	"reflect"
	"strings"

	"gorm.io/gorm"
)

// Query is the normalized representation of a list/read request after HTTP
// parsing and metadata validation.
//
// K is the domain-specific field type, usually the generated FilterField. The
// repository layer resolves K to SQL columns, so handlers never need to accept
// raw column names from callers.
type Query[K comparable] struct {
	Filter         Expr[K]
	Select         []K
	Sort           []Sort[K]
	Page           *Page
	Cursor         *CursorPage[K]
	Includes       []Include
	IncludeDeleted bool
	Count          bool
	Total          *int64
	ParseError     error
}

// Op is the normalized filter operator understood by repository predicate
// builders.
type Op string

const (
	// Eq compares a field for equality.
	Eq Op = "="
	// Ne compares a field for inequality.
	Ne Op = "!="
	// Gt compares a field as greater-than.
	Gt Op = ">"
	// Gte compares a field as greater-than-or-equal.
	Gte Op = ">="
	// Lt compares a field as less-than.
	Lt Op = "<"
	// Lte compares a field as less-than-or-equal.
	Lte Op = "<="
	// Like performs a SQL LIKE match.
	Like Op = "LIKE"
	// In compares a field against a non-empty list of values.
	In Op = "IN"
	// IsNull checks for SQL NULL.
	IsNull Op = "IS NULL"
	// NotNull checks for SQL NOT NULL.
	NotNull Op = "IS NOT NULL"
)

// Expr is the internal filter expression tree used by parsers and repositories.
type Expr[K comparable] interface{ isExpr() }

// And combines child expressions with SQL AND semantics.
type And[K comparable] struct{ Items []Expr[K] }

// Or combines child expressions with SQL OR semantics.
type Or[K comparable] struct{ Items []Expr[K] }

// Not negates one child expression.
type Not[K comparable] struct{ Item Expr[K] }

// Cond is a single field/operator/value filter condition.
type Cond[K comparable] struct {
	Field K // API key (e.g. "status")
	Op    Op
	Value any
}

func (And[K]) isExpr()  {}
func (Or[K]) isExpr()   {}
func (Not[K]) isExpr()  {}
func (Cond[K]) isExpr() {}

// AND builds a conjunction expression.
func AND[K comparable](e ...Expr[K]) Expr[K] { return And[K]{Items: e} }

// OR builds a disjunction expression.
func OR[K comparable](e ...Expr[K]) Expr[K] { return Or[K]{Items: e} }

// NOT builds a negated expression.
func NOT[K comparable](e Expr[K]) Expr[K] { return Not[K]{Item: e} }

// C builds a single field condition.
func C[K comparable](f K, o Op, v any) Expr[K] {
	return Cond[K]{Field: f, Op: o, Value: v}
}

// Sort describes a stable, typed order-by instruction.
type Sort[K comparable] struct {
	Field K // API key
	Desc  bool
}

// Include describes a relation to load and optionally the relation fields to
// project. Children represent nested relation paths such as comments.author.
type Include struct {
	Name           string    // "address"
	Fields         []string  // optional: ["city", "pin"]
	Children       []Include // optional nested includes
	Full           bool      // include full object even in fields mode
	IncludeDeleted bool      // include soft-deleted related rows
}

// FieldResolver maps a typed API field to a database column or SQL expression.
type FieldResolver[K comparable] interface {
	Column(field K) string
}

// FieldResolverFunc adapts a function into a FieldResolver.
type FieldResolverFunc[K comparable] func(K) string

// Column resolves the typed field to its database column.
func (f FieldResolverFunc[K]) Column(field K) string { return f(field) }

// PredicateResolver can override SQL generation for specific filter fields.
type PredicateResolver[K comparable] func(field K, op Op, value any) (sql string, args []any, handled bool, err error)

// FilterValueResolver coerces a public filter value before it reaches SQL.
type FilterValueResolver func(field string, op Op, value any) (any, error)

// RelationFilterValueResolver coerces relation filter values by relation alias.
type RelationFilterValueResolver func(relation, field string, op Op, value any) (any, error)

// FieldProvider maps raw field names to DB column names.
type FieldProvider interface {
	Column(field string) (string, bool)
}

// FieldProviderFunc adapts a function to FieldProvider.
type FieldProviderFunc func(string) (string, bool)

func (f FieldProviderFunc) Column(field string) (string, bool) { return f(field) }

// FieldSet defines allowed fields and exposes Column/Provider helpers.
type FieldSet[K ~string, V interface{ Column() string }] struct {
	Allowed map[K]V
}

// NewFieldSet creates a typed allowlist for field-to-column resolution.
func NewFieldSet[K ~string, V interface{ Column() string }](allowed map[K]V) FieldSet[K, V] {
	return FieldSet[K, V]{Allowed: allowed}
}

// Column returns the database column for an allowed field, or an empty string
// when the field is not in the allowlist.
func (s FieldSet[K, V]) Column(field K) string {
	value, ok := s.Allowed[field]
	if !ok {
		return ""
	}
	return value.Column()
}

// Provider exposes the field set as a raw string provider for relation metadata.
func (s FieldSet[K, V]) Provider() FieldProvider {
	return FieldProviderFunc(func(field string) (string, bool) {
		col := s.Column(K(field))
		if col == "" {
			return "", false
		}
		return col, true
	})
}

// RootFilterResolverFromMap builds a resolver from a key map.
func RootFilterResolverFromMap[K comparable](fields map[string]K) func(string) (K, bool) {
	return func(key string) (K, bool) {
		field, ok := fields[key]
		return field, ok
	}
}

// RootFieldsFromAllowed builds a root filter map from allowed fields.
func RootFieldsFromAllowed[K ~string, V interface{ Column() string }](allowed map[K]V) map[string]K {
	out := make(map[string]K, len(allowed))
	for k := range allowed {
		out[string(k)] = k
	}
	return out
}

// ColumnFromMap returns the column for an allowed field map.
func ColumnFromMap[K comparable, V interface{ Column() string }](field K, allowed map[K]V) string {
	value, ok := allowed[field]
	if !ok {
		return ""
	}
	return value.Column()
}

// ProviderFromTypedColumn adapts a typed Column function into a FieldProvider.
func ProviderFromTypedColumn[K ~string](fn func(K) string) FieldProvider {
	return FieldProviderFunc(func(field string) (string, bool) {
		col := fn(K(field))
		if col == "" {
			return "", false
		}
		return col, true
	})
}

// IncludeFn applies one include path to a GORM statement.
type IncludeFn func(*gorm.DB, Include) (*gorm.DB, error)

// IncludeRegistry maps public include aliases to GORM include handlers.
type IncludeRegistry map[string]IncludeFn

// Apply applies filters, projection, sorting, pagination, and includes to a
// GORM query using the default predicate builder.
func Apply[K comparable](
	db *gorm.DB,
	model any,
	q Query[K],
	fields FieldResolver[K],
	includes IncludeRegistry,
) (*gorm.DB, error) {
	return ApplyWithPredicate(db, model, q, fields, includes, nil)
}

// ApplyWithPredicate applies a Query to a GORM statement and allows callers to
// intercept predicate generation for custom or computed fields.
func ApplyWithPredicate[K comparable](
	db *gorm.DB,
	model any,
	q Query[K],
	fields FieldResolver[K],
	includes IncludeRegistry,
	predicate PredicateResolver[K],
) (*gorm.DB, error) {
	if q.ParseError != nil {
		return nil, q.ParseError
	}
	tx := db.Model(model)

	if q.Filter != nil {
		sql, args, err := buildExpr(q.Filter, fields, predicate)
		if err != nil {
			return nil, err
		}
		tx = tx.Where(sql, args...)
	}

	if len(q.Select) > 0 {
		cols := make([]string, 0, len(q.Select))
		for _, f := range q.Select {
			col := fields.Column(f)
			if col == "" {
				return nil, fmt.Errorf("select field not allowed: %v", f)
			}
			cols = append(cols, col)
		}
		tx = tx.Select(cols)
	}

	for _, s := range q.Sort {
		col := fields.Column(s.Field)
		if col == "" {
			return nil, fmt.Errorf("sort field not allowed: %v", s.Field)
		}
		tx = tx.Order(OrderClause(col, s.Desc))
	}

	if q.Cursor != nil {
		col := q.Cursor.Column
		if col == "" {
			col = fields.Column(q.Cursor.Field)
		}
		if col == "" {
			return nil, fmt.Errorf("cursor field not allowed")
		}
		if q.Cursor.After != "" {
			op := ">"
			if q.Cursor.Desc {
				op = "<"
			}
			tx = tx.Where(ComparisonClause(col, op), q.Cursor.After)
		}
		if q.Cursor.Before != "" {
			op := "<"
			if q.Cursor.Desc {
				op = ">"
			}
			tx = tx.Where(ComparisonClause(col, op), q.Cursor.Before)
		}
		tx = tx.Order(OrderClause(col, q.Cursor.Desc)).Limit(q.Cursor.Limit)
	} else if q.Page != nil {
		tx = tx.Limit(q.Page.Limit).Offset(q.Page.Offset)
	}

	for _, inc := range q.Includes {
		fn, ok := includes[inc.Name]
		if !ok {
			return nil, fmt.Errorf("include not allowed: %s", inc.Name)
		}
		var err error
		tx, err = fn(tx, inc)
		if err != nil {
			return nil, err
		}
	}

	return tx, nil
}

func buildExpr[K comparable](expr Expr[K], fields FieldResolver[K], predicate PredicateResolver[K]) (string, []any, error) {
	if expr == nil {
		return "", nil, fmt.Errorf("empty expression")
	}
	switch e := expr.(type) {
	case And[K]:
		if len(e.Items) == 0 {
			return "", nil, fmt.Errorf("empty and expression")
		}
		parts := make([]string, 0, len(e.Items))
		var args []any
		for _, item := range e.Items {
			sql, a, err := buildExpr(item, fields, predicate)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+sql+")")
			args = append(args, a...)
		}
		return strings.Join(parts, " AND "), args, nil
	case Or[K]:
		if len(e.Items) == 0 {
			return "", nil, fmt.Errorf("empty or expression")
		}
		parts := make([]string, 0, len(e.Items))
		var args []any
		for _, item := range e.Items {
			sql, a, err := buildExpr(item, fields, predicate)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+sql+")")
			args = append(args, a...)
		}
		return strings.Join(parts, " OR "), args, nil
	case Not[K]:
		sql, args, err := buildExpr(e.Item, fields, predicate)
		if err != nil {
			return "", nil, err
		}
		return "NOT (" + sql + ")", args, nil
	case Cond[K]:
		if predicate != nil {
			sql, args, handled, err := predicate(e.Field, e.Op, e.Value)
			if err != nil || handled {
				return sql, args, err
			}
		}
		col := fields.Column(e.Field)
		if col == "" {
			return "", nil, fmt.Errorf("filter field not allowed: %v", e.Field)
		}
		return BuildColumnPredicate(col, e.Op, e.Value)
	case *And[K]:
		if e == nil || len(e.Items) == 0 {
			return "", nil, fmt.Errorf("empty and expression")
		}
		parts := make([]string, 0, len(e.Items))
		var args []any
		for _, item := range e.Items {
			sql, a, err := buildExpr(item, fields, predicate)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+sql+")")
			args = append(args, a...)
		}
		return strings.Join(parts, " AND "), args, nil
	case *Or[K]:
		if e == nil || len(e.Items) == 0 {
			return "", nil, fmt.Errorf("empty or expression")
		}
		parts := make([]string, 0, len(e.Items))
		var args []any
		for _, item := range e.Items {
			sql, a, err := buildExpr(item, fields, predicate)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+sql+")")
			args = append(args, a...)
		}
		return strings.Join(parts, " OR "), args, nil
	case *Not[K]:
		if e == nil || e.Item == nil {
			return "", nil, fmt.Errorf("empty not expression")
		}
		sql, args, err := buildExpr(e.Item, fields, predicate)
		if err != nil {
			return "", nil, err
		}
		return "NOT (" + sql + ")", args, nil
	case *Cond[K]:
		if e == nil {
			return "", nil, fmt.Errorf("empty condition")
		}
		if predicate != nil {
			sql, args, handled, err := predicate(e.Field, e.Op, e.Value)
			if err != nil || handled {
				return sql, args, err
			}
		}
		col := fields.Column(e.Field)
		if col == "" {
			return "", nil, fmt.Errorf("filter field not allowed: %v", e.Field)
		}
		return BuildColumnPredicate(col, e.Op, e.Value)
	default:
		return "", nil, fmt.Errorf("unknown expression type: %T", expr)
	}
}

// BuildColumnPredicate converts a validated column/operator/value triple into a
// parameterized SQL predicate.
func BuildColumnPredicate(col string, op Op, value any) (string, []any, error) {
	switch op {
	case IsNull, NotNull:
		return col + " " + string(op), nil, nil
	case In:
		return buildIn(col, value)
	case Like:
		return ComparisonClause(col, "ILIKE"), []any{value}, nil
	default:
		return ComparisonClause(col, string(op)), []any{value}, nil
	}
}

func buildIn(col string, value any) (string, []any, error) {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return "", nil, fmt.Errorf("in operator requires slice/array")
	}
	if rv.Len() == 0 {
		return "", nil, fmt.Errorf("in operator requires at least one value")
	}
	placeholders := make([]string, 0, rv.Len())
	args := make([]any, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		placeholders = append(placeholders, "?")
		args = append(args, rv.Index(i).Interface())
	}
	return col + " IN (" + strings.Join(placeholders, ", ") + ")", args, nil
}

func gormColumnMap(model any) map[string]string {
	t := reflect.TypeOf(model)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return map[string]string{}
	}
	out := make(map[string]string)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			for k, v := range gormColumnMap(reflect.New(f.Type).Interface()) {
				out[k] = v
			}
			continue
		}
		col, ok := parseGormColumn(f.Tag.Get("gorm"))
		if !ok {
			continue
		}
		out[f.Name] = col
		out[col] = col
	}
	return out
}

func parseGormColumn(tag string) (string, bool) {
	if tag == "" {
		return "", false
	}
	parts := strings.Split(tag, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "column:") {
			return strings.TrimPrefix(part, "column:"), true
		}
	}
	return "", false
}
