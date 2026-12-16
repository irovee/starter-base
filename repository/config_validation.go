package repository

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

var sqlIdentRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validateBaseRepositoryConfig[T any, ID comparable, K comparable](cfg BaseRepositoryConfig[T, ID, K]) error {
	if err := validateRepositoryConfigContract(cfg); err != nil {
		return err
	}
	if cfg.DB == nil {
		return fmt.Errorf("repository db is required")
	}
	schemaColumns, err := modelSchemaColumns(cfg.DB, cfg.Model)
	if err != nil {
		return err
	}
	if err := validateModelColumn(schemaColumns, "repository id column", cfg.IDColumn); err != nil {
		return err
	}
	for i, sort := range cfg.DefaultSort {
		column := strings.TrimSpace(cfg.Fields.Column(sort.Field))
		if err := validateModelColumn(schemaColumns, fmt.Sprintf("repository default sort %d", i), column); err != nil {
			return err
		}
	}
	if cfg.Tenant.Enabled {
		if err := validateModelColumn(schemaColumns, "repository tenant column", cfg.Tenant.Column); err != nil {
			return err
		}
	}
	if cfg.SoftDelete.Enabled {
		if err := validateModelColumn(schemaColumns, "repository soft delete column", cfg.SoftDelete.Column); err != nil {
			return err
		}
	}
	if cfg.OptimisticLock.Enabled {
		lockColumn := cfg.OptimisticLock.Column
		if strings.TrimSpace(lockColumn) == "" {
			lockColumn = "updated_at"
		}
		if err := validateModelColumn(schemaColumns, "repository optimistic lock column", lockColumn); err != nil {
			return err
		}
	}
	if cfg.Access.Enabled {
		if cfg.Access.IDColumn != "" {
			if err := validateModelColumn(schemaColumns, "repository access id column", cfg.Access.IDColumn); err != nil {
				return err
			}
		}
		if cfg.Access.TypeColumn != "" {
			if err := validateModelColumn(schemaColumns, "repository access type column", cfg.Access.TypeColumn); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRepositoryConfigContract[T any, ID comparable, K comparable](cfg BaseRepositoryConfig[T, ID, K]) error {
	if cfg.Model == nil {
		return fmt.Errorf("repository model is required")
	}
	modelType := reflect.TypeOf(cfg.Model)
	if modelType.Kind() != reflect.Ptr {
		return fmt.Errorf("repository model must be a pointer")
	}
	if strings.TrimSpace(cfg.Table) == "" {
		return fmt.Errorf("repository table is required")
	}
	if err := validateSQLIdentPath("repository table", cfg.Table); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.IDColumn) == "" {
		return fmt.Errorf("repository id column is required")
	}
	if err := validateSQLIdentPath("repository id column", cfg.IDColumn); err != nil {
		return err
	}
	if isNilFieldResolver(cfg.Fields) {
		return fmt.Errorf("repository field resolver is required")
	}
	if cfg.Access.Enabled {
		switch cfg.Access.Mode {
		case basemetadata.ScopeTenant:
		case basemetadata.ScopeFixed:
			if strings.TrimSpace(cfg.Access.ScopeType) == "" || strings.TrimSpace(cfg.Access.IDColumn) == "" {
				return fmt.Errorf("repository fixed access scope requires type and id column")
			}
		case basemetadata.ScopePolymorphic:
			if strings.TrimSpace(cfg.Access.TypeColumn) == "" || strings.TrimSpace(cfg.Access.IDColumn) == "" {
				return fmt.Errorf("repository polymorphic access scope requires type and id columns")
			}
		default:
			if strings.TrimSpace(cfg.Access.IDColumn) == "" {
				return fmt.Errorf("repository access scope requires an explicit resolver")
			}
		}
	}
	if len(cfg.DefaultSort) == 0 {
		return fmt.Errorf("repository default sort is required")
	}
	for i, sort := range cfg.DefaultSort {
		column := strings.TrimSpace(cfg.Fields.Column(sort.Field))
		if column == "" {
			return fmt.Errorf("repository default sort %d resolves to empty column", i)
		}
		if err := validateSQLIdentPath(fmt.Sprintf("repository default sort %d", i), column); err != nil {
			return err
		}
	}
	if cfg.Tenant.Enabled {
		if strings.TrimSpace(cfg.Tenant.Column) == "" {
			return fmt.Errorf("repository tenant column is required")
		}
		if err := validateSQLIdentPath("repository tenant column", cfg.Tenant.Column); err != nil {
			return err
		}
	}
	if cfg.SoftDelete.Enabled {
		if strings.TrimSpace(cfg.SoftDelete.Column) == "" {
			return fmt.Errorf("repository soft delete column is required")
		}
		if err := validateSQLIdentPath("repository soft delete column", cfg.SoftDelete.Column); err != nil {
			return err
		}
	}
	if cfg.OptimisticLock.Enabled {
		lockColumn := cfg.OptimisticLock.Column
		if strings.TrimSpace(lockColumn) == "" {
			lockColumn = "updated_at"
		}
		if err := validateSQLIdentPath("repository optimistic lock column", lockColumn); err != nil {
			return err
		}
	}
	if err := validateJoinRules(cfg.Joins); err != nil {
		return err
	}
	return nil
}

func validateJoinRules[K comparable](rules []JoinRule[K]) error {
	seen := map[string]struct{}{}
	for i, rule := range rules {
		name := strings.TrimSpace(rule.Name)
		if name == "" {
			return fmt.Errorf("repository relation %d name is required", i)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("repository relation %q is duplicated", name)
		}
		seen[name] = struct{}{}
		if rule.FilterSubquery != nil {
			if err := validateFilterSubquery(name, *rule.FilterSubquery); err != nil {
				return err
			}
		}
		if (rule.JoinOnInclude || rule.JoinOnSelect) && strings.TrimSpace(rule.JoinSQL) == "" {
			return fmt.Errorf("repository relation %q join SQL is required", name)
		}
	}
	return nil
}

func validateFilterSubquery(name string, rule FilterSubqueryRule) error {
	if strings.TrimSpace(rule.ParentColumn) == "" {
		return fmt.Errorf("repository relation %q filter subquery parent column is required", name)
	}
	if strings.TrimSpace(rule.ChildTable) == "" {
		return fmt.Errorf("repository relation %q filter subquery child table is required", name)
	}
	if strings.TrimSpace(rule.ChildFKColumn) == "" {
		return fmt.Errorf("repository relation %q filter subquery child foreign key column is required", name)
	}
	if err := validateSQLIdentPath("repository relation "+name+" filter subquery parent column", rule.ParentColumn); err != nil {
		return err
	}
	if err := validateSQLIdentPath("repository relation "+name+" filter subquery child table", rule.ChildTable); err != nil {
		return err
	}
	if err := validateSQLIdentPath("repository relation "+name+" filter subquery child foreign key column", rule.ChildFKColumn); err != nil {
		return err
	}
	return nil
}

func modelSchemaColumns(db *gorm.DB, model any) (map[string]struct{}, error) {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(model); err != nil {
		return nil, fmt.Errorf("repository model schema parse failed: %w", err)
	}
	if stmt.Schema == nil {
		return nil, fmt.Errorf("repository model schema is required")
	}
	columns := make(map[string]struct{}, len(stmt.Schema.Fields))
	for _, field := range stmt.Schema.Fields {
		if field.DBName == "" {
			continue
		}
		columns[field.DBName] = struct{}{}
	}
	return columns, nil
}

func validateModelColumn(columns map[string]struct{}, label string, column string) error {
	column = unqualifyColumn(column)
	if column == "*" || strings.Contains(column, "(") {
		return nil
	}
	if _, ok := columns[column]; !ok {
		return fmt.Errorf("%s %q is not present on repository model", label, column)
	}
	return nil
}

func isNilFieldResolver[K comparable](resolver query.FieldResolver[K]) bool {
	if resolver == nil {
		return true
	}
	value := reflect.ValueOf(resolver)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func validateSQLIdentPath(label string, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("%s is required", label)
	}
	for _, part := range strings.Split(value, ".") {
		part = strings.Trim(part, `"`)
		if !sqlIdentRE.MatchString(part) {
			return fmt.Errorf("%s contains invalid sql identifier %q", label, value)
		}
	}
	return nil
}

func unqualifyColumn(column string) string {
	column = strings.Trim(strings.TrimSpace(column), `"`)
	if idx := strings.LastIndex(column, "."); idx >= 0 {
		column = column[idx+1:]
	}
	return strings.Trim(column, `"`)
}

func protectedWriteColumns(tenant TenantConfig, softDelete SoftDeleteConfig, idColumn string) map[string]struct{} {
	columns := map[string]struct{}{
		unqualifyColumn(idColumn): {},
		"created_at":              {},
		"created_by":              {},
	}
	if tenant.Enabled {
		columns[unqualifyColumn(tenant.Column)] = struct{}{}
	}
	if softDelete.Enabled {
		columns[unqualifyColumn(softDelete.Column)] = struct{}{}
	}
	return columns
}

func protectedPatchColumns(tenant TenantConfig, softDelete SoftDeleteConfig, idColumn string) map[string]struct{} {
	columns := protectedWriteColumns(tenant, softDelete, idColumn)
	columns["updated_at"] = struct{}{}
	columns["updated_by"] = struct{}{}
	return columns
}
