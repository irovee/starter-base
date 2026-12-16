// Package dbtest provides database fixtures for integration tests.
//
// Testing role:
//   - Starts disposable PostgreSQL containers for repository and migration
//     tests.
//   - Keeps production code independent from Docker/testcontainers.
//
// Restrictions:
//   - Do not import this package from runtime code.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	defaultPostgresImage = "postgres:18-alpine"
	defaultDatabase      = "testdb"
	defaultUsername      = "test"
	defaultPassword      = "test"
)

var externalDatabaseSequence atomic.Uint64

// PostgresDB is a running disposable Postgres fixture.
type PostgresDB struct {
	DB        *gorm.DB
	DSN       string
	Container *tcpostgres.PostgresContainer
}

// PostgresOptions controls the test Postgres container and GORM connection.
type PostgresOptions struct {
	Image    string
	Database string
	Username string
	Password string
	Timeout  time.Duration
	Gorm     *gorm.Config
}

// PostgresOption mutates PostgresOptions for StartPostgres.
type PostgresOption func(*PostgresOptions)

// WithPostgresImage overrides the Postgres container image.
func WithPostgresImage(image string) PostgresOption {
	return func(o *PostgresOptions) {
		o.Image = image
	}
}

// WithDatabase overrides the database name created in the test container.
func WithDatabase(name string) PostgresOption {
	return func(o *PostgresOptions) {
		o.Database = name
	}
}

// WithCredentials overrides the database username and password.
func WithCredentials(username string, password string) PostgresOption {
	return func(o *PostgresOptions) {
		o.Username = username
		o.Password = password
	}
}

// WithTimeout overrides the startup timeout for the test container.
func WithTimeout(timeout time.Duration) PostgresOption {
	return func(o *PostgresOptions) {
		o.Timeout = timeout
	}
}

// WithGormConfig supplies a custom GORM config for the test connection.
func WithGormConfig(cfg *gorm.Config) PostgresOption {
	return func(o *PostgresOptions) {
		o.Gorm = cfg
	}
}

// StartPostgres starts a disposable Postgres container and registers cleanup on
// the testing handle.
func StartPostgres(tb testing.TB, opts ...PostgresOption) *PostgresDB {
	tb.Helper()

	cfg := PostgresOptions{
		Image:    defaultPostgresImage,
		Database: defaultDatabase,
		Username: defaultUsername,
		Password: defaultPassword,
		Timeout:  2 * time.Minute,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	tb.Cleanup(cancel)

	var (
		container *tcpostgres.PostgresContainer
		dsn       string
	)
	adminDSN := strings.TrimSpace(os.Getenv("DBTEST_POSTGRES_ADMIN_DSN"))
	if adminDSN != "" {
		if err := validateExternalAdminDSN(adminDSN); err != nil {
			tb.Fatalf("unsafe DBTEST_POSTGRES_ADMIN_DSN: %v", err)
		}
		var cleanup func()
		var err error
		dsn, cleanup, err = startExternalPostgres(ctx, adminDSN, cfg.Database)
		if err != nil {
			tb.Fatalf("start external postgres fixture: %v", err)
		}
		tb.Cleanup(cleanup)
	} else {
		var err error
		container, err = runPostgresContainer(ctx, cfg)
		if err != nil {
			if dockerUnavailable(err) {
				if containersRequired() {
					tb.Fatalf("Docker is required for this integration test: %v", err)
				}
				tb.Skipf("Docker is unavailable for Postgres integration test: %v", err)
			}
			tb.Fatalf("start postgres container: %v", err)
		}
		dsn, err = postgresConnectionString(ctx, container)
		if err != nil {
			tb.Fatalf("postgres connection string: %v", err)
		}
	}

	pg := &PostgresDB{Container: container}
	tb.Cleanup(pg.Close)

	if err := waitForPostgres(ctx, dsn); err != nil {
		tb.Fatalf("postgres not ready: %v", err)
	}
	if err := requirePostgresMajor(ctx, dsn, 18); err != nil {
		tb.Fatalf("postgres version contract: %v", err)
	}
	gormCfg := cfg.Gorm
	if gormCfg == nil {
		gormCfg = &gorm.Config{}
	}
	db, err := gorm.Open(postgres.Open(dsn), gormCfg)
	if err != nil {
		tb.Fatalf("open gorm postgres: %v", err)
	}

	pg.DB = db
	pg.DSN = dsn
	return pg
}

func validateExternalAdminDSN(rawDSN string) error {
	parsed, err := url.Parse(rawDSN)
	if err != nil {
		return fmt.Errorf("parse PostgreSQL URL: %w", err)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return fmt.Errorf("scheme %q is not PostgreSQL", parsed.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return fmt.Errorf("host is required")
	}
	if host == "neon.tech" || strings.HasSuffix(host, ".neon.tech") {
		return fmt.Errorf("Neon endpoints are forbidden for disposable database fixtures")
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return nil
	}
	allowed, parseErr := strconv.ParseBool(strings.TrimSpace(os.Getenv("DBTEST_ALLOW_REMOTE_ADMIN")))
	if parseErr == nil && allowed {
		return nil
	}
	return fmt.Errorf("remote host %q requires DBTEST_ALLOW_REMOTE_ADMIN=true", host)
}

func postgresConnectionString(ctx context.Context, container *tcpostgres.PostgresContainer) (string, error) {
	var lastErr error
	for {
		dsn, err := container.ConnectionString(ctx, "sslmode=disable")
		if err == nil {
			return dsn, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("resolve mapped postgres port: %w (last error: %v)", ctx.Err(), lastErr)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func startExternalPostgres(ctx context.Context, adminDSN, requestedName string) (string, func(), error) {
	admin, err := sql.Open("pgx", adminDSN)
	if err != nil {
		return "", nil, err
	}
	defer admin.Close()
	name := externalDatabaseName(requestedName)
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		return "", nil, err
	}
	dsn, err := replaceDatabaseName(adminDSN, name)
	if err != nil {
		_, _ = admin.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`)
		return "", nil, err
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		connection, openErr := sql.Open("pgx", adminDSN)
		if openErr != nil {
			return
		}
		defer connection.Close()
		_, _ = connection.ExecContext(cleanupCtx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`)
	}
	return dsn, cleanup, nil
}

func externalDatabaseName(requested string) string {
	requested = strings.Map(func(value rune) rune {
		if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' || value == '_' {
			return value
		}
		return '_'
	}, requested)
	name := fmt.Sprintf("dbtest_%s_%d_%d", requested, os.Getpid(), externalDatabaseSequence.Add(1))
	if len(name) > 63 {
		name = name[:63]
	}
	return name
}

func replaceDatabaseName(rawDSN, database string) (string, error) {
	parsed, err := url.Parse(rawDSN)
	if err != nil {
		return "", err
	}
	parsed.Path = "/" + database
	return parsed.String(), nil
}

func containersRequired() bool {
	value, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("TESTCONTAINERS_REQUIRED")))
	return err == nil && value
}

func requirePostgresMajor(ctx context.Context, dsn string, major int) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var version int
	if err := db.QueryRowContext(ctx, `SHOW server_version_num`).Scan(&version); err != nil {
		return err
	}
	if actual := version / 10000; actual != major {
		return fmt.Errorf("server major is %d, want %d", actual, major)
	}
	return nil
}

func runPostgresContainer(ctx context.Context, cfg PostgresOptions) (container *tcpostgres.PostgresContainer, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("start postgres container: %v", recovered)
		}
	}()
	return tcpostgres.RunContainer(
		ctx,
		testcontainers.WithImage(cfg.Image),
		tcpostgres.WithDatabase(cfg.Database),
		tcpostgres.WithUsername(cfg.Username),
		tcpostgres.WithPassword(cfg.Password),
	)
}

func dockerUnavailable(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "cannot connect to the docker daemon") ||
		strings.Contains(message, "docker daemon") ||
		strings.Contains(message, "docker host") ||
		strings.Contains(message, "permission denied while trying to connect to the docker api") ||
		strings.Contains(message, "rootless docker not found")
}

// Close terminates the container and closes the GORM connection.
func (p *PostgresDB) Close() {
	if p == nil {
		return
	}
	if p.DB != nil {
		sqlDB, err := p.DB.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	}
	if p.Container != nil {
		_ = p.Container.Terminate(context.Background())
	}
}

// AutoMigrate runs GORM AutoMigrate and fails the test on error.
func (p *PostgresDB) AutoMigrate(tb testing.TB, models ...any) {
	tb.Helper()
	if p == nil || p.DB == nil {
		tb.Fatalf("postgres test db is nil")
	}
	if err := p.DB.AutoMigrate(models...); err != nil {
		tb.Fatalf("auto migrate postgres schema: %v", err)
	}
}

// ExecSQL executes raw SQL and fails the test on error.
func (p *PostgresDB) ExecSQL(tb testing.TB, query string, args ...any) {
	tb.Helper()
	if p == nil || p.DB == nil {
		tb.Fatalf("postgres test db is nil")
	}
	if err := p.DB.Exec(query, args...).Error; err != nil {
		tb.Fatalf("exec postgres sql: %v", err)
	}
}

func waitForPostgres(ctx context.Context, dsn string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := db.PingContext(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
