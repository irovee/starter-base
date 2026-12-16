package query

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// LogicalOperator is the normalized logical operator for parsed filter
// expressions.
type LogicalOperator string

const (
	// LogicalAND combines filter children with AND semantics.
	LogicalAND LogicalOperator = "AND"
	// LogicalOR combines filter children with OR semantics.
	LogicalOR LogicalOperator = "OR"
	// LogicalNOT excludes records matching its single child.
	LogicalNOT LogicalOperator = "NOT"
)

// FilterExpression is the normalized, untyped filter tree used by HTTP parsers.
type FilterExpression struct {
	LogicalOperator *LogicalOperator
	Operator        *Op
	Field           string
	Value           any
	Children        []FilterExpression
}

// ParseSimpleFilters parses repeated filter parameters in field:operator:value
// form and combines them with AND semantics.
func ParseSimpleFilters(values []string) (FilterExpression, error) {
	children := make([]FilterExpression, 0, len(values))
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		expr, err := parseSimpleFilter(raw)
		if err != nil {
			return FilterExpression{}, err
		}
		children = append(children, expr)
	}
	return andExpression(children), nil
}

func parseSimpleFilter(raw string) (FilterExpression, error) {
	parts := strings.SplitN(raw, ":", 3)
	if len(parts) < 2 {
		return FilterExpression{}, fmt.Errorf("invalid filter syntax: %s", raw)
	}
	field := strings.TrimSpace(parts[0])
	if field == "" {
		return FilterExpression{}, fmt.Errorf("filter field is required")
	}
	op, err := parseFilterOp(parts[1])
	if err != nil {
		return FilterExpression{}, err
	}
	var value any
	if op != IsNull && op != NotNull {
		if len(parts) != 3 {
			return FilterExpression{}, fmt.Errorf("filter value is required for %s", field)
		}
		value = parseFilterValue(op, parts[2])
	}
	return conditionExpression(field, op, value), nil
}

// ParseAdvancedFilter parses the q parameter syntax into a FilterExpression.
//
// Supported forms include infix expressions such as
// (status='ACTIVE' OR status='PENDING') and function-style filters such as
// and(eq(status,ACTIVE),like(name,rahul)).
func ParseAdvancedFilter(raw string) (FilterExpression, error) {
	raw = strings.TrimSpace(raw)
	if isFunctionFilter(raw) {
		return parseFunctionFilter(raw)
	}
	p := filterParser{tokens: lexFilter(raw)}
	expr, err := p.parseOr()
	if err != nil {
		return FilterExpression{}, err
	}
	if p.peek().kind != tokenEOF {
		return FilterExpression{}, fmt.Errorf("unexpected token %q", p.peek().value)
	}
	return expr, nil
}

func isFunctionFilter(raw string) bool {
	idx := strings.Index(raw, "(")
	if idx <= 0 || !strings.HasSuffix(strings.TrimSpace(raw), ")") {
		return false
	}
	if unicode.IsSpace(rune(raw[idx-1])) {
		return false
	}
	name := strings.ToLower(strings.TrimSpace(raw[:idx]))
	switch name {
	case "and", "or", "not", "eq", "ne", "gt", "gte", "lt", "lte", "like", "in", "is_null", "not_null", "isnull", "notnull":
		return true
	default:
		return false
	}
}

func parseFunctionFilter(raw string) (FilterExpression, error) {
	idx := strings.Index(raw, "(")
	if idx <= 0 || !strings.HasSuffix(strings.TrimSpace(raw), ")") {
		return FilterExpression{}, fmt.Errorf("invalid function filter syntax")
	}
	name := strings.ToLower(strings.TrimSpace(raw[:idx]))
	body := strings.TrimSpace(raw[idx+1 : len(raw)-1])
	args := splitFunctionArgs(body)
	switch name {
	case "and", "or":
		children := make([]FilterExpression, 0, len(args))
		for _, arg := range args {
			child, err := parseFunctionFilter(strings.TrimSpace(arg))
			if err != nil {
				return FilterExpression{}, err
			}
			children = append(children, child)
		}
		if name == "and" {
			return andExpression(children), nil
		}
		return orExpression(children), nil
	case "not":
		if len(args) != 1 {
			return FilterExpression{}, fmt.Errorf("not requires one expression")
		}
		child, err := parseFunctionFilter(strings.TrimSpace(args[0]))
		if err != nil {
			return FilterExpression{}, err
		}
		return notExpression(child), nil
	case "is_null", "isnull", "not_null", "notnull":
		if len(args) != 1 {
			return FilterExpression{}, fmt.Errorf("%s requires field", name)
		}
		op, err := parseFilterOp(name)
		if err != nil {
			return FilterExpression{}, err
		}
		return conditionExpression(cleanFunctionArg(args[0]), op, nil), nil
	default:
		if len(args) < 2 {
			return FilterExpression{}, fmt.Errorf("%s requires field and value", name)
		}
		op, err := parseFilterOp(name)
		if err != nil {
			return FilterExpression{}, err
		}
		field := cleanFunctionArg(args[0])
		if op == In {
			values := make([]any, 0, len(args)-1)
			for _, arg := range args[1:] {
				for _, part := range splitCSVValues(cleanFunctionArg(arg)) {
					values = append(values, part)
				}
			}
			return conditionExpression(field, op, values), nil
		}
		return conditionExpression(field, op, parseFilterValue(op, cleanFunctionArg(args[1]))), nil
	}
}

func splitFunctionArgs(raw string) []string {
	var args []string
	start := 0
	depth := 0
	var quote byte
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(raw) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(raw[start:i]))
				start = i + 1
			}
		}
	}
	if strings.TrimSpace(raw[start:]) != "" {
		args = append(args, strings.TrimSpace(raw[start:]))
	}
	return args
}

func cleanFunctionArg(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 {
		if raw[0] == '"' && raw[len(raw)-1] == '"' {
			if value, err := strconv.Unquote(raw); err == nil {
				return value
			}
		}
		if raw[0] == '\'' && raw[len(raw)-1] == '\'' {
			return raw[1 : len(raw)-1]
		}
	}
	return raw
}

// ResolveFilterExpression converts an untyped parsed filter into the typed
// expression tree consumed by repositories.
func ResolveFilterExpression[K ~string](
	expr FilterExpression,
	resolver func(string) (K, bool),
	valueResolver FilterValueResolver,
) (Expr[K], error) {
	if expr.LogicalOperator != nil {
		children := make([]Expr[K], 0, len(expr.Children))
		for _, child := range expr.Children {
			resolved, err := ResolveFilterExpression[K](child, resolver, valueResolver)
			if err != nil {
				return nil, err
			}
			if resolved != nil {
				children = append(children, resolved)
			}
		}
		switch *expr.LogicalOperator {
		case LogicalAND:
			return AND[K](children...), nil
		case LogicalOR:
			return OR[K](children...), nil
		case LogicalNOT:
			if len(children) != 1 {
				return nil, fmt.Errorf("not filter requires one child")
			}
			return NOT[K](children[0]), nil
		default:
			return nil, fmt.Errorf("unsupported logical operator: %s", *expr.LogicalOperator)
		}
	}
	if expr.Operator == nil {
		return nil, fmt.Errorf("filter operator is required for %s", expr.Field)
	}
	field, ok := resolver(expr.Field)
	if !ok {
		return nil, fmt.Errorf("filter field not allowed: %s", expr.Field)
	}
	value := expr.Value
	if valueResolver != nil {
		var err error
		value, err = valueResolver(expr.Field, *expr.Operator, expr.Value)
		if err != nil {
			return nil, err
		}
	}
	return C[K](field, *expr.Operator, value), nil
}

func parseFilterOp(raw string) (Op, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "eq", "=":
		return Eq, nil
	case "ne", "!=":
		return Ne, nil
	case "gt", ">":
		return Gt, nil
	case "gte", ">=":
		return Gte, nil
	case "lt", "<":
		return Lt, nil
	case "lte", "<=":
		return Lte, nil
	case "like":
		return Like, nil
	case "in":
		return In, nil
	case "is_null", "isnull":
		return IsNull, nil
	case "not_null", "notnull":
		return NotNull, nil
	default:
		return "", fmt.Errorf("unsupported filter operator: %s", raw)
	}
}

func parseFilterValue(op Op, raw string) any {
	raw = strings.TrimSpace(raw)
	if op == In {
		parts := splitCSVValues(raw)
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			out = append(out, part)
		}
		return out
	}
	if op == Like && !strings.ContainsAny(raw, "%_") {
		return "%" + raw + "%"
	}
	return raw
}

func andExpression(children []FilterExpression) FilterExpression {
	if len(children) == 0 {
		return FilterExpression{}
	}
	if len(children) == 1 {
		return children[0]
	}
	op := LogicalAND
	return FilterExpression{LogicalOperator: &op, Children: children}
}

func orExpression(children []FilterExpression) FilterExpression {
	if len(children) == 0 {
		return FilterExpression{}
	}
	if len(children) == 1 {
		return children[0]
	}
	op := LogicalOR
	return FilterExpression{LogicalOperator: &op, Children: children}
}

func conditionExpression(field string, op Op, value any) FilterExpression {
	operator := op
	return FilterExpression{Field: field, Operator: &operator, Value: value}
}

func notExpression(child FilterExpression) FilterExpression {
	op := LogicalNOT
	return FilterExpression{LogicalOperator: &op, Children: []FilterExpression{child}}
}

type filterTokenKind int

const (
	tokenEOF filterTokenKind = iota
	tokenIdent
	tokenString
	tokenLParen
	tokenRParen
	tokenComma
	tokenOperator
	tokenAnd
	tokenOr
	tokenNot
)

type filterToken struct {
	kind  filterTokenKind
	value string
}

type filterParser struct {
	tokens []filterToken
	pos    int
}

func (p *filterParser) parseOr() (FilterExpression, error) {
	left, err := p.parseAnd()
	if err != nil {
		return FilterExpression{}, err
	}
	items := []FilterExpression{left}
	for p.match(tokenOr) {
		right, err := p.parseAnd()
		if err != nil {
			return FilterExpression{}, err
		}
		items = append(items, right)
	}
	return orExpression(items), nil
}

func (p *filterParser) parseAnd() (FilterExpression, error) {
	left, err := p.parseUnary()
	if err != nil {
		return FilterExpression{}, err
	}
	items := []FilterExpression{left}
	for p.match(tokenAnd) {
		right, err := p.parseUnary()
		if err != nil {
			return FilterExpression{}, err
		}
		items = append(items, right)
	}
	return andExpression(items), nil
}

func (p *filterParser) parseUnary() (FilterExpression, error) {
	if p.match(tokenNot) {
		child, err := p.parseUnary()
		if err != nil {
			return FilterExpression{}, err
		}
		return notExpression(child), nil
	}
	return p.parsePrimary()
}

func (p *filterParser) parsePrimary() (FilterExpression, error) {
	if p.match(tokenLParen) {
		expr, err := p.parseOr()
		if err != nil {
			return FilterExpression{}, err
		}
		if !p.match(tokenRParen) {
			return FilterExpression{}, fmt.Errorf("missing closing parenthesis")
		}
		return expr, nil
	}
	return p.parseCondition()
}

func (p *filterParser) parseCondition() (FilterExpression, error) {
	field := p.next()
	if field.kind != tokenIdent {
		return FilterExpression{}, fmt.Errorf("expected field, got %q", field.value)
	}
	opTok := p.next()
	if opTok.kind != tokenOperator && opTok.kind != tokenIdent {
		return FilterExpression{}, fmt.Errorf("expected operator after %s", field.value)
	}
	op, err := parseAdvancedOp(opTok.value)
	if err != nil {
		return FilterExpression{}, err
	}
	if op == IsNull || op == NotNull {
		return conditionExpression(field.value, op, nil), nil
	}
	if op == In && p.match(tokenLParen) {
		values := []any{}
		for {
			value := p.next()
			if value.kind != tokenString && value.kind != tokenIdent {
				return FilterExpression{}, fmt.Errorf("expected IN value after %s", field.value)
			}
			values = append(values, value.value)
			if p.match(tokenRParen) {
				break
			}
			if !p.match(tokenComma) {
				return FilterExpression{}, fmt.Errorf("expected comma in IN list")
			}
		}
		return conditionExpression(field.value, op, values), nil
	}
	value := p.next()
	if value.kind != tokenString && value.kind != tokenIdent {
		return FilterExpression{}, fmt.Errorf("expected value after %s", field.value)
	}
	return conditionExpression(field.value, op, parseFilterValue(op, value.value)), nil
}

func parseAdvancedOp(raw string) (Op, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "=":
		return Eq, nil
	case "!=", "<>":
		return Ne, nil
	case ">":
		return Gt, nil
	case ">=":
		return Gte, nil
	case "<":
		return Lt, nil
	case "<=":
		return Lte, nil
	case "LIKE":
		return Like, nil
	case "IN":
		return In, nil
	case "ISNULL", "IS_NULL":
		return IsNull, nil
	case "NOTNULL", "NOT_NULL":
		return NotNull, nil
	default:
		return parseFilterOp(raw)
	}
}

func (p *filterParser) peek() filterToken {
	if p.pos >= len(p.tokens) {
		return filterToken{kind: tokenEOF}
	}
	return p.tokens[p.pos]
}

func (p *filterParser) next() filterToken {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *filterParser) match(kind filterTokenKind) bool {
	if p.peek().kind != kind {
		return false
	}
	p.pos++
	return true
}

func lexFilter(raw string) []filterToken {
	tokens := []filterToken{}
	for i := 0; i < len(raw); {
		r := rune(raw[i])
		if unicode.IsSpace(r) {
			i++
			continue
		}
		switch raw[i] {
		case '(':
			tokens = append(tokens, filterToken{kind: tokenLParen, value: "("})
			i++
		case ')':
			tokens = append(tokens, filterToken{kind: tokenRParen, value: ")"})
			i++
		case ',':
			tokens = append(tokens, filterToken{kind: tokenComma, value: ","})
			i++
		case '\'', '"':
			quote := raw[i]
			start := i + 1
			i++
			for i < len(raw) && raw[i] != quote {
				i++
			}
			tokens = append(tokens, filterToken{kind: tokenString, value: raw[start:i]})
			if i < len(raw) {
				i++
			}
		case '=', '!', '<', '>':
			start := i
			i++
			if i < len(raw) && raw[i] == '=' {
				i++
			}
			tokens = append(tokens, filterToken{kind: tokenOperator, value: raw[start:i]})
		default:
			start := i
			for i < len(raw) && isFilterIdentRune(rune(raw[i])) {
				i++
			}
			if start == i {
				tokens = append(tokens, filterToken{kind: tokenIdent, value: string(raw[i])})
				i++
				continue
			}
			value := raw[start:i]
			switch strings.ToUpper(value) {
			case "AND":
				tokens = append(tokens, filterToken{kind: tokenAnd, value: value})
			case "OR":
				tokens = append(tokens, filterToken{kind: tokenOr, value: value})
			case "NOT":
				tokens = append(tokens, filterToken{kind: tokenNot, value: value})
			default:
				tokens = append(tokens, filterToken{kind: tokenIdent, value: value})
			}
		}
	}
	tokens = append(tokens, filterToken{kind: tokenEOF})
	return tokens
}

func isFilterIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '-'
}
