package query

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/basemetadata"
)

func TestParseFieldsNested(t *testing.T) {
	fields, includes := ParseFields[string]("comments.replies.author.email")
	if len(fields) != 0 {
		t.Fatalf("expected no root fields, got %v", fields)
	}
	comments := findInclude(includes, "comments")
	if comments == nil {
		t.Fatal("expected comments include")
	}
	replies := findInclude(comments.Children, "replies")
	if replies == nil {
		t.Fatal("expected replies include")
	}
	author := findInclude(replies.Children, "author")
	if author == nil {
		t.Fatal("expected author include")
	}
	if len(author.Fields) != 1 || author.Fields[0] != "email" {
		t.Fatalf("expected author.email field, got %v", author.Fields)
	}
}

func TestParseIncludesNestedMarksFull(t *testing.T) {
	includes := ParseIncludes("comments.replies.author")
	comments := findInclude(includes, "comments")
	if comments == nil || !comments.Full {
		t.Fatalf("expected comments full include, got %+v", comments)
	}
	replies := findInclude(comments.Children, "replies")
	if replies == nil || !replies.Full {
		t.Fatalf("expected replies full include, got %+v", replies)
	}
	author := findInclude(replies.Children, "author")
	if author == nil || !author.Full {
		t.Fatalf("expected author full include, got %+v", author)
	}
}

func TestIncludeParsingUsesCanonicalRecursiveOrder(t *testing.T) {
	_, fieldIncludes := ParseFields[string]("zeta.beta.name,alpha.name,zeta.alpha.name")
	assertIncludeOrder(t, fieldIncludes, "alpha", "zeta")
	zeta := findInclude(fieldIncludes, "zeta")
	if zeta == nil {
		t.Fatal("expected zeta include")
	}
	assertIncludeOrder(t, zeta.Children, "alpha", "beta")

	includes := ParseIncludes("zeta.beta,zeta.alpha,alpha")
	assertIncludeOrder(t, includes, "alpha", "zeta")
	zeta = findInclude(includes, "zeta")
	if zeta == nil {
		t.Fatal("expected zeta include")
	}
	assertIncludeOrder(t, zeta.Children, "alpha", "beta")
}

func TestMergeIncludesUsesCanonicalRecursiveOrder(t *testing.T) {
	merged := MergeIncludes(
		[]Include{{Name: "zeta", Children: []Include{{Name: "beta"}}}},
		[]Include{{Name: "alpha", Full: true}, {Name: "zeta", Children: []Include{{Name: "alpha", IncludeDeleted: true}}}},
	)
	assertIncludeOrder(t, merged, "alpha", "zeta")
	zeta := findInclude(merged, "zeta")
	if zeta == nil {
		t.Fatal("expected zeta include")
	}
	assertIncludeOrder(t, zeta.Children, "alpha", "beta")
	alpha := findInclude(zeta.Children, "alpha")
	if alpha == nil || !alpha.IncludeDeleted {
		t.Fatalf("expected merged child flags to be preserved, got %+v", alpha)
	}
}

func TestMergeIncludesPreservesFullAndChildren(t *testing.T) {
	base := []Include{
		{
			Name: "comments",
			Children: []Include{
				{
					Name: "replies",
					Children: []Include{
						{Name: "author", Fields: []string{"email"}},
					},
				},
			},
		},
	}
	extra := []Include{{Name: "comments", Full: true}}
	merged := MergeIncludes(base, extra)
	comments := findInclude(merged, "comments")
	if comments == nil || !comments.Full {
		t.Fatalf("expected comments full include, got %+v", comments)
	}
	author := findInclude(findInclude(comments.Children, "replies").Children, "author")
	if author == nil || len(author.Fields) != 1 || author.Fields[0] != "email" {
		t.Fatalf("expected author.email field, got %+v", author)
	}
}

func TestParseQueryFieldsModeWithEmptyFieldsParam(t *testing.T) {
	req := httptest.NewRequest("GET", "/?fields=&include=comments", nil)
	q, fieldsMode := ParseQuery[string](req, ParseOptions[string]{})
	if !fieldsMode {
		t.Fatal("expected fields mode true")
	}
	if len(q.Select) != 0 {
		t.Fatalf("expected empty select, got %v", q.Select)
	}
	comments := findInclude(q.Includes, "comments")
	if comments == nil || !comments.Full {
		t.Fatalf("expected comments full include, got %+v", comments)
	}
}

func TestParseQueryIncludeDeleted(t *testing.T) {
	req := httptest.NewRequest("GET", "/?include_deleted=true", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{})
	if !q.IncludeDeleted {
		t.Fatal("expected include_deleted true")
	}
}

func TestParseQueryCount(t *testing.T) {
	req := httptest.NewRequest("GET", "/?count=true", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{})
	if !q.Count {
		t.Fatal("expected count true")
	}
}

func TestParseQueryFunctionFilterUnescapesQuotedSearchValue(t *testing.T) {
	req := httptest.NewRequest("GET", `/?q=or(like(name,%22Rahul%2C+%5C%22CRM%5C%22+%5C%5C+team%22),like(email,%22Rahul%2C+%5C%22CRM%5C%22+%5C%5C+team%22))`, nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: func(field string) (string, bool) {
			return field, field == "name" || field == "email"
		},
	})
	if q.ParseError != nil {
		t.Fatalf("parse escaped search expression: %v", q.ParseError)
	}
	or, ok := q.Filter.(Or[string])
	if !ok || len(or.Items) != 2 {
		t.Fatalf("expected two search conditions, got %#v", q.Filter)
	}
	for _, item := range or.Items {
		condition, ok := item.(Cond[string])
		if !ok || condition.Op != Like || condition.Value != `%Rahul, "CRM" \ team%` {
			t.Fatalf("unexpected search condition %#v", item)
		}
	}
}

func TestParseAdvancedFilterSupportsNestedExclusions(t *testing.T) {
	for _, raw := range []string{"not(eq(status,archived))", "NOT (status = archived OR status = deleted)"} {
		expr, err := ParseAdvancedFilter(raw)
		if err != nil {
			t.Fatalf("ParseAdvancedFilter(%q): %v", raw, err)
		}
		resolved, err := ResolveFilterExpression[string](expr, func(field string) (string, bool) { return field, field == "status" }, nil)
		if err != nil {
			t.Fatalf("ResolveFilterExpression(%q): %v", raw, err)
		}
		if _, ok := resolved.(Not[string]); !ok {
			t.Fatalf("expected NOT expression for %q, got %#v", raw, resolved)
		}
	}
}

func TestParseQuerySort(t *testing.T) {
	req := httptest.NewRequest("GET", "/?sort=name,-created_at", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootSortResolver: RootFilterResolverFromMap(map[string]string{
			"name":       "name",
			"created_at": "created_at",
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if len(q.Sort) != 2 {
		t.Fatalf("expected two sort fields, got %#v", q.Sort)
	}
	if q.Sort[0].Field != "name" || q.Sort[0].Desc {
		t.Fatalf("expected name asc sort, got %#v", q.Sort[0])
	}
	if q.Sort[1].Field != "created_at" || !q.Sort[1].Desc {
		t.Fatalf("expected created_at desc sort, got %#v", q.Sort[1])
	}
}

func TestParseQueryRejectsUnknownSort(t *testing.T) {
	req := httptest.NewRequest("GET", "/?sort=password", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootSortResolver: RootFilterResolverFromMap(map[string]string{
			"name": "name",
		}),
	})
	if q.ParseError == nil || !strings.Contains(q.ParseError.Error(), "sort field not allowed") {
		t.Fatalf("expected sort parse error, got %v", q.ParseError)
	}
}

func TestParseQueryUsesCursorByDefaultInAutoMode(t *testing.T) {
	req := httptest.NewRequest("GET", "/?limit=25", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationAuto,
		CursorField:    "id",
		CursorColumn:   "id",
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if q.Cursor == nil {
		t.Fatal("expected cursor")
	}
	if q.Cursor.Limit != 25 {
		t.Fatalf("expected cursor limit 25, got %d", q.Cursor.Limit)
	}
	if q.Page != nil {
		t.Fatal("expected offset page disabled")
	}
}

func TestParseQueryAllowsOffsetOnlyInOffsetMode(t *testing.T) {
	req := httptest.NewRequest("GET", "/?offset=10", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationOffset,
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if q.Page == nil || q.Page.Offset != 10 {
		t.Fatalf("expected offset page, got %#v", q.Page)
	}
}

func TestPageFromQueryUsesCursorLimit(t *testing.T) {
	page := PageFromQuery(Query[string]{
		Cursor: &CursorPage[string]{Limit: 25},
	})
	if page.Limit != 25 || page.Offset != 0 {
		t.Fatalf("expected cursor envelope page, got %#v", page)
	}
}

func TestParseQueryDecodesOpaqueCursor(t *testing.T) {
	token := EncodeCursor("2026-06-05T00:00:00Z")
	req := httptest.NewRequest("GET", "/?after="+token+"&limit=10", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationAuto,
		CursorField:    "created_at",
		CursorColumn:   "created_at",
		CursorDesc:     true,
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if q.Cursor == nil {
		t.Fatal("expected cursor")
	}
	if q.Cursor.After != "2026-06-05T00:00:00Z" {
		t.Fatalf("expected decoded cursor value, got %q", q.Cursor.After)
	}
	if q.Page != nil {
		t.Fatal("expected page to be disabled for cursor query")
	}
}

func TestParseQueryRejectsInvalidCursor(t *testing.T) {
	req := httptest.NewRequest("GET", "/?after=not-a-token", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationAuto,
		CursorField:    "id",
		CursorColumn:   "id",
	})
	assertParseErrorContains(t, q, "invalid cursor")
}

func TestParseQueryRejectsMixedOffsetAndCursor(t *testing.T) {
	req := httptest.NewRequest("GET", "/?offset=10", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationAuto,
		CursorField:    "id",
		CursorColumn:   "id",
	})
	assertParseErrorContains(t, q, "offset cannot be used with cursor pagination")
}

func TestParseQueryRejectsOffsetInCursorMode(t *testing.T) {
	req := httptest.NewRequest("GET", "/?offset=10", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationCursor,
		CursorField:    "id",
		CursorColumn:   "id",
	})
	assertParseErrorContains(t, q, "offset cannot be used with cursor pagination")
}

func TestParseQueryRejectsAfterAndBeforeTogether(t *testing.T) {
	after := EncodeCursor("id-1")
	before := EncodeCursor("id-2")
	req := httptest.NewRequest("GET", "/?after="+after+"&before="+before, nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		PaginationMode: PaginationAuto,
		CursorField:    "id",
		CursorColumn:   "id",
	})
	assertParseErrorContains(t, q, "after and before cannot be used together")
}

func TestParseQueryRootFilterInFromRepeatedParam(t *testing.T) {
	req := httptest.NewRequest("GET", "/?id=inst-1&id=inst-2", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"id": "id",
		}),
	})
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if cond.Op != In {
		t.Fatalf("expected IN op, got %s", cond.Op)
	}
	items, ok := cond.Value.([]any)
	if !ok || len(items) != 2 || items[0] != "inst-1" || items[1] != "inst-2" {
		t.Fatalf("expected 2 IN values, got %#v", cond.Value)
	}
}

func TestParseQueryRejectsForbiddenTenantFilterFields(t *testing.T) {
	resolver := RootFilterResolverFromMap(map[string]string{
		"name":      "name",
		"tenant_id": "tenant_id",
	})
	cases := []string{
		"/?filter=tenant_id:eq:01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		"/?q=tenant_id='01890f8e-7b6d-7cc0-88c4-dc0c0c07398f'",
		"/?tenant_id=01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
	}
	for _, target := range cases {
		req := httptest.NewRequest("GET", target, nil)
		q, _ := ParseQuery[string](req, ParseOptions[string]{
			RootFilterResolver:    resolver,
			ForbiddenFilterFields: []string{"tenant_id"},
		})
		if q.ParseError == nil || !strings.Contains(q.ParseError.Error(), "tenant_id") {
			t.Fatalf("%s: expected tenant_id parse error, got %v", target, q.ParseError)
		}
	}
}

func TestParseQueryGoldenListContract(t *testing.T) {
	req := httptest.NewRequest("GET", "/?fields=id&fields=author.email&include=replies.author&q=name='Rahul'&sort=-created_at&limit=25&offset=5&count=true", nil)
	q, fieldsMode := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"status": "status",
			"name":   "name",
		}),
		RootSortResolver: RootFilterResolverFromMap(map[string]string{
			"created_at": "created_at",
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if !fieldsMode || q.Page == nil || q.Page.Limit != 25 || q.Page.Offset != 5 || !q.Count {
		t.Fatalf("unexpected page/count contract: fieldsMode=%v query=%#v", fieldsMode, q)
	}
	if len(q.Select) != 1 || q.Select[0] != "id" {
		t.Fatalf("expected root id select, got %#v", q.Select)
	}
	if len(q.Sort) != 1 || q.Sort[0].Field != "created_at" || !q.Sort[0].Desc {
		t.Fatalf("expected created_at desc sort, got %#v", q.Sort)
	}
	cond, ok := q.Filter.(Cond[string])
	if !ok || cond.Field != "name" || cond.Op != Eq || cond.Value != "Rahul" {
		t.Fatalf("expected q filter on name, got %#v", q.Filter)
	}
	if findInclude(q.Includes, "author") == nil || findInclude(q.Includes, "replies") == nil {
		t.Fatalf("expected author and replies includes, got %#v", q.Includes)
	}
}

func TestParseQueryRootFilterInFromCSVParam(t *testing.T) {
	req := httptest.NewRequest("GET", "/?id=inst-1,inst-2", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"id": "id",
		}),
	})
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if cond.Op != In {
		t.Fatalf("expected IN op, got %s", cond.Op)
	}
	items, ok := cond.Value.([]any)
	if !ok || len(items) != 2 || items[0] != "inst-1" || items[1] != "inst-2" {
		t.Fatalf("expected 2 IN values, got %#v", cond.Value)
	}
}

func TestParseQueryCoercesRootFilterValues(t *testing.T) {
	req := httptest.NewRequest("GET", "/?age=42", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"age": "age",
		}),
		RootValueResolver: ValueResolverFromDefinition(basemetadata.ResourceDefinition{
			Fields: map[string]basemetadata.FieldDefinition{
				"age": {
					JSONName:   "age",
					DataType:   basemetadata.INTEGER,
					Filterable: true,
				},
			},
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if cond.Value != 42 {
		t.Fatalf("expected integer value 42, got %#v", cond.Value)
	}
}

func TestParseQueryRejectsInvalidRootFilterValue(t *testing.T) {
	req := httptest.NewRequest("GET", "/?age=abc", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"age": "age",
		}),
		RootValueResolver: ValueResolverFromDefinition(basemetadata.ResourceDefinition{
			Fields: map[string]basemetadata.FieldDefinition{
				"age": {
					JSONName:   "age",
					DataType:   basemetadata.INTEGER,
					Filterable: true,
				},
			},
		}),
	})
	assertParseErrorContains(t, q, "filter field age must be an integer")
}

func TestParseQueryCoercesAdvancedFilterValues(t *testing.T) {
	req := httptest.NewRequest("GET", "/?q=created_at>='2026-06-05T10:11:12Z'", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"created_at": "created_at",
		}),
		RootValueResolver: ValueResolverFromDefinition(basemetadata.ResourceDefinition{
			Fields: map[string]basemetadata.FieldDefinition{
				"created_at": {
					JSONName:   "created_at",
					DataType:   basemetadata.DATETIME,
					Filterable: true,
				},
			},
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if _, ok := cond.Value.(time.Time); !ok {
		t.Fatalf("expected time.Time value, got %#v", cond.Value)
	}
}

func TestParseQueryCoercesRelationFilterValues(t *testing.T) {
	req := httptest.NewRequest("GET", "/?author.active=true", nil)
	registry := RelationRegistry{
		ValueResolvers: map[string]FilterValueResolver{
			"author": ValueResolverFromDefinition(basemetadata.ResourceDefinition{
				Fields: map[string]basemetadata.FieldDefinition{
					"active": {
						JSONName:   "active",
						DataType:   basemetadata.BOOLEAN,
						Filterable: true,
					},
				},
			}),
		},
	}
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RelationResolver: func(relation, field string) (string, bool) {
			if relation == "author" && field == "active" {
				return "author.active", true
			}
			return "", false
		},
		RelationValueResolver: func(relation, field string, op Op, value any) (any, error) {
			return RelationFilterValueFromRegistry(relation, field, op, value, registry)
		},
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if cond.Value != true {
		t.Fatalf("expected boolean value true, got %#v", cond.Value)
	}
}

func TestParseQuerySimpleFilterParamsNormalizeToAnd(t *testing.T) {
	req := httptest.NewRequest("GET", "/?filter=status:eq:ACTIVE&filter=role.name:eq:ADMIN", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"status": "status",
		}),
		RelationResolver: func(relation, field string) (string, bool) {
			if relation == "role" && field == "name" {
				return "role.name", true
			}
			return "", false
		},
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	group, ok := q.Filter.(And[string])
	if !ok {
		t.Fatalf("expected AND filter, got %#v", q.Filter)
	}
	if len(group.Items) != 2 {
		t.Fatalf("expected 2 filters, got %d", len(group.Items))
	}
}

func TestParseQuerySimpleLikeFilterDefaultsToContainsPattern(t *testing.T) {
	req := httptest.NewRequest("GET", "/?filter=symbol:like:a", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"symbol": "symbol",
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	cond, ok := q.Filter.(Cond[string])
	if !ok {
		t.Fatalf("expected cond filter, got %#v", q.Filter)
	}
	if cond.Op != Like {
		t.Fatalf("op = %s, want LIKE", cond.Op)
	}
	if cond.Value != "%a%" {
		t.Fatalf("like value = %#v, want %%a%%", cond.Value)
	}
}

func TestParseQueryAdvancedFunctionLikeFilterDefaultsToContainsPattern(t *testing.T) {
	req := httptest.NewRequest("GET", "/?q=or(like(symbol,a),like(trading_symbol,a),like(name,a))", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"symbol":         "symbol",
			"trading_symbol": "trading_symbol",
			"name":           "name",
		}),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	group, ok := q.Filter.(Or[string])
	if !ok {
		t.Fatalf("expected OR filter, got %#v", q.Filter)
	}
	if len(group.Items) != 3 {
		t.Fatalf("expected 3 filters, got %d", len(group.Items))
	}
	for _, item := range group.Items {
		cond, ok := item.(Cond[string])
		if !ok {
			t.Fatalf("expected cond filter, got %#v", item)
		}
		if cond.Op != Like {
			t.Fatalf("op = %s, want LIKE", cond.Op)
		}
		if cond.Value != "%a%" {
			t.Fatalf("like value = %#v, want %%a%%", cond.Value)
		}
	}
}

func TestParseQueryAdvancedSQLFilter(t *testing.T) {
	req := httptest.NewRequest("GET", "/?q=(status='ACTIVE'%20OR%20status='PENDING')%20AND%20(role.name='ADMIN'%20OR%20role.name='MANAGER')", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"status": "status",
		}),
		RelationResolver: func(relation, field string) (string, bool) {
			if relation == "role" && field == "name" {
				return "role.name", true
			}
			return "", false
		},
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	group, ok := q.Filter.(And[string])
	if !ok {
		t.Fatalf("expected AND filter, got %#v", q.Filter)
	}
	if len(group.Items) != 2 {
		t.Fatalf("expected 2 OR children, got %d", len(group.Items))
	}
	for _, item := range group.Items {
		orGroup, ok := item.(Or[string])
		if !ok {
			t.Fatalf("expected OR child, got %#v", item)
		}
		if len(orGroup.Items) != 2 {
			t.Fatalf("expected 2 OR items, got %d", len(orGroup.Items))
		}
	}
}

func TestParseQueryAdvancedFunctionFilter(t *testing.T) {
	req := httptest.NewRequest("GET", "/?q=and(or(eq(status,ACTIVE),eq(status,PENDING)),or(eq(role.name,ADMIN),eq(role.name,MANAGER)))", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"status": "status",
		}),
		RelationResolver: func(relation, field string) (string, bool) {
			if relation == "role" && field == "name" {
				return "role.name", true
			}
			return "", false
		},
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	group, ok := q.Filter.(And[string])
	if !ok {
		t.Fatalf("expected AND filter, got %#v", q.Filter)
	}
	if len(group.Items) != 2 {
		t.Fatalf("expected 2 OR children, got %d", len(group.Items))
	}
}

func TestParseQueryFilterParseError(t *testing.T) {
	req := httptest.NewRequest("GET", "/?filter=status:bad:ACTIVE", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"status": "status",
		}),
	})
	if q.ParseError == nil {
		t.Fatal("expected parse error")
	}
}

func TestParseQueryRejectsInvalidLimit(t *testing.T) {
	req := httptest.NewRequest("GET", "/?limit=abc", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{})
	assertParseErrorContains(t, q, "limit must be a positive integer")
}

func TestParseQueryRejectsInvalidCount(t *testing.T) {
	req := httptest.NewRequest("GET", "/?count=maybe", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{})
	assertParseErrorContains(t, q, "count must be a boolean")
}

func TestParseQueryRejectsUnknownRootParam(t *testing.T) {
	req := httptest.NewRequest("GET", "/?unknown=value", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"id": "id",
		}),
	})
	assertParseErrorContains(t, q, "query parameter not allowed: unknown")
}

func TestParseQueryRejectsIncludeDepthOverLimit(t *testing.T) {
	req := httptest.NewRequest("GET", "/?include=a.b.c", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		Limits: Limits{MaxIncludeDepth: 2},
	})
	assertParseErrorContains(t, q, "include depth must be <= 2")
}

func TestParseQueryRejectsInValuesOverLimit(t *testing.T) {
	req := httptest.NewRequest("GET", "/?id=one,two,three", nil)
	q, _ := ParseQuery[string](req, ParseOptions[string]{
		RootFilterResolver: RootFilterResolverFromMap(map[string]string{
			"id": "id",
		}),
		Limits: Limits{MaxInValues: 2},
	})
	assertParseErrorContains(t, q, "filter IN values must contain <= 2 items")
}

func TestValidateLimitsRejectsSortFieldsOverLimit(t *testing.T) {
	err := ValidateLimits(Query[string]{
		Sort: []Sort[string]{
			{Field: "id"},
			{Field: "name"},
		},
	}, Limits{MaxSortFields: 1})
	if err == nil || !strings.Contains(err.Error(), "sort must contain <= 1 fields") {
		t.Fatalf("expected sort limit error, got %v", err)
	}
}

func TestValidateLimitsRejectsFilterDepthOverLimit(t *testing.T) {
	err := ValidateLimits(Query[string]{
		Filter: AND[string](
			OR[string](
				C[string]("id", Eq, "one"),
				C[string]("id", Eq, "two"),
			),
		),
	}, Limits{MaxFilterDepth: 2})
	if err == nil || !strings.Contains(err.Error(), "filter depth must be <= 2") {
		t.Fatalf("expected filter depth limit error, got %v", err)
	}
}

func TestValidateLimitsRejectsIncludeFieldProjectionOverLimit(t *testing.T) {
	err := ValidateLimits(Query[string]{
		Select: []string{"id"},
		Includes: []Include{
			{Name: "author", Fields: []string{"id", "email"}},
		},
	}, Limits{MaxSelectFields: 2})
	if err == nil || !strings.Contains(err.Error(), "fields must contain <= 2 fields") {
		t.Fatalf("expected field limit error, got %v", err)
	}
}

func TestValidateLimitsRejectsQueryCostOverLimit(t *testing.T) {
	err := ValidateLimits(Query[string]{
		Select: []string{"id", "name"},
		Includes: []Include{{
			Name:   "author",
			Fields: []string{"id", "email"},
			Children: []Include{{
				Name:   "profile",
				Fields: []string{"id"},
			}},
		}},
		Filter: C[string]("name", Eq, "Rahul"),
		Sort:   []Sort[string]{{Field: "id"}},
		Count:  true,
	}, Limits{MaxCost: 10})
	if err == nil || !strings.Contains(err.Error(), "query cost must be <= 10") {
		t.Fatalf("expected query cost error, got %v", err)
	}
}

func TestExcludeIncludes(t *testing.T) {
	includes := ParseIncludes("comments.replies.author,comments")
	limited := ExcludeIncludes(includes, []string{"comments.replies"})
	comments := findInclude(limited, "comments")
	if comments == nil {
		t.Fatal("expected comments include")
	}
	if len(comments.Children) != 0 {
		t.Fatalf("expected comments children excluded, got %+v", comments.Children)
	}
}

func assertParseErrorContains(t *testing.T, q Query[string], want string) {
	t.Helper()
	if q.ParseError == nil {
		t.Fatalf("expected parse error containing %q", want)
	}
	if !strings.Contains(q.ParseError.Error(), want) {
		t.Fatalf("expected parse error containing %q, got %v", want, q.ParseError)
	}
}

func findInclude(includes []Include, name string) *Include {
	for i := range includes {
		if includes[i].Name == name {
			return &includes[i]
		}
	}
	return nil
}

func assertIncludeOrder(t *testing.T, includes []Include, names ...string) {
	t.Helper()
	if len(includes) != len(names) {
		t.Fatalf("include count = %d, want %d: %#v", len(includes), len(names), includes)
	}
	for i, name := range names {
		if includes[i].Name != name {
			t.Fatalf("include[%d] = %q, want %q: %#v", i, includes[i].Name, name, includes)
		}
	}
}
