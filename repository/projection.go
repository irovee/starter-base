package repository

import (
	"strings"

	"github.com/irovee/starter-base/query"
)

type projectionJoin struct {
	Name         string
	SelectColumn func(string) string
	SelectAll    func() []string
	SelectInMain bool
}

type projectionPlan struct {
	Enabled        bool
	Columns        []string
	JoinedIncludes map[string]struct{}
}

func planProjection[K comparable](
	table string,
	idColumn string,
	fields query.FieldResolver[K],
	selectFields []K,
	includes []query.Include,
	joins []projectionJoin,
) projectionPlan {
	if table == "" {
		return projectionPlan{}
	}
	enabled := len(selectFields) > 0 || hasIncludeFields(includes) || hasIncludeSelectAll(includes, joins)
	if !enabled {
		return projectionPlan{}
	}
	cols := make([]string, 0, len(selectFields)+len(includes)+1)
	if len(selectFields) == 0 {
		if hasIncludeFields(includes) {
			if idColumn != "" {
				cols = append(cols, ColumnRef(table, idColumn))
			}
		} else {
			cols = append(cols, TableStar(table))
		}
	} else if idColumn != "" {
		cols = append(cols, ColumnRef(table, idColumn))
	}
	for _, f := range selectFields {
		col := fields.Column(f)
		if col == "" {
			continue
		}
		cols = append(cols, ColumnRef(table, col))
	}
	includeCols, joined := planIncludeProjection(includes, joins)
	cols = append(cols, includeCols...)
	return projectionPlan{
		Enabled:        true,
		Columns:        dedupeColumns(cols),
		JoinedIncludes: joined,
	}
}

func planIncludeProjection(includes []query.Include, joins []projectionJoin) ([]string, map[string]struct{}) {
	if len(includes) == 0 || len(joins) == 0 {
		return nil, nil
	}
	joinByName := make(map[string]projectionJoin, len(joins))
	for _, rule := range joins {
		if rule.Name == "" {
			continue
		}
		joinByName[rule.Name] = rule
	}
	cols := make([]string, 0, len(includes))
	joined := make(map[string]struct{})
	for _, inc := range includes {
		if inc.Name == "" {
			continue
		}
		rule, ok := joinByName[inc.Name]
		if !ok || !rule.SelectInMain {
			continue
		}
		if len(inc.Fields) == 0 {
			if inc.Full && rule.SelectAll != nil {
				if col := rule.SelectAll(); len(col) > 0 {
					cols = append(cols, col...)
					joined[inc.Name] = struct{}{}
				}
			}
			continue
		}
		if rule.SelectColumn == nil {
			continue
		}
		for _, field := range inc.Fields {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			col := rule.SelectColumn(field)
			if col == "" {
				continue
			}
			cols = append(cols, col)
		}
		joined[inc.Name] = struct{}{}
	}
	if len(joined) == 0 {
		joined = nil
	}
	return dedupeColumns(cols), joined
}

func hasIncludeFields(includes []query.Include) bool {
	for _, inc := range includes {
		if len(inc.Fields) > 0 {
			return true
		}
		if hasIncludeFields(inc.Children) {
			return true
		}
	}
	return false
}

func hasIncludeSelectAll(includes []query.Include, joins []projectionJoin) bool {
	if len(includes) == 0 || len(joins) == 0 {
		return false
	}
	joinByName := make(map[string]projectionJoin, len(joins))
	for _, rule := range joins {
		if rule.Name == "" {
			continue
		}
		joinByName[rule.Name] = rule
	}
	for _, inc := range includes {
		rule, ok := joinByName[inc.Name]
		if !ok || !rule.SelectInMain || !inc.Full || len(inc.Fields) > 0 || rule.SelectAll == nil {
			continue
		}
		if len(rule.SelectAll()) > 0 {
			return true
		}
	}
	return false
}
