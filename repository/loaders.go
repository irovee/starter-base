package repository

import (
	"context"
	"strings"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

// BelongsToConfig configures deferred loading for a single related row.
//
// FRAMEWORK-EXTENSION-POINT:
// Use this for relation includes that should be loaded after root rows are
// selected. It preserves root query counts and keeps nested include behavior out
// of HTTP handlers.
type BelongsToConfig[T any, ID comparable, R any] struct {
	ParentID            func(*T) ID
	RelID               func(*R) ID
	Set                 func(*T, R)
	Model               any
	IDColumn            string
	SkipOnFields        bool
	ShouldLoad          func(*T) bool
	FilterSQL           string
	Table               string
	Tenant              TenantConfig
	SoftDelete          SoftDeleteConfig
	ChildIncludeLoaders map[string]IncludeLoader[R]
}

// HasManyConfig configures deferred loading for collection relations.
//
// Query-count contract:
//   - Has-many relations should be loaded with IN queries after root selection
//     unless a relation filter requires a safe subquery.
type HasManyConfig[T any, ID comparable, C any] struct {
	ParentID            func(*T) ID
	ChildFK             func(*C) ID
	Set                 func(*T, []C)
	Model               any
	FKColumn            string
	SelectColumns       func(query.Include) []string
	FilterSQL           string
	Tenant              TenantConfig
	SoftDelete          SoftDeleteConfig
	ChildIncludeLoaders map[string]IncludeLoader[C]
	ChildTable          string
	ChildJoins          []JoinRuleAny
}

// SelectColumnsFromFields returns a projection builder that always includes the
// base columns plus any explicitly requested include fields.
//
// Extension:
//   - Base columns should include keys required to attach related records back
//     to their parent entities.
func SelectColumnsFromFields[K ~string](base []string, resolver func(K) string) func(query.Include) []string {
	return func(inc query.Include) []string {
		selectCols := make([]string, 0, len(base)+len(inc.Fields))
		selectCols = append(selectCols, base...)
		if len(inc.Fields) == 0 {
			return selectCols
		}
		for _, field := range inc.Fields {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			col := resolver(K(field))
			if col == "" {
				continue
			}
			selectCols = append(selectCols, col)
		}
		return selectCols
	}
}

// SelectColumnsIfFields limits selects only when include fields are provided.
// It returns nil when no fields are requested so the ORM can select all columns.
func SelectColumnsIfFields[K ~string](base []string, resolver func(K) string) func(query.Include) []string {
	return func(inc query.Include) []string {
		if inc.Full {
			return nil
		}
		if len(inc.Fields) == 0 && len(inc.Children) == 0 {
			return nil
		}
		selectCols := make([]string, 0, len(base)+len(inc.Fields))
		selectCols = append(selectCols, base...)
		for _, field := range inc.Fields {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			col := resolver(K(field))
			if col == "" {
				continue
			}
			selectCols = append(selectCols, col)
		}
		return dedupeColumns(selectCols)
	}
}

// ApplyIncludeLoaders executes deferred relation loaders for requested include
// paths.
//
// ARCHITECTURE-CONTRACT:
// Include loaders run in the repository layer after root entities are selected.
// Handlers and services should not manually hydrate relation graphs.
func ApplyIncludeLoaders[T any](
	ctx context.Context,
	db *gorm.DB,
	entities []*T,
	includes []query.Include,
	loaders map[string]IncludeLoader[T],
) error {
	if len(entities) == 0 || len(includes) == 0 || len(loaders) == 0 {
		return nil
	}
	for _, inc := range includes {
		loader, ok := loaders[inc.Name]
		if !ok || loader == nil {
			continue
		}
		if err := loader(ctx, db, entities, inc); err != nil {
			return err
		}
	}
	return nil
}

// ApplyJoinRulesForIncludes applies join-based include projections for nested
// loaders and returns selected columns plus includes that were satisfied by the
// join.
//
// AI-MAINTENANCE-NOTE:
// Keep relation select columns qualified. Bare child columns can become
// ambiguous when nested relations join tables with shared column names.
func ApplyJoinRulesForIncludes(
	tx *gorm.DB,
	table string,
	joins []JoinRuleAny,
	includes []query.Include,
) (*gorm.DB, []string, map[string]struct{}) {
	if len(joins) == 0 || len(includes) == 0 {
		return tx, nil, nil
	}
	joinByName := make(map[string]JoinRuleAny, len(joins))
	for _, rule := range joins {
		if rule.Name == "" {
			continue
		}
		joinByName[rule.Name] = rule
	}
	joined := make(map[string]struct{})
	for _, inc := range includes {
		rule, ok := joinByName[inc.Name]
		if !ok {
			continue
		}
		// A join is applied only when it is explicitly allowed for the requested
		// shape. Selecting relation fields and selecting the full relation have
		// different flags because their SQL width and row-multiplication risks
		// differ.
		if len(inc.Fields) > 0 {
			if rule.JoinOnSelect {
				tx = tx.Joins(rule.JoinSQL)
			}
		} else if rule.JoinOnInclude {
			tx = tx.Joins(rule.JoinSQL)
		}
		if rule.DistinctOn != "" {
			tx = tx.Distinct(rule.DistinctOn)
		}
	}
	projectionJoins := make([]projectionJoin, 0, len(joins))
	for _, rule := range joins {
		projectionJoins = append(projectionJoins, projectionJoin{
			Name:         rule.Name,
			SelectColumn: rule.SelectColumn,
			SelectAll:    rule.SelectAll,
			SelectInMain: rule.SelectInMain,
		})
	}
	includeCols, projected := planIncludeProjection(includes, projectionJoins)
	if len(projected) == 0 && len(includeCols) == 0 {
		return tx, nil, nil
	}
	cols := make([]string, 0, len(includeCols)+1)
	if table != "" {
		cols = append(cols, TableStar(table))
	}
	cols = append(cols, includeCols...)
	for name := range projected {
		joined[name] = struct{}{}
	}
	return tx, dedupeColumns(cols), joined
}

func filterIncludes(includes []query.Include, skip map[string]struct{}) []query.Include {
	if len(includes) == 0 || len(skip) == 0 {
		return includes
	}
	out := make([]query.Include, 0, len(includes))
	for _, inc := range includes {
		if _, ok := skip[inc.Name]; ok {
			continue
		}
		out = append(out, inc)
	}
	return out
}

func dedupeColumns(cols []string) []string {
	if len(cols) == 0 {
		return cols
	}
	seen := make(map[string]struct{}, len(cols))
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		if _, ok := seen[col]; ok {
			continue
		}
		seen[col] = struct{}{}
		out = append(out, col)
	}
	return out
}

// LoadBelongsTo returns an include loader that batches belongs-to IDs and
// attaches related rows to their parents.
func LoadBelongsTo[T any, ID comparable, R any](cfg BelongsToConfig[T, ID, R]) IncludeLoader[T] {
	return func(ctx context.Context, db *gorm.DB, parents []*T, inc query.Include) error {
		if cfg.SkipOnFields && len(inc.Fields) > 0 {
			return nil
		}
		ids := make([]ID, 0, len(parents))
		seen := make(map[ID]struct{}, len(parents))
		zero := *new(ID)
		for _, parent := range parents {
			if cfg.ShouldLoad != nil && !cfg.ShouldLoad(parent) {
				continue
			}
			id := cfg.ParentID(parent)
			if id == zero {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			return nil
		}
		var rels []R
		tx := db.WithContext(ctx)
		if cfg.Model != nil {
			tx = tx.Model(cfg.Model)
		}
		if cfg.FilterSQL != "" {
			tx = tx.Where(cfg.FilterSQL)
		}
		var err error
		tx, err = applyLoaderScopes(ctx, tx, cfg.Table, cfg.Tenant, cfg.SoftDelete, inc.IncludeDeleted)
		if err != nil {
			return err
		}
		if err := tx.Where(cfg.IDColumn+" IN ?", ids).Find(&rels).Error; err != nil {
			return err
		}
		byID := make(map[ID]R, len(rels))
		for i := range rels {
			r := rels[i]
			byID[cfg.RelID(&r)] = r
		}
		for _, parent := range parents {
			id := cfg.ParentID(parent)
			if rel, ok := byID[id]; ok {
				cfg.Set(parent, rel)
			}
		}
		if len(inc.Children) > 0 && len(rels) > 0 {
			ptrs := make([]*R, 0, len(rels))
			for i := range rels {
				ptrs = append(ptrs, &rels[i])
			}
			if err := ApplyIncludeLoaders(ctx, db, ptrs, inc.Children, cfg.ChildIncludeLoaders); err != nil {
				return err
			}
		}
		return nil
	}
}

// LoadHasMany returns an include loader that batches parent IDs and attaches
// matching child rows to each parent.
func LoadHasMany[T any, ID comparable, C any](cfg HasManyConfig[T, ID, C]) IncludeLoader[T] {
	return func(ctx context.Context, db *gorm.DB, parents []*T, inc query.Include) error {
		ids := make([]ID, 0, len(parents))
		zero := *new(ID)
		for _, parent := range parents {
			id := cfg.ParentID(parent)
			if id == zero {
				continue
			}
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			return nil
		}
		var children []C
		tx := db.WithContext(ctx)
		if cfg.Model != nil {
			tx = tx.Model(cfg.Model)
		}
		tx = tx.Where(cfg.FKColumn+" IN ?", ids)
		if cfg.FilterSQL != "" {
			tx = tx.Where(cfg.FilterSQL)
		}
		var err error
		tx, err = applyLoaderScopes(ctx, tx, cfg.ChildTable, cfg.Tenant, cfg.SoftDelete, inc.IncludeDeleted)
		if err != nil {
			return err
		}
		var selectCols []string
		if cfg.SelectColumns != nil {
			selectCols = cfg.SelectColumns(inc)
		}
		if len(selectCols) == 0 && inc.Full && cfg.ChildTable != "" {
			selectCols = []string{"\"" + cfg.ChildTable + "\".*"}
		}
		if len(selectCols) > 0 && cfg.ChildTable != "" {
			selectCols = qualifySelectColumns(selectCols, cfg.ChildTable)
		}
		childIncludes := inc.Children
		if len(inc.Children) > 0 && len(cfg.ChildJoins) > 0 {
			var joinCols []string
			var joined map[string]struct{}
			tableForJoin := cfg.ChildTable
			if len(selectCols) > 0 {
				tableForJoin = ""
			}
			tx, joinCols, joined = ApplyJoinRulesForIncludes(tx, tableForJoin, cfg.ChildJoins, inc.Children)
			selectCols = dedupeColumns(append(selectCols, joinCols...))
			childIncludes = filterIncludes(childIncludes, joined)
		}
		if len(selectCols) > 0 {
			tx = tx.Select(selectCols)
		}
		if err := tx.Find(&children).Error; err != nil {
			return err
		}
		if len(childIncludes) > 0 && len(children) > 0 {
			ptrs := make([]*C, 0, len(children))
			for i := range children {
				ptrs = append(ptrs, &children[i])
			}
			if err := ApplyIncludeLoaders(ctx, db, ptrs, childIncludes, cfg.ChildIncludeLoaders); err != nil {
				return err
			}
		}
		byParent := make(map[ID][]C, len(ids))
		for i := range children {
			child := children[i]
			parentID := cfg.ChildFK(&child)
			byParent[parentID] = append(byParent[parentID], child)
		}
		for _, parent := range parents {
			id := cfg.ParentID(parent)
			if items, ok := byParent[id]; ok {
				cfg.Set(parent, items)
			}
		}
		return nil
	}
}

func applyLoaderScopes(
	ctx context.Context,
	tx *gorm.DB,
	table string,
	tenantCfg TenantConfig,
	softDeleteCfg SoftDeleteConfig,
	includeDeleted bool,
) (*gorm.DB, error) {
	var err error
	tx, err = applyLoaderTenantFilter(ctx, tx, table, normalizeTenant(tenantCfg))
	if err != nil {
		return nil, err
	}
	return applyLoaderSoftDeleteFilter(tx, table, normalizeSoftDelete(softDeleteCfg), includeDeleted), nil
}

func applyLoaderTenantFilter(ctx context.Context, tx *gorm.DB, table string, cfg TenantConfig) (*gorm.DB, error) {
	if !cfg.Enabled {
		return tx, nil
	}
	tenantID, ok := ScopeTenantID(ctx)
	if !ok {
		if cfg.Required {
			return nil, baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil)
		}
		return tx, nil
	}
	return tx.Where(RawQualifiedColumn(table, cfg.Column)+" = ?", tenantID), nil
}

func applyLoaderSoftDeleteFilter(tx *gorm.DB, table string, cfg SoftDeleteConfig, includeDeleted bool) *gorm.DB {
	if !cfg.Enabled || includeDeleted {
		return tx
	}
	column := RawQualifiedColumn(table, cfg.Column)
	if cfg.Mode == SoftDeleteBool {
		return tx.Where(column+" = ?", false)
	}
	return tx.Where(column + " IS NULL")
}

func qualifySelectColumns(cols []string, table string) []string {
	if len(cols) == 0 || table == "" {
		return cols
	}
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		out = append(out, qualifySelectColumn(col, table))
	}
	return out
}

func qualifySelectColumn(col string, table string) string {
	col = strings.TrimSpace(col)
	if col == "" || table == "" {
		return col
	}
	upper := strings.ToUpper(col)
	if strings.Contains(upper, " AS ") || strings.Contains(col, ".") || strings.HasSuffix(col, "*") || strings.Contains(col, "(") {
		return col
	}
	return ColumnRef(table, col)
}
