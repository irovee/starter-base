package query

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ParseOptions configures how HTTP query parameters become a typed Query.
//
// All key fields are optional and default to the public API names used by base:
// limit, offset, fields, include, filter, q, count, include_deleted, after, and
// before. Resolvers are the allowlists that keep public field names separate
// from database columns.
type ParseOptions[K comparable] struct {
	LimitKey              string
	OffsetKey             string
	FieldsKey             string
	IncludeKey            string
	FilterKey             string
	QueryKey              string
	SortKey               string
	CountKey              string
	IncludeDeletedKey     string
	DefaultIncludeDeleted bool
	AfterKey              string
	BeforeKey             string
	PaginationMode        PaginationMode
	CursorField           K
	CursorColumn          string
	CursorDesc            bool
	RelationResolver      RelationFieldResolver[K]
	RelationValueResolver RelationFilterValueResolver
	RootFilterResolver    func(string) (K, bool)
	RootSortResolver      func(string) (K, bool)
	RootValueResolver     FilterValueResolver
	RootFilterOp          Op
	ForbiddenFilterFields []string
	Limits                Limits
	Strict                bool
}

// Limits bounds public query complexity before repository code is reached.
//
// SECURITY-CONTRACT:
// Public APIs must normalize these limits before parsing. Raising limits is a
// product decision and should be justified by measured endpoint cost.
type Limits struct {
	MaxLimit            int
	MaxOffset           int
	MaxIncludeDepth     int
	MaxIncludeCount     int
	MaxSelectFields     int
	MaxSortFields       int
	MaxFilterConditions int
	MaxFilterDepth      int
	MaxInValues         int
	MaxCost             int
}

// LimitError reports that a query exceeded a configured complexity budget.
type LimitError struct {
	Message string
}

func (e LimitError) Error() string { return e.Message }

// DefaultLimits returns defensive limits for public list APIs.
func DefaultLimits() Limits {
	return Limits{
		MaxLimit:            100,
		MaxOffset:           10000,
		MaxIncludeDepth:     5,
		MaxIncludeCount:     20,
		MaxSelectFields:     100,
		MaxSortFields:       10,
		MaxFilterConditions: 50,
		MaxFilterDepth:      10,
		MaxInValues:         100,
		MaxCost:             250,
	}
}

// ParseQuery parses a request into a Query and reports whether fields mode is
// active.
//
// Parsing is strict: unknown parameters, malformed booleans, invalid cursor
// tokens, unsupported fields, excessive includes, and oversized IN filters are
// returned through Query.ParseError.
//
// AI-MAINTENANCE-NOTE:
// Keep parsing strict and shape-specific. Do not reintroduce legacy aliases such
// as search or fallback field guessing; q and filter are the supported public
// query mechanisms.
func ParseQuery[K ~string](r *http.Request, opts ParseOptions[K]) (Query[K], bool) {
	opts = normalizeParseOptions(opts)
	limitKey := firstNonEmpty(opts.LimitKey, "limit")
	offsetKey := firstNonEmpty(opts.OffsetKey, "offset")
	fieldsKey := firstNonEmpty(opts.FieldsKey, "fields")
	includeKey := firstNonEmpty(opts.IncludeKey, "include")
	filterKey := firstNonEmpty(opts.FilterKey, "filter")
	queryKey := firstNonEmpty(opts.QueryKey, "q")
	sortKey := firstNonEmpty(opts.SortKey, "sort")
	countKey := firstNonEmpty(opts.CountKey, "count")
	includeDeletedKey := firstNonEmpty(opts.IncludeDeletedKey, "include_deleted")
	afterKey := firstNonEmpty(opts.AfterKey, "after")
	beforeKey := firstNonEmpty(opts.BeforeKey, "before")

	page := DefaultPage()
	if v := strings.TrimSpace(r.URL.Query().Get(limitKey)); v != "" {
		limit, err := strconv.Atoi(v)
		if err != nil || limit <= 0 {
			return Query[K]{ParseError: fmt.Errorf("%s must be a positive integer", limitKey)}, false
		}
		if opts.Limits.MaxLimit > 0 && limit > opts.Limits.MaxLimit {
			return Query[K]{ParseError: fmt.Errorf("%s must be <= %d", limitKey, opts.Limits.MaxLimit)}, false
		}
		page.Limit = limit
	}
	if v := strings.TrimSpace(r.URL.Query().Get(offsetKey)); v != "" {
		offset, err := strconv.Atoi(v)
		if err != nil || offset < 0 {
			return Query[K]{ParseError: fmt.Errorf("%s must be a non-negative integer", offsetKey)}, false
		}
		if opts.Limits.MaxOffset > 0 && offset > opts.Limits.MaxOffset {
			return Query[K]{ParseError: fmt.Errorf("%s must be <= %d", offsetKey, opts.Limits.MaxOffset)}, false
		}
		page.Offset = offset
	}

	q := Query[K]{Page: &page, IncludeDeleted: opts.DefaultIncludeDeleted}
	if raw := strings.TrimSpace(r.URL.Query().Get(countKey)); raw != "" {
		if value, ok := parseBoolParam(raw); ok {
			q.Count = value
		} else {
			return Query[K]{ParseError: fmt.Errorf("%s must be a boolean", countKey)}, false
		}
	}
	fieldsMode := false
	rawFields := strings.TrimSpace(joinedParam(r.URL.Query(), fieldsKey))
	_, hasFieldsParam := r.URL.Query()[fieldsKey]
	if rawFields != "" || hasFieldsParam {
		fields, includes := ParseFields[K](rawFields)
		q.Select = fields
		q.Includes = includes
		fieldsMode = true
	}
	if rawIncludes := strings.TrimSpace(joinedParam(r.URL.Query(), includeKey)); rawIncludes != "" {
		q.Includes = MergeIncludes(q.Includes, ParseIncludes(rawIncludes))
	}
	if rawSort := strings.TrimSpace(joinedParam(r.URL.Query(), sortKey)); rawSort != "" {
		sort, err := parseSort(rawSort, opts)
		if err != nil {
			q.ParseError = err
		} else {
			q.Sort = sort
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get(includeDeletedKey)); raw != "" {
		if value, ok := parseBoolParam(raw); ok {
			q.IncludeDeleted = value
		} else {
			return Query[K]{ParseError: fmt.Errorf("%s must be a boolean", includeDeletedKey)}, fieldsMode
		}
	}

	cursor, err := parseCursor(r, opts, page.Limit, limitKey, offsetKey, afterKey, beforeKey)
	if err != nil {
		q.ParseError = err
		return q, fieldsMode
	}
	if cursor != nil {
		q.Cursor = cursor
		q.Page = nil
	}

	filterExpr, err := parseHTTPRequestFilter(r.URL.Query(), filterKey, queryKey, opts)
	if err != nil {
		q.ParseError = err
	} else {
		q.Filter = mergeExpr[K](q.Filter, filterExpr)
	}

	if opts.RootFilterResolver != nil {
		rootExpr, err := rootFilters(r.URL.Query(), opts)
		if err != nil {
			q.ParseError = err
		} else {
			q.Filter = mergeExpr[K](q.Filter, rootExpr)
		}
	}

	if q.ParseError == nil {
		if err := validateUnknownQueryParams(r.URL.Query(), opts); err != nil {
			q.ParseError = err
		}
	}

	if q.ParseError == nil && opts.RelationResolver != nil {
		var err error
		q.Filter, err = AddRelationFiltersStrict(r.URL.Query(), q.Filter, opts.RelationResolver, opts.RelationValueResolver)
		if err != nil {
			q.ParseError = err
		}
	}

	if q.ParseError == nil {
		q.ParseError = ValidateLimits(q, opts.Limits)
	}

	return q, fieldsMode
}

func normalizeParseOptions[K comparable](opts ParseOptions[K]) ParseOptions[K] {
	opts.Limits = NormalizeLimits(opts.Limits)
	opts.Strict = true
	return opts
}

func parseHTTPRequestFilter[K ~string](values url.Values, filterKey string, queryKey string, opts ParseOptions[K]) (Expr[K], error) {
	resolver := filterFieldResolver(opts)
	if resolver == nil {
		return nil, nil
	}
	rawQuery := strings.TrimSpace(values.Get(queryKey))
	var parsed FilterExpression
	var err error
	if rawQuery != "" {
		parsed, err = ParseAdvancedFilter(rawQuery)
	} else {
		parsed, err = ParseSimpleFilters(values[filterKey])
	}
	if err != nil {
		return nil, err
	}
	if parsed.Operator == nil && parsed.LogicalOperator == nil {
		return nil, nil
	}
	return ResolveFilterExpression[K](parsed, resolver, filterValueResolver(opts))
}

func filterFieldResolver[K ~string](opts ParseOptions[K]) func(string) (K, bool) {
	if opts.RootFilterResolver == nil && opts.RelationResolver == nil {
		return nil
	}
	return func(raw string) (K, bool) {
		raw = strings.TrimSpace(raw)
		if isForbiddenFilterField(raw, opts.ForbiddenFilterFields) {
			var zero K
			return zero, false
		}
		if relation, field, ok := SplitRelationField(raw); ok && opts.RelationResolver != nil {
			if resolved, ok := opts.RelationResolver(relation, field); ok {
				return resolved, true
			}
		}
		if opts.RootFilterResolver != nil {
			return opts.RootFilterResolver(raw)
		}
		var zero K
		return zero, false
	}
}

func filterValueResolver[K ~string](opts ParseOptions[K]) FilterValueResolver {
	if opts.RootValueResolver == nil && opts.RelationValueResolver == nil {
		return nil
	}
	return func(raw string, op Op, value any) (any, error) {
		raw = strings.TrimSpace(raw)
		if relation, field, ok := SplitRelationField(raw); ok && opts.RelationValueResolver != nil {
			return opts.RelationValueResolver(relation, field, op, value)
		}
		if opts.RootValueResolver != nil {
			return opts.RootValueResolver(raw, op, value)
		}
		return value, nil
	}
}

// PaginationMode controls whether offset, cursor, or automatic pagination is
// accepted by ParseQuery.
type PaginationMode string

const (
	// PaginationOffset accepts only limit/offset pagination.
	PaginationOffset PaginationMode = "offset"
	// PaginationCursor accepts only cursor pagination.
	PaginationCursor PaginationMode = "cursor"
	// PaginationAuto uses offset by default and switches to cursor pagination
	// when after or before is present.
	PaginationAuto PaginationMode = "auto"
)

func parseCursor[K comparable](
	r *http.Request,
	opts ParseOptions[K],
	limit int,
	limitKey string,
	offsetKey string,
	afterKey string,
	beforeKey string,
) (*CursorPage[K], error) {
	mode := opts.PaginationMode
	if mode == "" {
		mode = PaginationOffset
	}
	after := strings.TrimSpace(r.URL.Query().Get(afterKey))
	before := strings.TrimSpace(r.URL.Query().Get(beforeKey))
	if mode == PaginationOffset {
		if after != "" || before != "" {
			return nil, fmt.Errorf("cursor pagination is not enabled")
		}
		return nil, nil
	}
	cursorConfigured := strings.TrimSpace(opts.CursorColumn) != "" || !isZeroComparable(opts.CursorField)
	cursorDefault := mode == PaginationCursor || (mode == PaginationAuto && cursorConfigured)
	if cursorDefault && strings.TrimSpace(r.URL.Query().Get(offsetKey)) != "" {
		return nil, fmt.Errorf("%s cannot be used with cursor pagination", offsetKey)
	}
	if cursorDefault && !cursorConfigured {
		return nil, fmt.Errorf("cursor pagination is not configured")
	}
	if after != "" && before != "" {
		return nil, fmt.Errorf("%s and %s cannot be used together", afterKey, beforeKey)
	}
	if (after != "" || before != "") && !cursorConfigured {
		return nil, fmt.Errorf("cursor pagination is not configured")
	}
	if cursorDefault || (mode == PaginationAuto && (after != "" || before != "")) {
		cursor := DefaultCursorPage(opts.CursorField, opts.CursorColumn, opts.CursorDesc)
		if limit > 0 {
			cursor.Limit = limit
		}
		var err error
		cursor.After, err = DecodeCursor(after)
		if err != nil {
			return nil, err
		}
		cursor.Before, err = DecodeCursor(before)
		if err != nil {
			return nil, err
		}
		return &cursor, nil
	}
	return nil, nil
}

func isZeroComparable[K comparable](value K) bool {
	var zero K
	return value == zero
}

func mergeExpr[K comparable](current Expr[K], next Expr[K]) Expr[K] {
	if current == nil {
		return next
	}
	if next == nil {
		return current
	}
	return AND[K](current, next)
}

func rootFilters[K comparable](values url.Values, opts ParseOptions[K]) (Expr[K], error) {
	op := opts.RootFilterOp
	if op == "" {
		op = Eq
	}
	var expr Expr[K]
	for key, vals := range values {
		if isReservedKey(key, opts) {
			continue
		}
		if _, _, ok := ParseRelationKey(key); ok {
			continue
		}
		if strings.Contains(key, ".") {
			continue
		}
		if len(vals) == 0 {
			continue
		}
		if isForbiddenFilterField(key, opts.ForbiddenFilterFields) {
			return nil, fmt.Errorf("query parameter not allowed: %s", key)
		}
		field, ok := opts.RootFilterResolver(key)
		if !ok {
			return nil, fmt.Errorf("query parameter not allowed: %s", key)
		}
		filterOp := op
		filterValue := any(vals[0])
		if len(vals) > 1 {
			filterOp = In
			items := make([]any, 0, len(vals))
			for _, val := range vals {
				parts := splitCSVValues(val)
				for _, part := range parts {
					items = append(items, part)
				}
			}
			if len(items) > 0 {
				filterValue = items
			}
		} else if parts := splitCSVValues(vals[0]); len(parts) > 1 {
			filterOp = In
			items := make([]any, 0, len(parts))
			for _, part := range parts {
				items = append(items, part)
			}
			filterValue = items
		}
		if opts.RootValueResolver != nil {
			var err error
			filterValue, err = opts.RootValueResolver(key, filterOp, filterValue)
			if err != nil {
				return nil, err
			}
		}
		expr = mergeExpr[K](expr, C[K](field, filterOp, filterValue))
	}
	return expr, nil
}

func splitCSVValues(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, ",") {
		return []string{raw}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func isReservedKey[K comparable](key string, opts ParseOptions[K]) bool {
	if key == firstNonEmpty(opts.LimitKey, "limit") {
		return true
	}
	if key == firstNonEmpty(opts.OffsetKey, "offset") {
		return true
	}
	if key == firstNonEmpty(opts.FieldsKey, "fields") {
		return true
	}
	if key == firstNonEmpty(opts.IncludeKey, "include") {
		return true
	}
	if key == firstNonEmpty(opts.FilterKey, "filter") {
		return true
	}
	if key == firstNonEmpty(opts.QueryKey, "q") {
		return true
	}
	if key == firstNonEmpty(opts.SortKey, "sort") {
		return true
	}
	if key == firstNonEmpty(opts.CountKey, "count") {
		return true
	}
	if key == firstNonEmpty(opts.IncludeDeletedKey, "include_deleted") {
		return true
	}
	if key == firstNonEmpty(opts.AfterKey, "after") {
		return true
	}
	if key == firstNonEmpty(opts.BeforeKey, "before") {
		return true
	}
	return false
}

func parseSort[K ~string](raw string, opts ParseOptions[K]) ([]Sort[K], error) {
	resolver := opts.RootSortResolver
	if resolver == nil {
		resolver = opts.RootFilterResolver
	}
	if resolver == nil {
		return nil, fmt.Errorf("sort is not supported")
	}
	parts := splitCSVValues(raw)
	out := make([]Sort[K], 0, len(parts))
	for _, part := range parts {
		desc := false
		field := strings.TrimSpace(part)
		if field == "" {
			continue
		}
		if strings.HasPrefix(field, "-") {
			desc = true
			field = strings.TrimSpace(strings.TrimPrefix(field, "-"))
		} else if strings.HasPrefix(field, "+") {
			field = strings.TrimSpace(strings.TrimPrefix(field, "+"))
		}
		if field == "" {
			return nil, fmt.Errorf("sort field is required")
		}
		resolved, ok := resolver(field)
		if !ok {
			return nil, fmt.Errorf("sort field not allowed: %s", field)
		}
		out = append(out, Sort[K]{Field: resolved, Desc: desc})
	}
	return out, nil
}

func validateUnknownQueryParams[K comparable](values url.Values, opts ParseOptions[K]) error {
	for key := range values {
		if key == "" || isReservedKey(key, opts) {
			continue
		}
		if relation, field, ok := ParseRelationKey(key); ok {
			if opts.RelationResolver == nil {
				return fmt.Errorf("query parameter not allowed: %s", key)
			}
			if isForbiddenFilterField(field, opts.ForbiddenFilterFields) || isForbiddenFilterField(relation+"."+field, opts.ForbiddenFilterFields) {
				return fmt.Errorf("query parameter not allowed: %s", key)
			}
			if _, ok := opts.RelationResolver(relation, field); !ok {
				return fmt.Errorf("query parameter not allowed: %s", key)
			}
			continue
		}
		if opts.RootFilterResolver == nil {
			return fmt.Errorf("query parameter not allowed: %s", key)
		}
		if isForbiddenFilterField(key, opts.ForbiddenFilterFields) {
			return fmt.Errorf("query parameter not allowed: %s", key)
		}
		if _, ok := opts.RootFilterResolver(key); !ok {
			return fmt.Errorf("query parameter not allowed: %s", key)
		}
	}
	return nil
}

func isForbiddenFilterField(raw string, fields []string) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return false
	}
	for _, field := range fields {
		field = strings.ToLower(strings.TrimSpace(field))
		if field == "" {
			continue
		}
		if raw == field || strings.HasSuffix(raw, "."+field) {
			return true
		}
	}
	return false
}

// ValidateLimits enforces query complexity limits outside the HTTP parser too.
func ValidateLimits[K comparable](q Query[K], limits Limits) error {
	limits = NormalizeLimits(limits)
	if q.Page != nil {
		if limits.MaxLimit > 0 && q.Page.Limit > limits.MaxLimit {
			return LimitError{Message: fmt.Sprintf("limit must be <= %d", limits.MaxLimit)}
		}
		if limits.MaxOffset > 0 && q.Page.Offset > limits.MaxOffset {
			return LimitError{Message: fmt.Sprintf("offset must be <= %d", limits.MaxOffset)}
		}
	}
	if q.Cursor != nil && limits.MaxLimit > 0 && q.Cursor.Limit > limits.MaxLimit {
		return LimitError{Message: fmt.Sprintf("limit must be <= %d", limits.MaxLimit)}
	}
	if limits.MaxSelectFields > 0 && len(q.Select) > limits.MaxSelectFields {
		return LimitError{Message: fmt.Sprintf("fields must contain <= %d root fields", limits.MaxSelectFields)}
	}
	includeCount, includeDepth, includeFieldCount := includeStats(q.Includes)
	if limits.MaxIncludeCount > 0 && includeCount > limits.MaxIncludeCount {
		return LimitError{Message: fmt.Sprintf("include must contain <= %d paths", limits.MaxIncludeCount)}
	}
	if limits.MaxIncludeDepth > 0 && includeDepth > limits.MaxIncludeDepth {
		return LimitError{Message: fmt.Sprintf("include depth must be <= %d", limits.MaxIncludeDepth)}
	}
	if limits.MaxSelectFields > 0 && len(q.Select)+includeFieldCount > limits.MaxSelectFields {
		return LimitError{Message: fmt.Sprintf("fields must contain <= %d fields", limits.MaxSelectFields)}
	}
	if limits.MaxSortFields > 0 && len(q.Sort) > limits.MaxSortFields {
		return LimitError{Message: fmt.Sprintf("sort must contain <= %d fields", limits.MaxSortFields)}
	}
	filterCount, filterDepth, inValues := exprStats[K](q.Filter)
	if limits.MaxFilterConditions > 0 && filterCount > limits.MaxFilterConditions {
		return LimitError{Message: fmt.Sprintf("filter must contain <= %d conditions", limits.MaxFilterConditions)}
	}
	if limits.MaxFilterDepth > 0 && filterDepth > limits.MaxFilterDepth {
		return LimitError{Message: fmt.Sprintf("filter depth must be <= %d", limits.MaxFilterDepth)}
	}
	if limits.MaxInValues > 0 && inValues > limits.MaxInValues {
		return LimitError{Message: fmt.Sprintf("filter IN values must contain <= %d items", limits.MaxInValues)}
	}
	if limits.MaxCost > 0 {
		cost := QueryCost(q)
		if cost > limits.MaxCost {
			return LimitError{Message: fmt.Sprintf("query cost must be <= %d", limits.MaxCost)}
		}
	}
	return nil
}

// QueryCost is intentionally heuristic. Dimension-specific limits catch exact
// abuse cases, while this weighted budget catches combinations that are each
// individually valid but expensive together, such as deep includes plus count
// plus broad filters.
func QueryCost[K comparable](q Query[K]) int {
	includeCount, includeDepth, includeFieldCount := includeStats(q.Includes)
	filterCount, filterDepth, inValues := exprStats[K](q.Filter)
	// Keep weights simple and monotonic. They are not a SQL cost model; they are
	// a public API budget that should remain easy to explain in docs and tests.
	cost := len(q.Select) + len(q.Sort)*2
	cost += includeCount*5 + includeDepth*3 + includeFieldCount
	cost += filterCount*3 + filterDepth*2 + inValues
	if q.Count {
		cost += 10
	}
	if q.IncludeDeleted {
		cost += 5
	}
	if q.Cursor != nil {
		cost += 3
	}
	return cost
}

func includeStats(includes []Include) (count int, depth int, fieldCount int) {
	var walk func([]Include, int)
	walk = func(items []Include, level int) {
		for _, inc := range items {
			count++
			if level > depth {
				depth = level
			}
			fieldCount += len(inc.Fields)
			walk(inc.Children, level+1)
		}
	}
	walk(includes, 1)
	return count, depth, fieldCount
}

func exprStats[K comparable](expr Expr[K]) (conditions int, depth int, inValues int) {
	switch e := expr.(type) {
	case nil:
		return 0, 0, 0
	case And[K]:
		return exprListStats(e.Items)
	case Or[K]:
		return exprListStats(e.Items)
	case Cond[K]:
		return condStats(e)
	case *And[K]:
		if e == nil {
			return 0, 0, 0
		}
		return exprListStats(e.Items)
	case *Or[K]:
		if e == nil {
			return 0, 0, 0
		}
		return exprListStats(e.Items)
	case *Cond[K]:
		if e == nil {
			return 0, 0, 0
		}
		return condStats(*e)
	default:
		return 0, 0, 0
	}
}

func exprListStats[K comparable](items []Expr[K]) (conditions int, depth int, inValues int) {
	for _, item := range items {
		c, childDepth, values := exprStats[K](item)
		conditions += c
		if childDepth > depth {
			depth = childDepth
		}
		inValues += values
	}
	if len(items) > 0 {
		depth++
	}
	return conditions, depth, inValues
}

func condStats[K comparable](cond Cond[K]) (int, int, int) {
	if cond.Op != In {
		return 1, 1, 0
	}
	return 1, 1, valueLen(cond.Value)
}

func valueLen(value any) int {
	switch v := value.(type) {
	case []any:
		return len(v)
	case []string:
		return len(v)
	default:
		return 1
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func joinedParam(values url.Values, key string) string {
	vals := values[key]
	if len(vals) == 0 {
		return ""
	}
	return strings.Join(vals, ",")
}

func parseBoolParam(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "y":
		return true, true
	case "false", "0", "no", "n":
		return false, true
	default:
		return false, false
	}
}
