package production

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/observability"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
)

func TestValidateReadinessAcceptsCompleteConfig(t *testing.T) {
	httpCfg := validHTTPProductionConfig()
	err := ValidateReadiness(Config{
		HTTP:      &httpCfg,
		Resources: []basemetadata.ResourceDefinition{validResourceDefinition()},
		Checks: []Check{{
			Name: "repository specs",
			Fn:   func() error { return nil },
		}},
	})
	if err != nil {
		t.Fatalf("validate readiness: %v", err)
	}
}

func TestValidateReadinessAggregatesViolations(t *testing.T) {
	httpCfg := validHTTPProductionConfig()
	httpCfg.Router.EnableSecurity = false
	err := ValidateReadiness(Config{
		HTTP:              &httpCfg,
		Resources:         []basemetadata.ResourceDefinition{{Name: "Broken"}},
		MigrationsDir:     t.TempDir() + "/missing",
		RequireMigrations: true,
		Checks: []Check{{
			Name: "generated drift",
			Fn:   func() error { return errors.New("stale generated files") },
		}},
	})
	if err == nil {
		t.Fatal("expected readiness error")
	}
	var readinessErr *ReadinessError
	if !errors.As(err, &readinessErr) {
		t.Fatalf("expected readiness error, got %T: %v", err, err)
	}
	for _, area := range []string{"http", "metadata", "migration", "check"} {
		if !hasViolationArea(readinessErr.Violations, area) {
			t.Fatalf("expected %s violation, got %+v", area, readinessErr.Violations)
		}
	}
}

func TestReadinessViolationsAllowsMissingOptionalMigrationsDir(t *testing.T) {
	violations := ReadinessViolations(Config{
		MigrationsDir: t.TempDir() + "/missing",
	})
	if len(violations) != 0 {
		t.Fatalf("expected missing optional migrations dir to pass, got %+v", violations)
	}
}

func TestValidateReadinessReportsMigrationMetadataViolations(t *testing.T) {
	dir := t.TempDir()
	writeReadinessMigration(t, dir, "000001_create_documents.up.sql", "CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY);")
	writeReadinessMigration(t, dir, "000001_create_documents.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS documents;")

	resource := validResourceDefinition()
	resource.Fields["title"] = basemetadata.FieldDefinition{
		Name:         "Title",
		JSONName:     "title",
		DBColumn:     "title",
		DataType:     basemetadata.STRING,
		Requestable:  true,
		Responseable: true,
		Creatable:    true,
		Updatable:    true,
		Patchable:    true,
		Selectable:   true,
	}

	err := ValidateReadiness(Config{
		Resources:         []basemetadata.ResourceDefinition{resource},
		MigrationsDir:     dir,
		RequireMigrations: true,
	})
	if err == nil {
		t.Fatal("expected migration metadata readiness error")
	}
	var readinessErr *ReadinessError
	if !errors.As(err, &readinessErr) || !hasViolationArea(readinessErr.Violations, "migration_metadata") {
		t.Fatalf("expected migration metadata readiness error, got %T: %v", err, err)
	}
}

func TestValidateReadinessRejectsNilCustomCheck(t *testing.T) {
	err := ValidateReadiness(Config{
		Checks: []Check{{Name: "repository specs"}},
	})
	if err == nil || !strings.Contains(err.Error(), "check function is required") {
		t.Fatalf("expected nil check error, got %v", err)
	}
}

func TestValidateReadinessRequiresRepositoryDBForRegisteredSpecs(t *testing.T) {
	err := ValidateReadiness(Config{
		RepositorySpecs: []repository.RegisteredSpec{
			repository.NewRegisteredSpec("documents", repository.Spec[readinessRepoModel, string, readinessRepoField]{
				Model:    &readinessRepoModel{},
				Table:    "documents",
				IDColumn: "id",
				Fields:   query.FieldResolverFunc[readinessRepoField](func(f readinessRepoField) string { return string(f) }),
			}),
		},
	})
	if err == nil {
		t.Fatal("expected repository db error")
	}
	var readinessErr *ReadinessError
	if !errors.As(err, &readinessErr) || !hasViolationArea(readinessErr.Violations, "repository") {
		t.Fatalf("expected repository readiness error, got %T: %v", err, err)
	}
}

func TestValidateReadinessRejectsNegativeQueryLimit(t *testing.T) {
	err := ValidateReadiness(Config{
		QueryLimits: query.Limits{MaxIncludeDepth: -1},
	})
	if err == nil {
		t.Fatal("expected query limit readiness error")
	}
	var readinessErr *ReadinessError
	if !errors.As(err, &readinessErr) || !hasViolationArea(readinessErr.Violations, "query") {
		t.Fatalf("expected query readiness error, got %T: %v", err, err)
	}
}

type readinessRepoModel struct {
	ID string `gorm:"column:id"`
}

type readinessRepoField string

func validHTTPProductionConfig() httpx.ProductionConfig {
	return httpx.ProductionConfig{
		HTTP: httpx.ServerConfig{
			Addr:            ":8080",
			ReadTimeout:     10 * time.Second,
			WriteTimeout:    10 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 10 * time.Second,
			MaxBodyBytes:    httpx.DefaultMaxJSONBodyBytes,
			MaxHeaderBytes:  http.DefaultMaxHeaderBytes,
		},
		Router: httpx.RouterConfig{
			EnableSecurity: true,
			AccessLogs:     true,
			Health:         true,
			Readiness: map[string]httpx.HealthCheck{
				"db": func(context.Context) error { return nil },
			},
			CORSOrigins: []string{"https://example.com"},
			RateLimiter: httpx.RateLimiterFunc(func(context.Context, *http.Request) (httpx.RateLimitDecision, error) {
				return httpx.RateLimitDecision{Allowed: true}, nil
			}),
			Observability: httpx.Observability{
				Logger:  observability.StdLogger(),
				Metrics: observability.NopMetrics(),
				Tracer:  observability.NopTracer(),
			},
		},
		Database: httpx.DatabaseProductionConfig{
			Required:        true,
			DSN:             "postgres://user:pass@db/app?sslmode=require",
			MaxOpenConns:    20,
			MaxIdleConns:    5,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Auth: httpx.AuthProductionConfig{
			Required:  true,
			Issuer:    "https://issuer.example.com",
			Audiences: []string{"api"},
			JWKSURL:   "https://issuer.example.com/.well-known/jwks.json",
		},
		RequireCORS:      true,
		RequireRateLimit: true,
		RequireTelemetry: true,
		RequireReadiness: true,
	}
}

func validResourceDefinition() basemetadata.ResourceDefinition {
	return basemetadata.ResourceDefinition{
		Name:       "Document",
		TableName:  "documents",
		PrimaryKey: "id",
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				Name:         "ID",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     basemetadata.STRING,
				Responseable: true,
				Selectable:   true,
			},
			"title": {
				Name:         "Title",
				JSONName:     "title",
				DBColumn:     "title",
				DataType:     basemetadata.STRING,
				Requestable:  true,
				Responseable: true,
				Creatable:    true,
				Updatable:    true,
				Patchable:    true,
				Selectable:   true,
			},
		},
		Relationships: map[string]basemetadata.RelationshipDefinition{},
		AllowedPaths:  map[string]basemetadata.PathDefinition{},
	}
}

func hasViolationArea(violations []Violation, area string) bool {
	for _, violation := range violations {
		if violation.Area == area {
			return true
		}
	}
	return false
}

func writeReadinessMigration(t *testing.T, dir string, name string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("write migration: %v", err)
	}
}
