package query

import "testing"

func TestBuildColumnPredicateLikeUsesCaseInsensitiveContainsOperator(t *testing.T) {
	sql, args, err := BuildColumnPredicate("symbol", Like, "%a%")
	if err != nil {
		t.Fatalf("BuildColumnPredicate() error = %v", err)
	}
	if sql != "symbol ILIKE ?" {
		t.Fatalf("sql = %q, want symbol ILIKE ?", sql)
	}
	if len(args) != 1 || args[0] != "%a%" {
		t.Fatalf("args = %#v, want %%a%%", args)
	}
}

func TestBuildExprRendersNestedNot(t *testing.T) {
	expr := NOT[string](OR[string](C("status", Eq, "archived"), C("status", Eq, "deleted")))
	sql, args, err := buildExpr(expr, FieldResolverFunc[string](func(field string) string { return field }), nil)
	if err != nil {
		t.Fatalf("buildExpr() error = %v", err)
	}
	if sql != "NOT ((status = ?) OR (status = ?))" {
		t.Fatalf("sql = %q", sql)
	}
	if len(args) != 2 || args[0] != "archived" || args[1] != "deleted" {
		t.Fatalf("args = %#v", args)
	}
}
