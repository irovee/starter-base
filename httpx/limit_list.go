package httpx

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// LimitListOptions is the base contract for list endpoints that only need a
// bounded limit query parameter and optional forbidden query keys.
type LimitListOptions struct {
	Limit int
}

// LimitListParseConfig configures ParseLimitListOptions.
type LimitListParseConfig struct {
	DefaultLimit        int
	MaxLimit            int
	ForbiddenQueryKeys  []string
	ForbiddenQueryError func(string) error
}

// ParseLimitListOptions parses a bounded limit query parameter and rejects
// configured forbidden query keys through the standard error envelope.
func ParseLimitListOptions(c *gin.Context, cfg LimitListParseConfig) (LimitListOptions, bool) {
	opts := LimitListOptions{Limit: cfg.DefaultLimit}
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	maxLimit := cfg.MaxLimit
	if maxLimit <= 0 {
		maxLimit = 100
	}
	for _, key := range cfg.ForbiddenQueryKeys {
		if _, ok := c.GetQuery(key); ok {
			var err error = baseerrors.New(baseerrors.KindValidation, key+" query parameter is forbidden", nil)
			if cfg.ForbiddenQueryError != nil {
				err = cfg.ForbiddenQueryError(key)
			}
			WriteError(c, err, nil)
			return LimitListOptions{}, false
		}
	}
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxLimit {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "limit must be between 1 and "+strconv.Itoa(maxLimit), nil), nil)
			return LimitListOptions{}, false
		}
		opts.Limit = parsed
	}
	return opts, true
}
