package httpx

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseLimitListOptionsRejectsForbiddenQueryKey(t *testing.T) {
	c, rec := simpleListContext(http.MethodGet, "/?tenant_id=01890f8e-7b6d-7cc0-88c4-dc0c0c07398a")

	if _, ok := ParseLimitListOptions(c, LimitListParseConfig{
		DefaultLimit:       50,
		MaxLimit:           200,
		ForbiddenQueryKeys: []string{"tenant_id"},
	}); ok {
		t.Fatal("ParseLimitListOptions accepted forbidden tenant_id query")
	}
	if !strings.Contains(rec.Body.String(), "tenant_id query parameter is forbidden") {
		t.Fatalf("response body %s does not contain forbidden query message", rec.Body.String())
	}
}

func TestParseLimitListOptionsAppliesDefaultAndConfiguredMaximum(t *testing.T) {
	c, _ := simpleListContext(http.MethodGet, "/")
	opts, ok := ParseLimitListOptions(c, LimitListParseConfig{
		DefaultLimit: 50,
		MaxLimit:     200,
	})
	if !ok {
		t.Fatal("ParseLimitListOptions rejected default query")
	}
	if opts.Limit != 50 {
		t.Fatalf("limit = %d, want 50", opts.Limit)
	}

	c, rec := simpleListContext(http.MethodGet, "/?limit=201")
	if _, ok := ParseLimitListOptions(c, LimitListParseConfig{
		DefaultLimit: 50,
		MaxLimit:     200,
	}); ok {
		t.Fatal("ParseLimitListOptions accepted limit above configured maximum")
	}
	if !strings.Contains(rec.Body.String(), `"code":"validation.invalid_format"`) {
		t.Fatalf("response body %s does not contain invalid format code", rec.Body.String())
	}

	c, _ = simpleListContext(http.MethodGet, "/?limit=125")
	opts, ok = ParseLimitListOptions(c, LimitListParseConfig{
		DefaultLimit: 50,
		MaxLimit:     200,
	})
	if !ok {
		t.Fatal("ParseLimitListOptions rejected valid limit")
	}
	if opts.Limit != 125 {
		t.Fatalf("limit = %d, want 125", opts.Limit)
	}
}
