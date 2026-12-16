package httpx

import (
	"bytes"
	"io"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/swaggerparams"
)

var protectedTenantParameterNames = map[string]struct{}{
	"tenant": {}, "tenant_id": {}, "tenant-id": {}, "tenantid": {},
}

func enforceRouteRequestBoundary(params []swaggerparams.RouteParam, next gin.HandlerFunc) gin.HandlerFunc {
	allowed := make(map[string]map[string]struct{})
	for _, param := range params {
		location := strings.ToLower(strings.TrimSpace(param.In))
		name := normalizeProtectedParameter(param.Name)
		if _, protected := protectedTenantParameterNames[name]; !protected {
			continue
		}
		if allowed[location] == nil {
			allowed[location] = make(map[string]struct{})
		}
		allowed[location][name] = struct{}{}
	}
	return func(c *gin.Context) {
		for key := range c.Request.URL.Query() {
			if undeclaredProtectedParameter(key, allowed["query"]) {
				rejectProtectedParameter(c)
				return
			}
		}
		for _, param := range c.Params {
			if undeclaredProtectedParameter(param.Key, allowed["path"]) {
				rejectProtectedParameter(c)
				return
			}
		}
		mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(c.GetHeader("Content-Type"), ";", 2)[0]))
		if mediaType == "application/x-www-form-urlencoded" || mediaType == "multipart/form-data" {
			formValues := url.Values{}
			if mediaType == "application/x-www-form-urlencoded" {
				body, err := io.ReadAll(io.LimitReader(c.Request.Body, (1<<20)+1))
				if err != nil {
					WriteError(c, baseerrors.New(baseerrors.KindValidation, "invalid form body", err), nil)
					c.Abort()
					return
				}
				c.Request.Body = io.NopCloser(bytes.NewReader(body))
				if len(body) > 1<<20 {
					WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "request.body_too_large", "form body exceeds the protected request boundary", nil), nil)
					c.Abort()
					return
				}
				formValues, err = url.ParseQuery(string(body))
				if err != nil {
					WriteError(c, baseerrors.New(baseerrors.KindValidation, "invalid form body", err), nil)
					c.Abort()
					return
				}
			} else if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
				WriteError(c, baseerrors.New(baseerrors.KindValidation, "invalid form body", err), nil)
				c.Abort()
				return
			}
			if mediaType == "multipart/form-data" {
				formValues = c.Request.Form
			}
			for key := range formValues {
				if undeclaredProtectedParameter(key, allowed["form"]) && undeclaredProtectedParameter(key, allowed["formdata"]) {
					rejectProtectedParameter(c)
					return
				}
			}
		}
		if next != nil {
			next(c)
		}
	}
}

func normalizeProtectedParameter(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func undeclaredProtectedParameter(name string, allowed map[string]struct{}) bool {
	name = normalizeProtectedParameter(name)
	if _, protected := protectedTenantParameterNames[name]; !protected {
		return false
	}
	_, ok := allowed[name]
	return !ok
}

func rejectProtectedParameter(c *gin.Context) {
	WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "tenant.request_source_forbidden", "tenant identifiers are not accepted from this request source", nil), nil)
	c.Abort()
}
