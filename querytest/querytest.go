// Package querytest provides reusable list-query contract assertions for
// generated resources and service modules.
//
// Testing role:
//   - Helps product modules prove that metadata-derived query parsers accept the
//     standard base query contract and reject unknown fields/parameters.
//   - Keeps query behavior consistent without duplicating parser test matrices
//     in every module.
package querytest

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/irovee/starter-base/query"
)

// ListContract describes representative query parameters that must parse for a
// resource. Leave optional fields empty when a resource does not support that
// part of the list-query contract.
type ListContract[K ~string] struct {
	Options        query.ParseOptions[K]
	SelectField    string
	IncludePath    string
	SimpleFilter   string
	AdvancedFilter string
	SortField      string
}

type MatrixCase[K ~string] struct {
	Name       string
	Target     string
	Reject     bool
	FieldsMode bool
	Count      bool
	MinSelect  int
	MinInclude int
	MinSort    int
	WantFilter bool
	Options    query.ParseOptions[K]
}

// AssertListContract verifies the stable base list-query contract for one
// resource parser configuration.
func AssertListContract[K ~string](t testing.TB, c ListContract[K]) {
	t.Helper()
	matrix := []MatrixCase[K]{}
	if c.SelectField != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "fields", Target: "/?fields=" + c.SelectField, FieldsMode: true, MinSelect: 1})
	}
	if c.IncludePath != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "include", Target: "/?include=" + c.IncludePath, MinInclude: 1})
	}
	if c.SimpleFilter != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "filter", Target: "/?filter=" + c.SimpleFilter, WantFilter: true})
	}
	if c.AdvancedFilter != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "q", Target: "/?q=" + c.AdvancedFilter, WantFilter: true})
	}
	if c.SimpleFilter != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "reject_filter_field", Target: "/?filter=__base_unknown_field__:eq:test", Reject: true})
	}
	if c.AdvancedFilter != "" {
		matrix = append(matrix, MatrixCase[K]{Name: "reject_q_field", Target: "/?q=__base_unknown_field__='test'", Reject: true})
	}
	if c.SortField != "" {
		matrix = append(matrix,
			MatrixCase[K]{Name: "sort", Target: "/?sort=" + c.SortField, MinSort: 1},
			MatrixCase[K]{Name: "reject_sort_field", Target: "/?sort=__base_unknown_field__", Reject: true},
		)
	}
	matrix = append(matrix, MatrixCase[K]{Name: "count", Target: "/?count=true&limit=1&offset=0", Count: true})
	matrix = append(matrix, MatrixCase[K]{Name: "reject_unknown_param", Target: "/?unexpected_base_param=1", Reject: true})
	limited := c.Options
	limited.Limits = query.Limits{MaxLimit: 1}
	matrix = append(matrix, MatrixCase[K]{Name: "reject_limit", Target: "/?limit=2", Reject: true, Options: limited})
	limited = c.Options
	limited.Limits = query.Limits{MaxSelectFields: 1}
	matrix = append(matrix, MatrixCase[K]{Name: "reject_select_budget", Target: "/?fields=a,b", Reject: true, Options: limited})
	limited = c.Options
	limited.Limits = query.Limits{MaxIncludeDepth: 1}
	matrix = append(matrix, MatrixCase[K]{Name: "reject_include_depth", Target: "/?include=a.b", Reject: true, Options: limited})
	AssertMatrix(t, c.Options, matrix)
}

// AssertMatrix verifies multiple query parser cases.
//
// Extension:
//   - Add new matrix rows when the public base query contract changes.
//   - Do not use this helper to bless product-specific fallback parsing.
func AssertMatrix[K ~string](t testing.TB, defaults query.ParseOptions[K], cases []MatrixCase[K]) {
	t.Helper()
	for _, tc := range cases {
		opts := defaults
		if tc.Options.RootFilterResolver != nil || tc.Options.RootSortResolver != nil || tc.Options.Limits != (query.Limits{}) {
			opts = tc.Options
		}
		q, fieldsMode := parse(t, tc.Target, opts)
		if tc.Reject {
			if q.ParseError == nil {
				t.Fatalf("%s: expected query parse rejection for %s", tc.Name, tc.Target)
			}
			continue
		}
		requireNoParseError(t, q)
		if fieldsMode != tc.FieldsMode {
			t.Fatalf("%s: fields mode mismatch: got %v want %v", tc.Name, fieldsMode, tc.FieldsMode)
		}
		if q.Count != tc.Count {
			t.Fatalf("%s: count mismatch: got %v want %v", tc.Name, q.Count, tc.Count)
		}
		if len(q.Select) < tc.MinSelect || len(q.Includes) < tc.MinInclude || len(q.Sort) < tc.MinSort {
			t.Fatalf("%s: query shape too small: %#v", tc.Name, q)
		}
		if tc.WantFilter && q.Filter == nil {
			t.Fatalf("%s: expected filter expression for %s", tc.Name, tc.Target)
		}
	}
}

// AssertRejects verifies that a target URL fails query parsing.
func AssertRejects[K ~string](t testing.TB, target string, opts query.ParseOptions[K]) {
	t.Helper()
	assertRejects(t, target, opts)
}

// Parse parses a request target with the supplied options.
func Parse[K ~string](t testing.TB, target string, opts query.ParseOptions[K]) (query.Query[K], bool) {
	t.Helper()
	return parse(t, target, opts)
}

func parse[K ~string](t testing.TB, target string, opts query.ParseOptions[K]) (query.Query[K], bool) {
	t.Helper()
	req := httptest.NewRequest("GET", encodeSpaces(target), nil)
	return query.ParseQuery[K](req, opts)
}

func assertRejects[K ~string](t testing.TB, target string, opts query.ParseOptions[K]) {
	t.Helper()
	q, _ := parse(t, target, opts)
	if q.ParseError == nil {
		t.Fatalf("expected query parse rejection for %s", target)
	}
}

func requireNoParseError[K comparable](t testing.TB, q query.Query[K]) {
	t.Helper()
	if q.ParseError != nil {
		t.Fatalf("unexpected query parse error: %v", q.ParseError)
	}
}

func encodeSpaces(target string) string {
	return strings.ReplaceAll(fmt.Sprint(target), " ", "%20")
}
