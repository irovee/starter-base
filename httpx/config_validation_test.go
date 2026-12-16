package httpx

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
)

func TestNewResourceReturnsErrorOnInvalidConfig(t *testing.T) {
	assertHTTPXError(t, "resource service is required", func() error {
		_, err := NewResource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}](ResourceConfig[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]{
			PatchFieldResolver: func(raw string) (string, bool) { return raw, true },
		})
		return err
	})
}

func TestNewResourceFromDomainConfigReturnsErrorOnInvalidMetadata(t *testing.T) {
	assertHTTPXError(t, "resource definition fields are required", func() error {
		_, err := NewResourceFromDomainConfig[struct{}, string, string, struct{}, struct{}, struct{}, struct{}](
			nil,
			DomainHTTPConfig[string, struct{}]{
				ResourceDefinition: basemetadata.ResourceDefinition{
					Name:       "Test",
					TableName:  "tests",
					PrimaryKey: "id",
				},
				ListResponse: func(items []struct{}, q query.Query[string]) any { return items },
			},
		)
		return err
	})
}

func TestValidateDomainHTTPConfigRequiresCursorColumnForAutoMode(t *testing.T) {
	err := validateDomainHTTPConfig(DomainHTTPConfig[string, struct{}]{
		ResourceDefinition: validHTTPXResourceDefinition(),
		PaginationMode:     query.PaginationAuto,
		ListResponse:       func(items []struct{}, q query.Query[string]) any { return items },
	})
	if err == nil || !strings.Contains(err.Error(), "domain http cursor column is required") {
		t.Fatalf("expected cursor column error, got %v", err)
	}
}

func TestDomainHTTPConfigUsesPaginationFromResourceDefinition(t *testing.T) {
	def := validHTTPXResourceDefinition()
	def.Pagination = &basemetadata.PaginationDefinition{Mode: "cursor", CursorCol: "id", CursorDesc: false}
	cfg := applyDomainPaginationDefaults(DomainHTTPConfig[string, struct{}]{
		ResourceDefinition: def,
		ListResponse:       func(items []struct{}, q query.Query[string]) any { return items },
	})

	if cfg.PaginationMode != query.PaginationCursor || cfg.CursorColumn != "id" || cfg.CursorField != "id" {
		t.Fatalf("expected cursor config from metadata, got mode=%q column=%q field=%q", cfg.PaginationMode, cfg.CursorColumn, cfg.CursorField)
	}

	req := httptest.NewRequest("GET", "/?limit=15&after="+query.EncodeCursor("instrument-15"), nil)
	q, _ := query.ParseQuery(req, query.ParseOptions[string]{
		PaginationMode: cfg.PaginationMode,
		CursorField:    cfg.CursorField,
		CursorColumn:   cfg.CursorColumn,
		CursorDesc:     cfg.CursorDesc,
		Limits:         query.DefaultLimits(),
	})
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if q.Cursor == nil || q.Cursor.After != "instrument-15" || q.Cursor.Limit != 15 {
		t.Fatalf("expected decoded cursor query, got %#v", q.Cursor)
	}
}

func TestValidateDomainHTTPConfigRejectsNegativeQueryLimit(t *testing.T) {
	err := validateDomainHTTPConfig(DomainHTTPConfig[string, struct{}]{
		ResourceDefinition: validHTTPXResourceDefinition(),
		ListResponse:       func(items []struct{}, q query.Query[string]) any { return items },
		QueryLimits:        query.Limits{MaxLimit: -1},
	})
	if err == nil || !strings.Contains(err.Error(), "query max limit cannot be negative") {
		t.Fatalf("expected negative query limit error, got %v", err)
	}
}

func TestValidateDomainHTTPConfigRejectsNegativeQueryCost(t *testing.T) {
	err := validateDomainHTTPConfig(DomainHTTPConfig[string, struct{}]{
		ResourceDefinition: validHTTPXResourceDefinition(),
		ListResponse:       func(items []struct{}, q query.Query[string]) any { return items },
		QueryLimits:        query.Limits{MaxCost: -1},
	})
	if err == nil || !strings.Contains(err.Error(), "query max cost cannot be negative") {
		t.Fatalf("expected negative query cost error, got %v", err)
	}
}

func TestResourceParseQueryUsesConfiguredQueryLimits(t *testing.T) {
	req := httptest.NewRequest("GET", "/?limit=3", nil)
	resource := &Resource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]{
		queryLimits: query.NormalizeLimits(query.Limits{MaxLimit: 2}),
	}

	q, _ := resource.parseQueryFromRequest(req)
	if q.ParseError == nil || !strings.Contains(q.ParseError.Error(), "limit must be <= 2") {
		t.Fatalf("expected configured max limit error, got %v", q.ParseError)
	}
}

func TestResourceParseQueryUsesRootSortResolver(t *testing.T) {
	req := httptest.NewRequest("GET", "/?sort=-name", nil)
	resource := &Resource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]{
		rootSortResolver: func(raw string) (string, bool) {
			return raw, raw == "name"
		},
		queryLimits: query.DefaultLimits(),
	}

	q, _ := resource.parseQueryFromRequest(req)
	if q.ParseError != nil {
		t.Fatalf("unexpected parse error: %v", q.ParseError)
	}
	if len(q.Sort) != 1 || q.Sort[0].Field != "name" || !q.Sort[0].Desc {
		t.Fatalf("expected descending name sort, got %#v", q.Sort)
	}
}

func TestResourceParseQueryRejectsUnsortableField(t *testing.T) {
	req := httptest.NewRequest("GET", "/?sort=id", nil)
	resource := &Resource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]{
		rootSortResolver: func(raw string) (string, bool) {
			return raw, raw == "name"
		},
		queryLimits: query.DefaultLimits(),
	}

	q, _ := resource.parseQueryFromRequest(req)
	if q.ParseError == nil || !strings.Contains(q.ParseError.Error(), "sort field not allowed") {
		t.Fatalf("expected sort parse error, got %v", q.ParseError)
	}
}

func TestDomainFieldDefaultsExcludeTenantIDFromPublicFilters(t *testing.T) {
	def := validHTTPXResourceDefinition()
	def.Fields["tenant_id"] = basemetadata.FieldDefinition{
		Name:       "TenantID",
		JSONName:   "tenant_id",
		DBColumn:   "tenant_id",
		DataType:   basemetadata.REFERENCE,
		GoType:     "string",
		Filterable: true,
	}
	rootFields := rootFieldMap(fieldDefaultsConfig[string]{ResourceDefinition: def})
	if _, ok := rootFields["tenant_id"]; ok {
		t.Fatalf("tenant_id must not be a public root filter field: %#v", rootFields)
	}
	defaults := BuildSwaggerDefaults(SwaggerDefaultsConfig[string]{ResourceDefinition: def})
	for _, field := range defaults.RootFields {
		if field == "tenant_id" {
			t.Fatalf("tenant_id must not be advertised as a public filter field: %#v", defaults.RootFields)
		}
	}
}

func validHTTPXResourceDefinition() basemetadata.ResourceDefinition {
	return basemetadata.ResourceDefinition{
		Name:       "Test",
		TableName:  "tests",
		PrimaryKey: "id",
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				Name:         "ID",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     basemetadata.STRING,
				Responseable: true,
				Selectable:   true,
			},
			"name": {
				Name:         "Name",
				JSONName:     "name",
				DBColumn:     "name",
				DataType:     basemetadata.STRING,
				Requestable:  true,
				Responseable: true,
				Creatable:    true,
				Updatable:    true,
				Patchable:    true,
				Filterable:   true,
				Sortable:     true,
				Selectable:   true,
			},
		},
		Relationships: map[string]basemetadata.RelationshipDefinition{},
		AllowedPaths:  map[string]basemetadata.PathDefinition{},
	}
}

func assertHTTPXError(t *testing.T, want string, fn func() error) {
	t.Helper()
	err := fn()
	if err == nil {
		t.Fatalf("expected error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
}
