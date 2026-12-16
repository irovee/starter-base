package db

import (
	"context"
	"database/sql"

	"github.com/irovee/starter-base/httpx"
	"gorm.io/gorm"
)

// SQLHealthCheck returns a readiness check for a database/sql connection.
//
// Side effects:
//   - Calls PingContext when a DB handle is present.
//   - Treats nil handles as no-op so optional dependencies can reuse the same
//     readiness wiring.
func SQLHealthCheck(db *sql.DB) func(context.Context) error {
	return func(ctx context.Context) error {
		if db == nil {
			return nil
		}
		return db.PingContext(ctx)
	}
}

// GORMHealthCheck returns a readiness check for a GORM database connection.
//
// Failure scenarios:
//   - Returns the GORM DB extraction error.
//   - Returns PingContext errors from the underlying database/sql handle.
func GORMHealthCheck(db *gorm.DB) func(context.Context) error {
	return func(ctx context.Context) error {
		if db == nil {
			return nil
		}
		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		return sqlDB.PingContext(ctx)
	}
}

// GORMReadiness returns a named readiness map for a GORM database connection.
//
// Architecture role:
//   - Keeps module bootstrap code from repeating the same readiness-map
//     literal and sql.DB extraction flow.
//   - Centralizes the DB-backed readiness shape inside base.
func GORMReadiness(name string, db *gorm.DB) map[string]httpx.HealthCheck {
	return map[string]httpx.HealthCheck{
		name: GORMHealthCheck(db),
	}
}
