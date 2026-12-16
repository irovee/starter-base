package db

import (
	"errors"
	"fmt"
	"log"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// OpenPostgres opens a PostgreSQL connection using the base GORM contract.
//
// Architecture role:
//   - Centralizes the shared GORM Postgres bootstrap that would otherwise be
//     duplicated across every module-local repository package.
//   - Keeps the module-facing NewDB wrappers thin so modules retain stable
//     entrypoints while the framework logic lives in base.
//
// Extension:
//   - Module repository packages may wrap this helper to provide module-specific
//     missing-DSN hints.
//   - Do not re-implement the GORM logger or driver wiring in modules when this
//     helper is sufficient.
func OpenPostgres(dsn string, debug bool, requiredHint string) (*gorm.DB, error) {
	if dsn == "" {
		if requiredHint == "" {
			requiredHint = "database DSN is required"
		}
		return nil, errors.New(requiredHint)
	}
	logLevel := logger.Warn
	if debug {
		logLevel = logger.Info
	}
	cfg := &gorm.Config{Logger: logger.New(log.Default(), logger.Config{
		LogLevel:             logLevel,
		ParameterizedQueries: true,
	})}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	return db, nil
}
