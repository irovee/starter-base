package repository

import "github.com/irovee/starter-base/query"

// QueryPlan is the repository execution plan derived from a validated
// query.Query.
//
// The plan separates request semantics from SQL application: it decides
// projection, joined includes, default sorting, count behavior, and include
// loader skips before GORM is mutated.
type QueryPlan[K comparable] struct {
	Query          query.Query[K]
	Projection     projectionPlan
	SkipIncludes   map[string]struct{}
	ApplyJoins     bool
	ProjectionMode bool
	CountMode      bool
}

func buildQueryPlan[K comparable](
	q query.Query[K],
	table string,
	idColumn string,
	fields query.FieldResolver[K],
	joins []JoinRule[K],
	defaultSort []query.Sort[K],
	countMode bool,
) QueryPlan[K] {
	plan := QueryPlan[K]{
		Query:      q,
		ApplyJoins: len(joins) > 0,
		CountMode:  countMode,
	}
	if countMode {
		plan.Query = countQuery(q)
		return plan
	}
	plan.Projection = planProjection(table, idColumn, fields, q.Select, q.Includes, projectionJoins(joins))
	plan.ProjectionMode = plan.Projection.Enabled
	plan.SkipIncludes = plan.Projection.JoinedIncludes
	if len(plan.Query.Sort) == 0 && plan.Query.Cursor == nil && len(defaultSort) > 0 {
		plan.Query.Sort = append([]query.Sort[K]{}, defaultSort...)
	}
	if plan.Projection.Enabled {
		plan.Query.Select = nil
	}
	return plan
}

func countQuery[K comparable](q query.Query[K]) query.Query[K] {
	q.Select = nil
	q.Sort = nil
	q.Page = nil
	q.Cursor = nil
	q.Includes = nil
	q.Count = false
	q.Total = nil
	return q
}

func projectionJoins[K comparable](joins []JoinRule[K]) []projectionJoin {
	out := make([]projectionJoin, 0, len(joins))
	for _, rule := range joins {
		out = append(out, projectionJoin{
			Name:         rule.Name,
			SelectColumn: rule.SelectColumn,
			SelectAll:    rule.SelectAll,
			SelectInMain: rule.SelectInMain,
		})
	}
	return out
}
