package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

// BaseRepositoryConfig wires a GORM model with the metadata required to execute
// typed queries safely.
//
// Fields is the allowlist that maps public field keys to SQL columns. Tenant
// and SoftDelete are applied to root queries, writes, and include loaders when
// relation configs pass the child resource settings through.
//
// ARCHITECTURE-CONTRACT:
// Repository configuration must come from generated metadata or a reviewed
// domain spec. Do not build this configuration from request parameters, raw
// JSON, or database introspection at runtime.
type BaseRepositoryConfig[T any, ID comparable, K comparable] struct {
	DB             *gorm.DB
	Model          any
	IDColumn       string
	Table          string
	Fields         query.FieldResolver[K]
	Includes       query.IncludeRegistry
	IncludeLoaders map[string]IncludeLoader[T]
	Joins          []JoinRule[K]
	DefaultSort    []query.Sort[K]
	Tenant         TenantConfig
	SoftDelete     SoftDeleteConfig
	OptimisticLock OptimisticLockConfig
	Access         AccessConfig
	Observability  Observability
	Limits         query.Limits
}

// BaseRepository provides generic CRUD operations using GORM.
//
// It owns the cross-cutting repository behavior shared by generated resources:
// tenant scoping, soft-delete scoping, typed filters, projection, joins,
// deferred include loading, count queries, and deterministic default sorting.
//
// SECURITY-CONTRACT:
// Tenant IDs must come from context and be applied by repository scopes. Client
// payloads, query strings, or headers controlled by callers must not decide the
// tenant used for persistence.
//
// AI-MAINTENANCE-NOTE:
// Keep repository callers on this typed API. Bypassing it with ad hoc SQL skips
// field allowlists, protected-write checks, query limits, tenant filters,
// soft-delete filters, instrumentation, and stable repository error mapping.
type BaseRepository[T any, ID comparable, K comparable] struct {
	db             *gorm.DB
	model          any
	idColumn       string
	table          string
	fields         query.FieldResolver[K]
	includes       query.IncludeRegistry
	includeLoaders map[string]IncludeLoader[T]
	joins          []JoinRule[K]
	defaultSort    []query.Sort[K]
	tenant         TenantConfig
	softDelete     SoftDeleteConfig
	optimisticLock OptimisticLockConfig
	access         AccessConfig
	limits         query.Limits
	protectedWrite map[string]struct{}
	protectedPatch map[string]struct{}
	logger         Logger
	metrics        Metrics
	tracer         Tracer
}

// BaseRepositoryPort defines the persistence contract consumed by base use
// cases.
//
// Architecture role:
//   - Allows services/use cases to depend on repository behavior rather than
//     concrete GORM details.
//   - Preserves the shared Query contract for filtering, sorting, pagination,
//     projection, and includes.
//
// Restrictions:
//   - Implementations must preserve tenant scoping, soft-delete behavior, and
//     protected write semantics.
//   - Handlers must not depend on this port directly; they call services.
type BaseRepositoryPort[T any, ID comparable, K comparable] interface {
	Create(ctx context.Context, entity *T) error
	GetByID(ctx context.Context, id ID) (*T, error)
	GetOne(ctx context.Context, query query.Query[K]) (*T, error)
	List(ctx context.Context, query query.Query[K]) ([]T, error)
	Count(ctx context.Context, query query.Query[K]) (int64, error)
	Update(ctx context.Context, entity *T) error
	Patch(ctx context.Context, entity *T, fields []K) error
	Delete(ctx context.Context, id ID) error
}

// ArchiveRestoreRepositoryPort adds soft-delete lifecycle operations when the
// repository metadata supports archive/restore controls.
type ArchiveRestoreRepositoryPort[ID comparable] interface {
	Archive(ctx context.Context, id ID) error
	Restore(ctx context.Context, id ID) error
}

// TransactionalRepositoryPort exposes transaction-scoped repository execution.
//
// WithTx returns a lightweight repository clone bound to the supplied GORM
// transaction. WithinTx opens a transaction and passes the scoped clone to the
// callback.
type TransactionalRepositoryPort[T any, ID comparable, K comparable] interface {
	WithTx(tx *gorm.DB) *BaseRepository[T, ID, K]
	WithinTx(ctx context.Context, fn func(*BaseRepository[T, ID, K]) error) error
}

func (r *BaseRepository[T, ID, K]) freshModel() any {
	if r.model == nil {
		return nil
	}
	t := reflect.TypeOf(r.model)
	if t.Kind() == reflect.Ptr {
		return reflect.New(t.Elem()).Interface()
	}
	return reflect.New(t).Interface()
}

func (r *BaseRepository[T, ID, K]) scopedDB(ctx context.Context) *gorm.DB {
	tx := r.dbForContext(ctx).WithContext(ctx)
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	return tx
}

// NewBaseRepository creates a repository from explicit runtime configuration.
//
// Failure scenarios:
//   - Missing database handle, model, table, ID column, field resolver, or
//     deterministic default sort.
//   - Incomplete tenant, soft-delete, relation, subquery, or optimistic-lock
//     configuration.
//
// Returns:
//   - A repository that applies normalized query limits and observability.
//   - A validation error when the repository contract is incomplete.
func NewBaseRepository[T any, ID comparable, K comparable](cfg BaseRepositoryConfig[T, ID, K]) (*BaseRepository[T, ID, K], error) {
	if err := validateBaseRepositoryConfig(cfg); err != nil {
		return nil, err
	}
	obs := normalizeObservability(cfg.Observability)
	return &BaseRepository[T, ID, K]{
		db:             cfg.DB,
		model:          cfg.Model,
		idColumn:       cfg.IDColumn,
		table:          cfg.Table,
		fields:         cfg.Fields,
		includes:       cfg.Includes,
		includeLoaders: cfg.IncludeLoaders,
		joins:          cfg.Joins,
		defaultSort:    cfg.DefaultSort,
		tenant:         normalizeTenant(cfg.Tenant),
		softDelete:     normalizeSoftDelete(cfg.SoftDelete),
		optimisticLock: normalizeOptimisticLock(cfg.OptimisticLock),
		access:         cfg.Access,
		limits:         query.NormalizeLimits(cfg.Limits),
		protectedWrite: protectedWriteColumns(normalizeTenant(cfg.Tenant), normalizeSoftDelete(cfg.SoftDelete), cfg.IDColumn),
		protectedPatch: protectedPatchColumns(normalizeTenant(cfg.Tenant), normalizeSoftDelete(cfg.SoftDelete), cfg.IDColumn),
		logger:         normalizeLogger(obs.Logger),
		metrics:        normalizeMetrics(obs.Metrics),
		tracer:         normalizeTracer(obs.Tracer),
	}, nil
}

// WithTx returns a repository clone that uses tx for all subsequent operations.
func (r *BaseRepository[T, ID, K]) WithTx(tx *gorm.DB) *BaseRepository[T, ID, K] {
	if tx == nil {
		return r
	}
	clone := *r
	clone.db = tx
	return &clone
}

func (r *BaseRepository[T, ID, K]) dbForContext(ctx context.Context) *gorm.DB {
	if tx, ok := GORMTxFromContext(ctx); ok {
		return tx
	}
	return r.db
}

// WithinTx executes fn with a repository clone bound to a single database
// transaction.
func (r *BaseRepository[T, ID, K]) WithinTx(ctx context.Context, fn func(*BaseRepository[T, ID, K]) error) error {
	if fn == nil {
		return baseerrors.New(baseerrors.KindValidation, "transaction function is required", nil)
	}
	// base:allow-direct-transaction
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(r.WithTx(tx))
	})
	return repositoryError("transaction", err)
}

// Create inserts entity after applying tenant values from context when required.
//
// Security:
//   - Tenant-scoped resources receive tenant ownership from context before the
//     insert executes.
//   - Protected write columns are controlled by repository configuration, not by
//     client payloads.
func (r *BaseRepository[T, ID, K]) Create(ctx context.Context, entity *T) (err error) {
	op := r.startOperation(ctx, "create")
	defer func() { r.finishOperation(ctx, "create", op, err) }()
	if err := r.applyTenantOnWrite(ctx, entity); err != nil {
		return err
	}
	if err := r.validateAccessOnCreate(ctx, entity); err != nil {
		return err
	}
	tx := r.scopedDB(ctx).Create(entity)
	op.rowsAffected(tx.RowsAffected)
	if err := tx.Error; err != nil {
		return repositoryError("create", err)
	}
	return nil
}

// GetByID loads one entity by primary key under tenant and soft-delete scopes.
func (r *BaseRepository[T, ID, K]) GetByID(ctx context.Context, id ID) (result *T, err error) {
	op := r.startOperation(ctx, "get_by_id")
	defer func() { r.finishOperation(ctx, "get_by_id", op, err) }()
	var entity T
	tx, err := r.applyTenantFilter(ctx, r.scopedDB(ctx))
	if err != nil {
		return nil, err
	}
	tx, err = r.applySoftDeleteFilter(tx, false)
	if err != nil {
		return nil, err
	}
	err = tx.First(&entity, r.idColumn+" = ?", id).Error
	if err != nil {
		return nil, repositoryError("get", err)
	}
	return &entity, nil
}

// GetOne loads the first entity matching q and applies requested includes.
func (r *BaseRepository[T, ID, K]) GetOne(ctx context.Context, q query.Query[K]) (result *T, err error) {
	op := r.startOperation(ctx, "get_one")
	defer func() { r.finishOperation(ctx, "get_one", op, err) }()
	if q.Page == nil && q.Cursor == nil {
		page := query.DefaultPage()
		q.Page = &page
	}
	tx, skipIncludes, err := r.applyQuery(ctx, q)
	if err != nil {
		r.logError(ctx, "repository query error", "op", "get_one", "err", err)
		return nil, invalidQueryError(err)
	}
	var entity T
	err = tx.Limit(1).First(&entity).Error
	if err != nil {
		return nil, repositoryError("get", err)
	}
	if err := r.applyIncludeLoaders(ctx, []*T{&entity}, q.Includes, skipIncludes, q.IncludeDeleted); err != nil {
		return nil, err
	}
	return &entity, nil
}

// List loads entities matching q and applies requested includes.
func (r *BaseRepository[T, ID, K]) List(ctx context.Context, q query.Query[K]) (result []T, err error) {
	op := r.startOperation(ctx, "list")
	defer func() { r.finishOperation(ctx, "list", op, err) }()
	if q.Page == nil && q.Cursor == nil {
		page := query.DefaultPage()
		q.Page = &page
	}
	tx, skipIncludes, err := r.applyQuery(ctx, q)
	if err != nil {
		r.logError(ctx, "repository query error", "op", "list", "err", err)
		return nil, invalidQueryError(err)
	}
	var entities []T
	if err := tx.Find(&entities).Error; err != nil {
		return nil, repositoryError("list", err)
	}
	ptrs := make([]*T, 0, len(entities))
	for i := range entities {
		ptrs = append(ptrs, &entities[i])
	}
	if err := r.applyIncludeLoaders(ctx, ptrs, q.Includes, skipIncludes, q.IncludeDeleted); err != nil {
		return nil, err
	}
	op.resultCount(len(entities))
	return entities, nil
}

// Count returns the number of root rows matching q.
//
// Pagination, sorting, selected fields, and include loaders are stripped from
// the count query. Relation filters are still honored through the repository's
// join/subquery rules.
func (r *BaseRepository[T, ID, K]) Count(ctx context.Context, q query.Query[K]) (result int64, err error) {
	op := r.startOperation(ctx, "count")
	defer func() { r.finishOperation(ctx, "count", op, err) }()
	tx, err := r.applyCountQuery(ctx, q)
	if err != nil {
		r.logError(ctx, "repository query error", "op", "count", "err", err)
		return 0, invalidQueryError(err)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return 0, repositoryError("count", err)
	}
	op.totalCount(total)
	return total, nil
}

func invalidQueryError(err error) error {
	var limitErr query.LimitError
	if errors.As(err, &limitErr) {
		return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeQueryLimitExceeded, "query limit exceeded", err)
	}
	return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeQueryInvalid, "invalid query", err)
}

// Update persists the whole entity and requires the target row to exist.
func (r *BaseRepository[T, ID, K]) Update(ctx context.Context, entity *T) (err error) {
	op := r.startOperation(ctx, "update")
	defer func() { r.finishOperation(ctx, "update", op, err) }()
	if err := r.applyTenantOnWrite(ctx, entity); err != nil {
		return err
	}
	tx, err := r.updateTx(ctx, entity)
	if err != nil {
		return err
	}
	if tx.Error != nil {
		return repositoryError("update", tx.Error)
	}
	op.rowsAffected(tx.RowsAffected)
	if tx.RowsAffected == 0 {
		return r.missingWriteError(ctx, entity)
	}
	return nil
}

// Patch persists only the validated field list and requires the target row to
// exist.
func (r *BaseRepository[T, ID, K]) Patch(ctx context.Context, entity *T, fields []K) (err error) {
	op := r.startOperation(ctx, "patch")
	defer func() { r.finishOperation(ctx, "patch", op, err) }()
	if len(fields) == 0 {
		return baseerrors.New(baseerrors.KindValidation, "patch_fields is required", nil)
	}
	if err := r.applyTenantOnWrite(ctx, entity); err != nil {
		return err
	}
	cols := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		col := r.fields.Column(field)
		if col == "" {
			return baseerrors.New(baseerrors.KindValidation, "patch_fields contains invalid field", nil)
		}
		if _, ok := seen[col]; ok {
			continue
		}
		if r.isProtectedPatchColumn(col) {
			return baseerrors.New(baseerrors.KindValidation, "patch_fields contains protected field", nil)
		}
		seen[col] = struct{}{}
		cols = append(cols, col)
	}
	tx, err := r.patchTx(ctx, entity, cols)
	if err != nil {
		return err
	}
	if tx.Error != nil {
		return repositoryError("patch", tx.Error)
	}
	op.rowsAffected(tx.RowsAffected)
	if tx.RowsAffected == 0 {
		return r.missingWriteError(ctx, entity)
	}
	return nil
}

// Delete removes one entity by primary key under tenant scope.
func (r *BaseRepository[T, ID, K]) Delete(ctx context.Context, id ID) (err error) {
	op := r.startOperation(ctx, "delete")
	defer func() { r.finishOperation(ctx, "delete", op, err) }()
	tx, err := r.applyTenantFilter(ctx, r.scopedDB(ctx))
	if err != nil {
		return err
	}
	var entity T
	tx = tx.Delete(&entity, r.idColumn+" = ?", id)
	if tx.Error != nil {
		return repositoryError("delete", tx.Error)
	}
	op.rowsAffected(tx.RowsAffected)
	if tx.RowsAffected == 0 {
		return baseerrors.NewWithCode(baseerrors.KindNotFound, baseerrors.CodeRepositoryNotFound, "not found", gorm.ErrRecordNotFound)
	}
	return nil
}

// Archive marks one entity as soft-deleted when soft-delete metadata is
// enabled for the repository.
func (r *BaseRepository[T, ID, K]) Archive(ctx context.Context, id ID) (err error) {
	op := r.startOperation(ctx, "archive")
	defer func() { r.finishOperation(ctx, "archive", op, err) }()
	tx, err := r.archiveTx(ctx, id)
	if err != nil {
		return err
	}
	if tx.Error != nil {
		return repositoryError("archive", tx.Error)
	}
	op.rowsAffected(tx.RowsAffected)
	if tx.RowsAffected == 0 {
		return baseerrors.NewWithCode(baseerrors.KindNotFound, baseerrors.CodeRepositoryNotFound, "not found", gorm.ErrRecordNotFound)
	}
	return nil
}

// Restore clears the soft-delete marker for one entity when soft-delete
// metadata is enabled for the repository.
func (r *BaseRepository[T, ID, K]) Restore(ctx context.Context, id ID) (err error) {
	op := r.startOperation(ctx, "restore")
	defer func() { r.finishOperation(ctx, "restore", op, err) }()
	tx, err := r.restoreTx(ctx, id)
	if err != nil {
		return err
	}
	if tx.Error != nil {
		return repositoryError("restore", tx.Error)
	}
	op.rowsAffected(tx.RowsAffected)
	if tx.RowsAffected == 0 {
		return baseerrors.NewWithCode(baseerrors.KindNotFound, baseerrors.CodeRepositoryNotFound, "not found", gorm.ErrRecordNotFound)
	}
	return nil
}

// JoinRule describes when and how to join related tables.
type JoinRule[K comparable] struct {
	Name           string
	JoinSQL        string
	DistinctOn     string
	FilterSubquery *FilterSubqueryRule
	JoinOnInclude  bool
	JoinOnSelect   bool
	UsesField      func(K) bool
	SelectColumn   func(field string) string
	SelectAll      func() []string
	SelectInMain   bool
}

// JoinRuleAny is the untyped relation-join form used by nested include loaders.
type JoinRuleAny struct {
	Name           string
	JoinSQL        string
	DistinctOn     string
	FilterSubquery *FilterSubqueryRule
	JoinOnInclude  bool
	JoinOnSelect   bool
	SelectColumn   func(field string) string
	SelectAll      func() []string
	SelectInMain   bool
}

// FilterSubqueryRule describes the subquery used for collection relation
// filters, avoiding count inflation from direct joins.
type FilterSubqueryRule struct {
	ParentColumn    string
	ChildTable      string
	ChildFKColumn   string
	StaticFilterSQL string
}

// IncludeLoader attaches related data using follow-up queries.
type IncludeLoader[T any] func(ctx context.Context, db *gorm.DB, entities []*T, include query.Include) error

func (r *BaseRepository[T, ID, K]) applyQuery(ctx context.Context, q query.Query[K]) (*gorm.DB, map[string]struct{}, error) {
	if err := query.ValidateLimits(q, r.limits); err != nil {
		return nil, nil, err
	}
	tx, err := r.applyTenantFilter(ctx, r.scopedDB(ctx))
	if err != nil {
		return nil, nil, err
	}
	tx, err = r.applySoftDeleteFilter(tx, q.IncludeDeleted)
	if err != nil {
		return nil, nil, err
	}
	plan := r.queryPlan(q, false)
	if plan.ApplyJoins {
		tx = r.applyJoins(tx, plan.Query, plan.ProjectionMode)
	}
	if plan.Projection.Enabled {
		if len(plan.Projection.Columns) > 0 {
			tx = tx.Select(plan.Projection.Columns)
		}
	}
	tx, err = query.ApplyWithPredicate(tx, r.model, plan.Query, r.fields, r.includes, r.filterPredicate)
	if err != nil {
		return nil, nil, err
	}
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	return tx, plan.SkipIncludes, nil
}

func (r *BaseRepository[T, ID, K]) applyCountQuery(ctx context.Context, q query.Query[K]) (*gorm.DB, error) {
	if err := query.ValidateLimits(q, r.limits); err != nil {
		return nil, err
	}
	tx, err := r.applyTenantFilter(ctx, r.scopedDB(ctx))
	if err != nil {
		return nil, err
	}
	tx, err = r.applySoftDeleteFilter(tx, q.IncludeDeleted)
	if err != nil {
		return nil, err
	}
	plan := r.queryPlan(q, true)
	if plan.ApplyJoins {
		tx = r.applyJoins(tx, plan.Query, false)
	}
	tx, err = query.ApplyWithPredicate(tx, r.model, plan.Query, r.fields, r.includes, r.filterPredicate)
	if err != nil {
		return nil, err
	}
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	return tx, nil
}

func (r *BaseRepository[T, ID, K]) queryPlan(q query.Query[K], countMode bool) QueryPlan[K] {
	return buildQueryPlan(q, r.table, r.idColumn, r.fields, r.joins, r.defaultSort, countMode)
}

func (r *BaseRepository[T, ID, K]) logError(ctx context.Context, message string, keyvals ...any) {
	logger := r.logger
	if logger == nil {
		logger = normalizeLogger(nil)
	}
	fields := map[string]any{
		"model": fmt.Sprintf("%T", r.model),
	}
	for i := 0; i+1 < len(keyvals); i += 2 {
		key, ok := keyvals[i].(string)
		if !ok || key == "" {
			continue
		}
		fields[key] = keyvals[i+1]
	}
	logger.Error(ctx, message, fields)
}

func (r *BaseRepository[T, ID, K]) applyTenantOnWrite(ctx context.Context, entity *T) error {
	if !r.tenant.Enabled {
		return nil
	}
	// Optional tenant-context aggregates are control-plane records whose nil
	// tenant is meaningful (for example an App authorization code). Their
	// governed command sets an exact tenant when required. A routing tenant in
	// context must never turn an explicitly global/App record into a tenant
	// record.
	if !r.tenant.Required {
		return nil
	}
	tenantID, ok := ScopeTenantID(ctx)
	if !ok {
		return baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil)
	}
	if setter, ok := any(entity).(TenantSetter); ok {
		setter.SetTenantID(tenantID)
		return nil
	}
	return baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil)
}

func (r *BaseRepository[T, ID, K]) applyTenantFilter(ctx context.Context, tx *gorm.DB) (*gorm.DB, error) {
	if !r.tenant.Enabled {
		return tx, nil
	}
	tenantID, ok := ScopeTenantID(ctx)
	if !ok {
		if r.tenant.Required {
			return nil, baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil)
		}
		return tx, nil
	}
	column := r.tenant.Column
	if !strings.Contains(column, ".") && r.table != "" {
		column = r.table + "." + column
	}
	if r.tenant.AllowGlobal {
		tx = tx.Where("("+column+" = ? OR "+column+" IS NULL)", tenantID)
	} else {
		tx = tx.Where(column+" = ?", tenantID)
	}
	return r.applyAccessFilter(ctx, tx)
}

func (r *BaseRepository[T, ID, K]) applySoftDeleteFilter(tx *gorm.DB, includeDeleted bool) (*gorm.DB, error) {
	if !r.softDelete.Enabled || includeDeleted {
		return tx, nil
	}
	column := r.softDelete.Column
	if column == "" {
		column = DefaultSoftDeleteColumn
	}
	switch r.softDelete.Mode {
	case SoftDeleteBool:
		return tx.Where(column+" = ?", false), nil
	default:
		return tx.Where(column + " IS NULL"), nil
	}
}

func (r *BaseRepository[T, ID, K]) entityID(ctx context.Context, entity *T) (any, bool, error) {
	stmt := &gorm.Statement{DB: r.db}
	if err := stmt.Parse(entity); err != nil {
		return nil, false, baseerrors.New(baseerrors.KindInternal, "id lookup failed", err)
	}
	if stmt.Schema == nil {
		return nil, false, nil
	}
	field := stmt.Schema.LookUpField(r.idColumn)
	if field == nil {
		field = stmt.Schema.PrioritizedPrimaryField
	}
	if field == nil {
		return nil, false, nil
	}
	value, zero := field.ValueOf(ctx, reflect.ValueOf(entity))
	if zero {
		return nil, false, nil
	}
	return value, true, nil
}

func (r *BaseRepository[T, ID, K]) updateTx(ctx context.Context, entity *T) (*gorm.DB, error) {
	id, ok, err := r.entityID(ctx, entity)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, baseerrors.New(baseerrors.KindValidation, "id is required", nil)
	}
	model := r.freshModel()
	if model == nil {
		model = r.model
	}
	tx := r.scopedDB(ctx).Model(model).Where(r.idColumn+" = ?", id)
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	tx, err = r.applyTenantFilter(ctx, tx)
	if err != nil {
		return nil, err
	}
	tx = r.applyOptimisticLock(ctx, tx, entity)
	tx = tx.Select("*").Omit(r.protectedWriteColumnList()...).Updates(entity)
	return tx, nil
}

func (r *BaseRepository[T, ID, K]) patchTx(ctx context.Context, entity *T, cols []string) (*gorm.DB, error) {
	id, ok, err := r.entityID(ctx, entity)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, baseerrors.New(baseerrors.KindValidation, "id is required", nil)
	}
	model := r.freshModel()
	if model == nil {
		model = r.model
	}
	tx := r.scopedDB(ctx).Model(model).Where(r.idColumn+" = ?", id)
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	tx, err = r.applyTenantFilter(ctx, tx)
	if err != nil {
		return nil, err
	}
	tx = r.applyOptimisticLock(ctx, tx, entity)
	tx = tx.Select(cols).Updates(entity)
	return tx, nil
}

func (r *BaseRepository[T, ID, K]) archiveTx(ctx context.Context, id ID) (*gorm.DB, error) {
	if !r.softDelete.Enabled {
		return nil, baseerrors.New(baseerrors.KindValidation, "archive is not supported", nil)
	}
	model := r.freshModel()
	if model == nil {
		model = r.model
	}
	tx := r.scopedDB(ctx).Model(model).Where(r.idColumn+" = ?", id)
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	var err error
	tx, err = r.applyTenantFilter(ctx, tx)
	if err != nil {
		return nil, err
	}
	switch r.softDelete.Mode {
	case SoftDeleteBool:
		tx = tx.Update(r.softDelete.Column, true)
	default:
		tx = tx.Update(r.softDelete.Column, time.Now().UTC())
	}
	return tx, nil
}

func (r *BaseRepository[T, ID, K]) restoreTx(ctx context.Context, id ID) (*gorm.DB, error) {
	if !r.softDelete.Enabled {
		return nil, baseerrors.New(baseerrors.KindValidation, "restore is not supported", nil)
	}
	model := r.freshModel()
	if model == nil {
		model = r.model
	}
	tx := r.scopedDB(ctx).Unscoped().Model(model).Where(r.idColumn+" = ?", id)
	if r.table != "" {
		tx = tx.Table(r.table)
	}
	var err error
	tx, err = r.applyTenantFilter(ctx, tx)
	if err != nil {
		return nil, err
	}
	switch r.softDelete.Mode {
	case SoftDeleteBool:
		tx = tx.Update(r.softDelete.Column, false)
	default:
		tx = tx.Updates(map[string]any{r.softDelete.Column: nil})
	}
	return tx, nil
}

func (r *BaseRepository[T, ID, K]) isProtectedWriteColumn(column string) bool {
	_, ok := r.protectedWrite[unqualifyColumn(column)]
	return ok
}

func (r *BaseRepository[T, ID, K]) isProtectedPatchColumn(column string) bool {
	_, ok := r.protectedPatch[unqualifyColumn(column)]
	return ok
}

func (r *BaseRepository[T, ID, K]) protectedWriteColumnList() []string {
	cols := make([]string, 0, len(r.protectedWrite))
	for col := range r.protectedWrite {
		cols = append(cols, col)
	}
	return cols
}

func (r *BaseRepository[T, ID, K]) applyOptimisticLock(ctx context.Context, tx *gorm.DB, entity *T) *gorm.DB {
	if !r.optimisticLock.Enabled {
		return tx
	}
	value, ok := optimisticLockFromContext(ctx)
	if !ok {
		if locker, implements := any(entity).(OptimisticLocker); implements {
			value, ok = locker.OptimisticLockValue()
		}
	}
	if !ok {
		return tx
	}
	return tx.Where(r.optimisticLock.Column+" = ?", value)
}

func (r *BaseRepository[T, ID, K]) hasOptimisticLockValue(ctx context.Context, entity *T) bool {
	if !r.optimisticLock.Enabled {
		return false
	}
	if _, ok := optimisticLockFromContext(ctx); ok {
		return true
	}
	if locker, implements := any(entity).(OptimisticLocker); implements {
		_, ok := locker.OptimisticLockValue()
		return ok
	}
	return false
}

func (r *BaseRepository[T, ID, K]) missingWriteError(ctx context.Context, entity *T) error {
	if r.hasOptimisticLockValue(ctx, entity) {
		return baseerrors.NewWithCode(baseerrors.KindConflict, baseerrors.CodeRepositoryConflict, "resource conflict", nil)
	}
	return baseerrors.NewWithCode(baseerrors.KindNotFound, baseerrors.CodeRepositoryNotFound, "not found", gorm.ErrRecordNotFound)
}

func normalizeTenant(cfg TenantConfig) TenantConfig {
	if !cfg.Enabled {
		return cfg
	}
	if cfg.Column == "" {
		cfg.Column = DefaultTenantColumn
	}
	return cfg
}

func normalizeSoftDelete(cfg SoftDeleteConfig) SoftDeleteConfig {
	if !cfg.Enabled {
		return cfg
	}
	if cfg.Column == "" {
		cfg.Column = DefaultSoftDeleteColumn
	}
	if cfg.Mode == "" {
		cfg.Mode = SoftDeleteTimestamp
	}
	if cfg.IncludeParam == "" {
		cfg.IncludeParam = DefaultIncludeDeletedParam
	}
	return cfg
}

func normalizeOptimisticLock(cfg OptimisticLockConfig) OptimisticLockConfig {
	if !cfg.Enabled {
		return cfg
	}
	if cfg.Column == "" {
		cfg.Column = "updated_at"
	}
	return cfg
}

func (r *BaseRepository[T, ID, K]) applyJoins(tx *gorm.DB, q query.Query[K], selectProjection bool) *gorm.DB {
	for _, rule := range r.joins {
		if !r.needsJoin(rule, q) {
			continue
		}
		tx = tx.Joins(rule.JoinSQL)
		if rule.DistinctOn != "" {
			if selectProjection {
				tx = tx.Distinct(rule.DistinctOn)
			} else {
				if r.table != "" {
					tx = tx.Select("\"" + r.table + "\".*")
				}
				tx = tx.Distinct()
			}
		}
	}
	return tx
}

func (r *BaseRepository[T, ID, K]) needsJoin(rule JoinRule[K], q query.Query[K]) bool {
	if rule.UsesField != nil {
		if hasField(q.Filter, func(f K) bool {
			return rule.UsesField(f) && !r.canUseFilterSubquery(rule, f)
		}) {
			return true
		}
		for _, s := range q.Sort {
			if rule.UsesField(s.Field) {
				return true
			}
		}
		if rule.JoinOnSelect {
			for _, f := range q.Select {
				if rule.UsesField(f) {
					return true
				}
			}
		}
	}
	if rule.Name != "" {
		for _, inc := range q.Includes {
			if inc.Name == rule.Name {
				if len(inc.Fields) > 0 {
					if rule.JoinOnSelect {
						return true
					}
				} else if rule.JoinOnInclude {
					return true
				}
			}
		}
	}
	return false
}

func (r *BaseRepository[T, ID, K]) filterPredicate(field K, op query.Op, value any) (string, []any, bool, error) {
	for _, rule := range r.joins {
		if rule.UsesField == nil || !rule.UsesField(field) {
			continue
		}
		if !r.canUseFilterSubquery(rule, field) {
			continue
		}
		subfield := directRelationSubfield(fmt.Sprint(field), rule.Name)
		childPredicate, args, err := query.BuildColumnPredicate(Ident(subfield), op, value)
		if err != nil {
			return "", nil, true, err
		}
		sub := rule.FilterSubquery
		where := childPredicate
		if strings.TrimSpace(sub.StaticFilterSQL) != "" {
			where = "(" + sub.StaticFilterSQL + ") AND (" + where + ")"
		}
		sql := sub.ParentColumn + " IN (SELECT " + Ident(sub.ChildFKColumn) + " FROM " + sub.ChildTable + " WHERE " + where + ")"
		return sql, args, true, nil
	}
	return "", nil, false, nil
}

func (r *BaseRepository[T, ID, K]) canUseFilterSubquery(rule JoinRule[K], field K) bool {
	if rule.FilterSubquery == nil {
		return false
	}
	if rule.Name == "" || rule.FilterSubquery.ParentColumn == "" || rule.FilterSubquery.ChildTable == "" || rule.FilterSubquery.ChildFKColumn == "" {
		return false
	}
	return directRelationSubfield(fmt.Sprint(field), rule.Name) != ""
}

func directRelationSubfield(raw, relation string) string {
	rel, sub, ok := query.SplitRelationField(raw)
	if !ok || rel != relation || strings.Contains(sub, ".") {
		return ""
	}
	return sub
}

func (r *BaseRepository[T, ID, K]) joinRule(name string) (JoinRule[K], bool) {
	for _, rule := range r.joins {
		if rule.Name == name {
			return rule, true
		}
	}
	return JoinRule[K]{}, false
}

func (r *BaseRepository[T, ID, K]) applyIncludeLoaders(ctx context.Context, entities []*T, includes []query.Include, skip map[string]struct{}, includeDeleted bool) error {
	// Join-based includes and deferred include loaders can both satisfy a
	// request. The skip set prevents a relation already selected by a join from
	// being loaded again, while markIncludeDeleted propagates root soft-delete
	// intent into nested collection loaders.
	if err := ApplyIncludeLoaders(ctx, r.db, entities, markIncludeDeleted(filterIncludes(includes, skip), includeDeleted), r.includeLoaders); err != nil {
		return repositoryError("include load", err)
	}
	return nil
}

func markIncludeDeleted(includes []query.Include, includeDeleted bool) []query.Include {
	if !includeDeleted || len(includes) == 0 {
		return includes
	}
	out := make([]query.Include, len(includes))
	for i, inc := range includes {
		inc.IncludeDeleted = true
		inc.Children = markIncludeDeleted(inc.Children, true)
		out[i] = inc
	}
	return out
}

func hasField[K comparable](expr query.Expr[K], match func(K) bool) bool {
	switch e := expr.(type) {
	case query.And[K]:
		for _, item := range e.Items {
			if hasField(item, match) {
				return true
			}
		}
	case query.Or[K]:
		for _, item := range e.Items {
			if hasField(item, match) {
				return true
			}
		}
	case query.Cond[K]:
		if match == nil {
			return false
		}
		return match(e.Field)
	case *query.And[K]:
		if e == nil {
			return false
		}
		for _, item := range e.Items {
			if hasField(item, match) {
				return true
			}
		}
	case *query.Or[K]:
		if e == nil {
			return false
		}
		for _, item := range e.Items {
			if hasField(item, match) {
				return true
			}
		}
	case *query.Cond[K]:
		if e == nil || match == nil {
			return false
		}
		return match(e.Field)
	}
	return false
}
