package db

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	postgresmigrate "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	base "github.com/irovee/starter-base"
	"gorm.io/gorm"
)

// SchemaMode controls the database compatibility work performed before a
// standard Postgres runtime starts accepting traffic.
type SchemaMode string

const (
	SchemaModeValidate SchemaMode = "validate"
	SchemaModeMigrate  SchemaMode = "migrate"
	SchemaModeOff      SchemaMode = "off"
)

// SchemaModeForModule resolves MODULE_DB_SCHEMA_MODE before DB_SCHEMA_MODE.
// Strict validation is the default so schema drift fails during startup rather
// than surfacing as a resource-operation 500.
func SchemaModeForModule(moduleName string) (SchemaMode, error) {
	moduleKey := strings.NewReplacer("-", "_", ".", "_").Replace(strings.ToUpper(strings.TrimSpace(moduleName)))
	value := strings.TrimSpace(os.Getenv(moduleKey + "_DB_SCHEMA_MODE"))
	if value == "" {
		value = strings.TrimSpace(os.Getenv("DB_SCHEMA_MODE"))
	}
	if value == "" {
		return SchemaModeValidate, nil
	}
	mode := SchemaMode(strings.ToLower(value))
	switch mode {
	case SchemaModeValidate, SchemaModeMigrate, SchemaModeOff:
		return mode, nil
	default:
		return "", fmt.Errorf("invalid database schema mode %q for module %s: expected validate, migrate, or off", value, moduleName)
	}
}

// EnforceModuleSchema applies the configured startup schema policy using the
// migration stream embedded in the same module binary.
func EnforceModuleSchema(module base.Module, db *gorm.DB, dsn string) error {
	if module == nil || db == nil {
		return fmt.Errorf("database schema enforcement requires a module and database")
	}
	mode, err := SchemaModeForModule(module.Name())
	if err != nil {
		return err
	}
	if mode == SchemaModeOff {
		log.Printf("database schema check disabled module=%s database=%s", module.Name(), sanitizedDatabaseIdentity(dsn))
		return nil
	}

	started := time.Now()
	expected, err := expectedMigrationVersion(module.Migrations())
	if err != nil {
		return schemaError(module.Name(), dsn, "inspect embedded migrations", err)
	}
	if mode == SchemaModeMigrate && expected > 0 {
		if err := applyEmbeddedMigrations(module, db); err != nil {
			return schemaError(module.Name(), dsn, fmt.Sprintf("apply migrations through version %d", expected), err)
		}
	}
	if err := validateMigrationState(db, expected); err != nil {
		return schemaError(module.Name(), dsn, fmt.Sprintf("validate migration version expected=%d", expected), err)
	}
	if err := validateResourceSchema(module, db); err != nil {
		return schemaError(module.Name(), dsn, "validate resource schema", err)
	}
	log.Printf("database schema compatible module=%s database=%s mode=%s expected_version=%d duration=%s", module.Name(), sanitizedDatabaseIdentity(dsn), mode, expected, time.Since(started))
	return nil
}

func applyEmbeddedMigrations(module base.Module, db *gorm.DB) error {
	migrations := module.Migrations()
	if migrations == nil {
		return nil
	}
	source, err := iofs.New(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("open embedded migration source: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("extract sql database: %w", err)
	}
	driver, err := postgresmigrate.WithInstance(sqlDB, &postgresmigrate.Config{})
	if err != nil {
		return fmt.Errorf("open postgres migration driver: %w", err)
	}
	runner, err := migrate.NewWithInstance("iofs", source, module.Name(), driver)
	if err != nil {
		return fmt.Errorf("create migration runner: %w", err)
	}
	if err := runner.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func expectedMigrationVersion(migrations fs.FS) (uint, error) {
	if migrations == nil {
		return 0, nil
	}
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return 0, err
	}
	var max uint64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		prefix := strings.SplitN(filepath.Base(entry.Name()), "_", 2)[0]
		version, err := strconv.ParseUint(prefix, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid migration filename %s", entry.Name())
		}
		if version > max {
			max = version
		}
	}
	return uint(max), nil
}

func validateMigrationState(db *gorm.DB, expected uint) error {
	if expected == 0 {
		return nil
	}
	var exists bool
	if err := db.Raw("SELECT to_regclass('public.schema_migrations') IS NOT NULL").Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("schema_migrations is missing; current_version=0 expected_version=%d", expected)
	}
	var state struct {
		Version int64
		Dirty   bool
	}
	if err := db.Raw("SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&state).Error; err != nil {
		return err
	}
	if err := validateMigrationVersion(expected, state.Version, state.Dirty); err != nil {
		return err
	}
	if state.Version > int64(expected) {
		log.Printf("database migration version ahead of binary current_version=%d expected_version=%d", state.Version, expected)
	}
	return nil
}

func validateMigrationVersion(expected uint, current int64, dirty bool) error {
	if dirty {
		return fmt.Errorf("migration state is dirty at version %d", current)
	}
	if current < int64(expected) {
		return fmt.Errorf("database is behind: current_version=%d expected_version=%d", current, expected)
	}
	return nil
}

func validateResourceSchema(module base.Module, db *gorm.DB) error {
	requiredColumns := make(map[string]map[string]struct{})
	for _, resource := range module.Resources() {
		table := strings.TrimSpace(resource.TableName)
		if table == "" {
			continue
		}
		if requiredColumns[table] == nil {
			requiredColumns[table] = make(map[string]struct{})
		}
		for _, field := range resource.Fields {
			if column := strings.TrimSpace(field.DBColumn); column != "" {
				requiredColumns[table][column] = struct{}{}
			}
		}
	}
	if len(requiredColumns) == 0 {
		return nil
	}

	tables := make([]string, 0, len(requiredColumns))
	for table := range requiredColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)

	type columnRow struct {
		TableName  string `gorm:"column:table_name"`
		ColumnName string `gorm:"column:column_name"`
	}
	var rows []columnRow
	if err := db.Raw(`
		SELECT table_name, column_name
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name IN ?
	`, tables).Scan(&rows).Error; err != nil {
		return err
	}

	actualColumns := make(map[string]map[string]struct{}, len(tables))
	for _, row := range rows {
		if actualColumns[row.TableName] == nil {
			actualColumns[row.TableName] = make(map[string]struct{})
		}
		actualColumns[row.TableName][row.ColumnName] = struct{}{}
	}

	missing := missingResourceSchema(requiredColumns, actualColumns)
	if len(missing) > 0 {
		return fmt.Errorf("missing required schema elements: %s", strings.Join(missing, ", "))
	}
	return nil
}

func missingResourceSchema(requiredColumns, actualColumns map[string]map[string]struct{}) []string {
	tables := make([]string, 0, len(requiredColumns))
	for table := range requiredColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)

	missing := make([]string, 0)
	for _, table := range tables {
		actual, exists := actualColumns[table]
		if !exists {
			missing = append(missing, "table "+table)
			continue
		}
		columns := make([]string, 0, len(requiredColumns[table]))
		for column := range requiredColumns[table] {
			columns = append(columns, column)
		}
		sort.Strings(columns)
		for _, column := range columns {
			if _, exists := actual[column]; !exists {
				missing = append(missing, fmt.Sprintf("column %s.%s", table, column))
			}
		}
	}
	return missing
}

func schemaError(moduleName, dsn, operation string, err error) error {
	return fmt.Errorf("module %s database %s schema compatibility failed during %s: %w", moduleName, sanitizedDatabaseIdentity(dsn), operation, err)
}

func sanitizedDatabaseIdentity(dsn string) string {
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Host == "" {
		return "unknown"
	}
	database := strings.TrimPrefix(parsed.Path, "/")
	if database == "" {
		database = "unknown"
	}
	return parsed.Host + "/" + database
}
