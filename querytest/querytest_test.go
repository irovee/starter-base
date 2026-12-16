package querytest

import (
	"testing"

	"github.com/irovee/starter-base/query"
)

func TestAssertListContract(t *testing.T) {
	AssertListContract[string](t, ListContract[string]{
		Options: query.ParseOptions[string]{
			RootFilterResolver: query.RootFilterResolverFromMap(map[string]string{
				"id":     "id",
				"status": "status",
			}),
			RootSortResolver: query.RootFilterResolverFromMap(map[string]string{
				"id": "id",
			}),
		},
		SelectField:    "id",
		SimpleFilter:   "status:eq:ACTIVE",
		AdvancedFilter: "status='ACTIVE'",
		SortField:      "id",
	})
}

func TestAssertRejects(t *testing.T) {
	AssertRejects[string](t, "/?limit=2", query.ParseOptions[string]{
		Limits: query.Limits{MaxLimit: 1},
	})
}

func TestAssertMatrix(t *testing.T) {
	opts := query.ParseOptions[string]{
		RootFilterResolver: query.RootFilterResolverFromMap(map[string]string{"id": "id"}),
		RootSortResolver:   query.RootFilterResolverFromMap(map[string]string{"id": "id"}),
	}
	AssertMatrix[string](t, opts, []MatrixCase[string]{
		{Name: "fields", Target: "/?fields=id", FieldsMode: true, MinSelect: 1},
		{Name: "count", Target: "/?count=true", Count: true},
		{Name: "filter", Target: "/?id=one", WantFilter: true},
		{Name: "sort", Target: "/?sort=id", MinSort: 1},
		{Name: "reject", Target: "/?unknown=one", Reject: true},
	})
}
