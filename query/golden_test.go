package query

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

type goldenQueryCase struct {
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	Limit      int      `json:"limit"`
	Offset     int      `json:"offset"`
	Count      bool     `json:"count"`
	FieldsMode bool     `json:"fields_mode"`
	Select     []string `json:"select"`
	Includes   []string `json:"includes"`
	Sort       []string `json:"sort"`
	Filter     string   `json:"filter"`
}

func TestParseQueryGoldenFixtures(t *testing.T) {
	data, err := os.ReadFile("testdata/golden_queries.json")
	if err != nil {
		t.Fatalf("read golden queries: %v", err)
	}
	var cases []goldenQueryCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("parse golden queries: %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.URL, nil)
			q, fieldsMode := ParseQuery[string](req, ParseOptions[string]{
				RootFilterResolver: RootFilterResolverFromMap(map[string]string{
					"id":   "id",
					"name": "name",
				}),
				RootSortResolver: RootFilterResolverFromMap(map[string]string{
					"created_at": "created_at",
				}),
			})
			if q.ParseError != nil {
				t.Fatalf("parse query: %v", q.ParseError)
			}
			if fieldsMode != tc.FieldsMode || q.Page == nil || q.Page.Limit != tc.Limit || q.Page.Offset != tc.Offset || q.Count != tc.Count {
				t.Fatalf("unexpected query page: fieldsMode=%v query=%#v", fieldsMode, q)
			}
			if !reflect.DeepEqual(stringSlice(q.Select), tc.Select) {
				t.Fatalf("select mismatch: got %#v want %#v", q.Select, tc.Select)
			}
			if got := includeNames(q.Includes); !reflect.DeepEqual(got, tc.Includes) {
				t.Fatalf("includes mismatch: got %#v want %#v", got, tc.Includes)
			}
			if !reflect.DeepEqual(sortNames(q.Sort), tc.Sort) {
				t.Fatalf("sort mismatch: got %#v want %#v", q.Sort, tc.Sort)
			}
			if got := filterString(q.Filter); got != tc.Filter {
				t.Fatalf("filter mismatch: got %q want %q", got, tc.Filter)
			}
		})
	}
}

func stringSlice[K ~string](values []K) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, string(value))
	}
	return out
}

func includeNames(includes []Include) []string {
	out := make([]string, 0, len(includes))
	for _, include := range includes {
		out = append(out, include.Name)
	}
	return out
}

func sortNames[K ~string](sorts []Sort[K]) []string {
	out := make([]string, 0, len(sorts))
	for _, sort := range sorts {
		prefix := ""
		if sort.Desc {
			prefix = "-"
		}
		out = append(out, prefix+string(sort.Field))
	}
	return out
}

func filterString(expr Expr[string]) string {
	switch e := expr.(type) {
	case Cond[string]:
		return fmt.Sprintf("%s %s %v", e.Field, e.Op, e.Value)
	default:
		return fmt.Sprintf("%v", expr)
	}
}
