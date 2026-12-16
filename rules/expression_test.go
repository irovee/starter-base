package rules

import "testing"

type testCatalogue map[string]Parameter

func (c testCatalogue) Parameter(key string) (Parameter, bool) { value, ok := c[key]; return value, ok }

func TestParseAndEvaluate(t *testing.T) {
	catalogue := testCatalogue{"employment.status": {Key: "employment.status", Type: "select", Cardinality: "one", Operators: []string{"eq", "in"}}}
	expression, err := Parse([]byte(`{"schema_version":1,"predicate":{"parameter":"employment.status","operator":"eq","value":"ACTIVE"}}`), catalogue)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	matched, err := Evaluate(expression, map[string]any{"employment.status": "ACTIVE"})
	if err != nil || !matched {
		t.Fatalf("Evaluate = %v, %v", matched, err)
	}
}

func TestParseRejectsUnknownParameterAndOperator(t *testing.T) {
	catalogue := testCatalogue{"employee.status": {Operators: []string{"eq"}}}
	for _, input := range []string{
		`{"schema_version":1,"predicate":{"parameter":"employee.missing","operator":"eq","value":"x"}}`,
		`{"schema_version":1,"predicate":{"parameter":"employee.status","operator":"contains","value":"x"}}`,
	} {
		if _, err := Parse([]byte(input), catalogue); err == nil {
			t.Fatalf("Parse(%s) unexpectedly succeeded", input)
		}
	}
}

func TestEvaluateOperatorFamilies(t *testing.T) {
	facts := map[string]any{
		"tenure": float64(365),
		"joined": "2025-01-01",
		"name":   "Ada Lovelace",
		"units":  []any{"engineering", "research"},
	}
	tests := []Predicate{
		{Parameter: "tenure", Operator: "between", Value: []any{float64(100), float64(400)}},
		{Parameter: "joined", Operator: "lt", Value: "2026-01-01"},
		{Parameter: "name", Operator: "starts_with", Value: "Ada"},
		{Parameter: "units", Operator: "contains_all", Value: []any{"engineering", "research"}},
		{Parameter: "units", Operator: "not_contains", Value: "sales"},
	}
	for _, predicate := range tests {
		matched, err := Evaluate(Expression{Predicate: &predicate}, facts)
		if err != nil || !matched {
			t.Fatalf("%s: matched=%v err=%v", predicate.Operator, matched, err)
		}
	}
}

func TestParseRejectsTrailingJSON(t *testing.T) {
	catalogue := testCatalogue{"status": {Operators: []string{"eq"}}}
	_, err := Parse([]byte(`{"schema_version":1,"predicate":{"parameter":"status","operator":"eq","value":"active"}} {}`), catalogue)
	if err == nil {
		t.Fatal("expected trailing JSON rejection")
	}
}
