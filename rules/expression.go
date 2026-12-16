// Package rules defines the platform-owned, versioned rule expression contract.
package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const SchemaVersion = 1

// Expression is exactly one predicate or logical group.
type Expression struct {
	SchemaVersion int          `json:"schema_version,omitempty"`
	All           []Expression `json:"all,omitempty"`
	Any           []Expression `json:"any,omitempty"`
	Not           *Expression  `json:"not,omitempty"`
	Predicate     *Predicate   `json:"predicate,omitempty"`
}

type Predicate struct {
	Parameter string `json:"parameter"`
	Operator  string `json:"operator"`
	Value     any    `json:"value,omitempty"`
}

type Parameter struct {
	Key         string
	Type        string
	Cardinality string
	Operators   []string
}

type Catalogue interface {
	Parameter(string) (Parameter, bool)
}

func Parse(data []byte, catalogue Catalogue) (Expression, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var expression Expression
	if err := decoder.Decode(&expression); err != nil {
		return Expression{}, fmt.Errorf("decode rule expression: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return Expression{}, errors.New("rule expression contains trailing JSON")
		}
		return Expression{}, fmt.Errorf("decode trailing rule expression data: %w", err)
	}
	if expression.SchemaVersion != SchemaVersion {
		return Expression{}, fmt.Errorf("unsupported rule schema_version %d", expression.SchemaVersion)
	}
	if err := validate(expression, catalogue, 0); err != nil {
		return Expression{}, err
	}
	return expression, nil
}

func validate(expression Expression, catalogue Catalogue, depth int) error {
	if depth > 20 {
		return errors.New("rule expression exceeds maximum depth 20")
	}
	branches := 0
	if len(expression.All) > 0 {
		branches++
	}
	if len(expression.Any) > 0 {
		branches++
	}
	if expression.Not != nil {
		branches++
	}
	if expression.Predicate != nil {
		branches++
	}
	if branches != 1 {
		return errors.New("rule expression must contain exactly one of all, any, not, or predicate")
	}
	children := append(append([]Expression(nil), expression.All...), expression.Any...)
	if expression.Not != nil {
		children = append(children, *expression.Not)
	}
	for _, child := range children {
		if err := validate(child, catalogue, depth+1); err != nil {
			return err
		}
	}
	if expression.Predicate == nil {
		return nil
	}
	predicate := expression.Predicate
	parameter, ok := catalogue.Parameter(predicate.Parameter)
	if !ok {
		return fmt.Errorf("unknown rule parameter %q", predicate.Parameter)
	}
	for _, operator := range parameter.Operators {
		if operator == predicate.Operator {
			return nil
		}
	}
	return fmt.Errorf("operator %q is not allowed for %q", predicate.Operator, predicate.Parameter)
}

// Evaluate evaluates a validated expression against a typed fact map.
func Evaluate(expression Expression, facts map[string]any) (bool, error) {
	if expression.Predicate != nil {
		return evaluatePredicate(*expression.Predicate, facts)
	}
	if expression.Not != nil {
		value, err := Evaluate(*expression.Not, facts)
		return !value, err
	}
	if len(expression.All) > 0 {
		for _, child := range expression.All {
			value, err := Evaluate(child, facts)
			if err != nil || !value {
				return value, err
			}
		}
		return true, nil
	}
	for _, child := range expression.Any {
		value, err := Evaluate(child, facts)
		if err != nil {
			return false, err
		}
		if value {
			return true, nil
		}
	}
	return false, nil
}

func evaluatePredicate(predicate Predicate, facts map[string]any) (bool, error) {
	actual, exists := facts[predicate.Parameter]
	switch predicate.Operator {
	case "is_null":
		return !exists || actual == nil, nil
	case "not_null":
		return exists && actual != nil, nil
	case "eq":
		return reflect.DeepEqual(actual, predicate.Value), nil
	case "ne":
		return !reflect.DeepEqual(actual, predicate.Value), nil
	case "in", "not_in":
		values, ok := predicate.Value.([]any)
		if !ok {
			return false, errors.New("in operator requires an array value")
		}
		found := false
		for _, value := range values {
			if reflect.DeepEqual(actual, value) {
				found = true
				break
			}
		}
		if predicate.Operator == "not_in" {
			found = !found
		}
		return found, nil
	case "gt", "gte", "lt", "lte":
		comparison, err := compare(actual, predicate.Value)
		if err != nil {
			return false, err
		}
		switch predicate.Operator {
		case "gt":
			return comparison > 0, nil
		case "gte":
			return comparison >= 0, nil
		case "lt":
			return comparison < 0, nil
		default:
			return comparison <= 0, nil
		}
	case "between":
		values, ok := predicate.Value.([]any)
		if !ok || len(values) != 2 {
			return false, errors.New("between operator requires a two-item array value")
		}
		low, err := compare(actual, values[0])
		if err != nil {
			return false, err
		}
		high, err := compare(actual, values[1])
		return low >= 0 && high <= 0, err
	case "contains", "starts_with", "ends_with":
		if predicate.Operator == "contains" {
			if actualValues, ok := actual.([]any); ok {
				for _, item := range actualValues {
					if reflect.DeepEqual(item, predicate.Value) {
						return true, nil
					}
				}
				return false, nil
			}
		}
		actualText, actualOK := actual.(string)
		expectedText, expectedOK := predicate.Value.(string)
		if !actualOK || !expectedOK {
			return false, fmt.Errorf("%s operator requires string operands", predicate.Operator)
		}
		switch predicate.Operator {
		case "contains":
			return strings.Contains(actualText, expectedText), nil
		case "starts_with":
			return strings.HasPrefix(actualText, expectedText), nil
		default:
			return strings.HasSuffix(actualText, expectedText), nil
		}
	case "contains_any", "contains_all":
		actualValues, ok := actual.([]any)
		if !ok {
			return false, fmt.Errorf("%s operator requires an array fact", predicate.Operator)
		}
		expectedValues, ok := predicate.Value.([]any)
		if !ok || len(expectedValues) == 0 {
			return false, fmt.Errorf("%s operator requires a non-empty array value", predicate.Operator)
		}
		matched := 0
		for _, expected := range expectedValues {
			for _, item := range actualValues {
				if reflect.DeepEqual(item, expected) {
					matched++
					break
				}
			}
		}
		if predicate.Operator == "contains_all" {
			return matched == len(expectedValues), nil
		}
		return matched > 0, nil
	case "not_contains":
		actualValues, ok := actual.([]any)
		if !ok {
			return false, errors.New("not_contains operator requires an array fact")
		}
		for _, item := range actualValues {
			if reflect.DeepEqual(item, predicate.Value) {
				return false, nil
			}
		}
		return true, nil
	case "is_empty", "is_not_empty":
		empty := !exists || actual == nil
		switch value := actual.(type) {
		case string:
			empty = value == ""
		case []any:
			empty = len(value) == 0
		}
		if predicate.Operator == "is_not_empty" {
			return !empty, nil
		}
		return empty, nil
	default:
		return false, fmt.Errorf("operator %q is not implemented", predicate.Operator)
	}
}

func compare(left, right any) (int, error) {
	if leftTime, ok := asTime(left); ok {
		rightTime, valid := asTime(right)
		if !valid {
			return 0, errors.New("comparison operands must both be dates or timestamps")
		}
		if leftTime.Before(rightTime) {
			return -1, nil
		}
		if leftTime.After(rightTime) {
			return 1, nil
		}
		return 0, nil
	}
	leftNumber, leftOK := asFloat(left)
	rightNumber, rightOK := asFloat(right)
	if leftOK && rightOK {
		if leftNumber < rightNumber {
			return -1, nil
		}
		if leftNumber > rightNumber {
			return 1, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("comparison requires numeric or RFC3339/date operands, got %T and %T", left, right)
}

func asFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

func asTime(value any) (time.Time, bool) {
	if typed, ok := value.(time.Time); ok {
		return typed, true
	}
	text, ok := value.(string)
	if !ok {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		parsed, err := time.Parse(layout, text)
		if err == nil {
			return parsed, true
		}
	}
	if unix, err := strconv.ParseInt(text, 10, 64); err == nil {
		return time.Unix(unix, 0).UTC(), true
	}
	return time.Time{}, false
}
