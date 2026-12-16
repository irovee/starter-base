package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseSimpleListOptionsRejectsUnsupportedFilterAndSort(t *testing.T) {
	c, rec := simpleListContext(http.MethodGet, "/?national_id=secret")
	if _, ok := ParseSimpleListOptions(c, SimpleListParseConfig{
		Filters: map[string]string{"status": "status"},
		Sorts:   map[string]string{"created_at": "created_at"},
	}); ok {
		t.Fatal("ParseSimpleListOptions accepted unsupported filter")
	}
	if !strings.Contains(rec.Body.String(), `"code":"validation.unsupported_filter"`) {
		t.Fatalf("response body %s does not contain filter code", rec.Body.String())
	}

	c, rec = simpleListContext(http.MethodGet, "/?sort=national_id")
	if _, ok := ParseSimpleListOptions(c, SimpleListParseConfig{
		Filters: map[string]string{"status": "status"},
		Sorts:   map[string]string{"created_at": "created_at"},
	}); ok {
		t.Fatal("ParseSimpleListOptions accepted unsupported sort")
	}
	if !strings.Contains(rec.Body.String(), `"code":"validation.unsupported_sort"`) {
		t.Fatalf("response body %s does not contain sort code", rec.Body.String())
	}
}

func TestParseSimpleListOptionsAppliesExactFilterSortAndPagination(t *testing.T) {
	c, _ := simpleListContext(http.MethodGet, "/?status=active&sort=-created_at&limit=25&offset=5&include_archived=true")
	opts, ok := ParseSimpleListOptions(c, SimpleListParseConfig{
		Filters: map[string]string{"status": "status"},
		Sorts:   map[string]string{"created_at": "created_at"},
	})
	if !ok {
		t.Fatal("ParseSimpleListOptions rejected valid query")
	}
	if !opts.IncludeArchived || opts.Limit != 25 || opts.Offset != 5 {
		t.Fatalf("pagination options = %#v", opts)
	}
	if opts.Filters["status"] != "active" {
		t.Fatalf("status filter = %q", opts.Filters["status"])
	}
	if opts.SortField != "created_at" || !opts.SortDesc {
		t.Fatalf("sort options = %#v", opts)
	}
}

func simpleListContext(method, target string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	return c, rec
}
