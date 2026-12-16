package httpx

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

type SimpleListOptions struct {
	IncludeArchived bool
	Limit           int
	Offset          int
	Filters         map[string]string
	SortField       string
	SortDesc        bool
}

func DefaultSimpleListOptions() SimpleListOptions {
	return SimpleListOptions{
		Limit:   50,
		Offset:  0,
		Filters: map[string]string{},
	}
}

type SimpleListParseConfig struct {
	Filters map[string]string
	Sorts   map[string]string
}

func ParseSimpleListOptions(c *gin.Context, cfg SimpleListParseConfig) (SimpleListOptions, bool) {
	opts := DefaultSimpleListOptions()
	values := c.Request.URL.Query()
	for key, vals := range values {
		if len(vals) > 1 {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "repeated query parameters are not supported", nil), nil)
			return opts, false
		}
		if key == "limit" || key == "offset" || key == "sort" || key == "include_archived" {
			continue
		}
		column, ok := cfg.Filters[key]
		if !ok {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.unsupported_filter", "unsupported filter: "+key, nil), nil)
			return opts, false
		}
		if strings.Contains(vals[0], ",") {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "comma list filters are not supported", nil), nil)
			return opts, false
		}
		opts.Filters[column] = vals[0]
	}
	if raw := strings.TrimSpace(c.Query("include_archived")); raw != "" {
		if raw != "true" && raw != "false" {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "include_archived must be true or false", nil), nil)
			return opts, false
		}
		opts.IncludeArchived = raw == "true"
	}
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit <= 0 || limit > 100 {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "limit must be between 1 and 100", nil), nil)
			return opts, false
		}
		opts.Limit = limit
	}
	if raw := strings.TrimSpace(c.Query("offset")); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil || offset < 0 {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "offset must be a non-negative integer", nil), nil)
			return opts, false
		}
		opts.Offset = offset
	}
	if raw := strings.TrimSpace(c.Query("sort")); raw != "" {
		if strings.Contains(raw, ",") {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.unsupported_sort", "multiple sort fields are not supported", nil), nil)
			return opts, false
		}
		desc := strings.HasPrefix(raw, "-")
		field := strings.TrimPrefix(raw, "-")
		column, ok := cfg.Sorts[field]
		if !ok {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.unsupported_sort", "unsupported sort: "+field, nil), nil)
			return opts, false
		}
		opts.SortField = column
		opts.SortDesc = desc
	}
	return opts, true
}
