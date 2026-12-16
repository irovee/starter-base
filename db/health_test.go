package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func init() {
	sql.Register("base_db_health_test", healthDriver{})
}

func TestSQLHealthCheckPingsDatabase(t *testing.T) {
	db, err := sql.Open("base_db_health_test", "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := SQLHealthCheck(db)(context.Background()); err != nil {
		t.Fatalf("expected ping success, got %v", err)
	}
}

func TestGORMReadinessUsesNamedHealthCheck(t *testing.T) {
	sqlDB, err := sql.Open("base_db_health_test", "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm db: %v", err)
	}

	readiness := GORMReadiness("postgres", gormDB)
	if len(readiness) != 1 {
		t.Fatalf("readiness len = %d, want 1", len(readiness))
	}
	check, ok := readiness["postgres"]
	if !ok {
		t.Fatalf("expected postgres readiness check")
	}
	if err := check(context.Background()); err != nil {
		t.Fatalf("expected gorm readiness success, got %v", err)
	}
}

type healthDriver struct{}

func (healthDriver) Open(string) (driver.Conn, error) { return healthConn{}, nil }

type healthConn struct{}

func (healthConn) Prepare(string) (driver.Stmt, error) { return healthStmt{}, nil }
func (healthConn) Close() error                        { return nil }
func (healthConn) Begin() (driver.Tx, error)           { return healthTx{}, nil }
func (healthConn) Ping(context.Context) error          { return nil }

type healthStmt struct{}

func (healthStmt) Close() error                               { return nil }
func (healthStmt) NumInput() int                              { return -1 }
func (healthStmt) Exec([]driver.Value) (driver.Result, error) { return healthResult(0), nil }
func (healthStmt) Query([]driver.Value) (driver.Rows, error)  { return healthRows{}, nil }

type healthTx struct{}

func (healthTx) Commit() error   { return nil }
func (healthTx) Rollback() error { return nil }

type healthResult int64

func (r healthResult) LastInsertId() (int64, error) { return int64(r), nil }
func (r healthResult) RowsAffected() (int64, error) { return int64(r), nil }

type healthRows struct{}

func (healthRows) Columns() []string         { return nil }
func (healthRows) Close() error              { return nil }
func (healthRows) Next([]driver.Value) error { return io.EOF }
