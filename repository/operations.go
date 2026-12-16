package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/irovee/starter-base/observability"
)

type operationContext struct {
	start time.Time
	span  Span
	rows  *int64
	total *int64
	count *int
}

func (r *BaseRepository[T, ID, K]) startOperation(ctx context.Context, op string) *operationContext {
	fields := map[string]any{
		observability.FieldOperation: op,
		observability.FieldModel:     fmt.Sprintf("%T", r.model),
		"table":                      r.table,
	}
	ctx, span := r.tracer.Start(ctx, "repository."+op, fields)
	_ = ctx
	return &operationContext{start: time.Now(), span: span}
}

func (op *operationContext) rowsAffected(rows int64) {
	op.rows = &rows
}

func (op *operationContext) totalCount(total int64) {
	op.total = &total
}

func (op *operationContext) resultCount(count int) {
	op.count = &count
}

func (r *BaseRepository[T, ID, K]) finishOperation(ctx context.Context, name string, op *operationContext, err error) {
	if op == nil {
		return
	}
	duration := time.Since(op.start)
	outcome := "success"
	if err != nil {
		outcome = "error"
	}
	fields := map[string]any{
		observability.FieldOperation: name,
		observability.FieldModel:     fmt.Sprintf("%T", r.model),
		"table":                      r.table,
		observability.FieldDuration:  duration,
		observability.FieldOutcome:   outcome,
	}
	if op.rows != nil {
		fields["rows_affected"] = *op.rows
	}
	if op.total != nil {
		fields["total"] = *op.total
	}
	if op.count != nil {
		fields["result_count"] = *op.count
	}
	if op.span != nil {
		op.span.End(err)
	}
	r.metrics.Count(ctx, observability.MetricRepositoryOperations, 1, fields)
	r.metrics.ObserveDuration(ctx, observability.MetricRepositoryOperationTime, duration, fields)
}
