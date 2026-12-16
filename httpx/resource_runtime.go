package httpx

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/observability"
	"github.com/irovee/starter-base/query"
)

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) parseQueryFromRequest(
	req *http.Request,
) (query.Query[K], bool) {
	if r.parseQuery != nil {
		return r.parseQuery(req)
	}
	return query.ParseQuery[K](req, query.ParseOptions[K]{
		RelationResolver:      r.relationResolver,
		RelationValueResolver: r.relationValueResolver,
		RootFilterResolver:    r.rootFilterResolver,
		RootSortResolver:      r.rootSortResolver,
		RootValueResolver:     r.rootValueResolver,
		RootFilterOp:          r.rootFilterOp,
		Limits:                r.queryLimits,
	})
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) patchFieldsFromBody(
	raw []byte,
) ([]K, error) {
	resolver := r.patchFieldResolver
	if resolver == nil {
		resolver = r.rootFilterResolver
	}
	if resolver == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "patch field resolver is not configured", nil)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, baseerrors.New(baseerrors.KindValidation, "request body is required", nil)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "invalid json body", err)
	}
	if len(payload) == 0 {
		return nil, baseerrors.New(baseerrors.KindValidation, "at least one patch field is required", nil)
	}
	fields := make([]K, 0, len(payload))
	for part := range payload {
		field, ok := resolver(part)
		if !ok {
			return nil, baseerrors.New(baseerrors.KindValidation, "request contains invalid patch field", nil)
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		return nil, baseerrors.New(baseerrors.KindValidation, "at least one patch field is required", nil)
	}
	return fields, nil
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) writeError(c *gin.Context, err error) {
	WriteError(c, err, r.logger)
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) bindOptions(op RequestOperation) BindOptions {
	return BindOptions{
		MaxBodyBytes:       r.maxBodyBytes,
		ResourceDefinition: r.requestDefinition,
		Operation:          op,
	}
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) startOperation(c *gin.Context, op string) (time.Time, Span) {
	ctx, span := r.tracer.Start(c.Request.Context(), "http.resource."+op, map[string]any{
		observability.FieldRequestID: GetRequestID(c.Request.Context()),
		observability.FieldOperation: op,
		observability.FieldMethod:    c.Request.Method,
		observability.FieldPath:      c.Request.URL.Path,
	})
	c.Request = c.Request.WithContext(ctx)
	return time.Now(), span
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) finishOperation(c *gin.Context, op string, start time.Time, span Span) {
	duration := time.Since(start)
	fields := map[string]any{
		observability.FieldRequestID: GetRequestID(c.Request.Context()),
		observability.FieldOperation: op,
		observability.FieldMethod:    c.Request.Method,
		observability.FieldPath:      c.Request.URL.Path,
		observability.FieldStatus:    c.Writer.Status(),
		observability.FieldDuration:  duration,
	}
	if span != nil {
		span.End(nil)
	}
	r.metrics.Count(c.Request.Context(), observability.MetricHTTPResourceOperations, 1, fields)
	r.metrics.ObserveDuration(c.Request.Context(), observability.MetricHTTPResourceOperationDur, duration, fields)
	if c.Writer.Status() >= http.StatusInternalServerError {
		r.logger.Error(c.Request.Context(), "http resource operation", fields)
		return
	}
	r.logger.Info(c.Request.Context(), "http resource operation", fields)
}
