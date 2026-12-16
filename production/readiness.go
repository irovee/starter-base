package production

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

// Check is a service-supplied production readiness check. Use it to plug in
// repository constructor/spec validation, generated-code drift checks, broker
// connectivity checks, or any module-specific invariant that base cannot infer.
//
// Extension:
//   - Keep checks deterministic and bounded.
//   - Put product-specific dependency semantics in the product module.
type Check struct {
	Name string
	Fn   func() error
}

// Config describes the production contracts that base can validate before a
// service starts accepting traffic.
//
// ARCHITECTURE-CONTRACT:
// This config is opt-in. It is suitable for CI, release gates, and explicit
// bootstrap validation, but it is not wired into root startup by default because
// full validation can slow service startup.
type Config struct {
	HTTP              *httpx.ProductionConfig
	Resources         []basemetadata.ResourceDefinition
	QueryLimits       query.Limits
	MigrationsDir     string
	RequireMigrations bool
	RepositoryDB      *gorm.DB
	RepositorySpecs   []repository.RegisteredSpec
	Checks            []Check
}

// Violation describes one failed production readiness check.
type Violation struct {
	Area    string
	Name    string
	Message string
	Err     error
}

// Error returns a stable, compact violation description.
func (v Violation) Error() string {
	parts := make([]string, 0, 3)
	if strings.TrimSpace(v.Area) != "" {
		parts = append(parts, v.Area)
	}
	if strings.TrimSpace(v.Name) != "" {
		parts = append(parts, v.Name)
	}
	if strings.TrimSpace(v.Message) != "" {
		parts = append(parts, v.Message)
	}
	if len(parts) == 0 && v.Err != nil {
		return v.Err.Error()
	}
	return strings.Join(parts, ": ")
}

// ReadinessError aggregates production readiness violations so startup logs can
// show all failing contracts at once.
type ReadinessError struct {
	Violations []Violation
}

// Error summarizes the first violation while preserving the complete list on
// the concrete error value.
func (e *ReadinessError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return "production readiness validation failed"
	}
	return fmt.Sprintf("production readiness validation failed: %d violation(s): %s", len(e.Violations), e.Violations[0].Error())
}

// Unwrap returns the first underlying violation error for errors.Is/As callers.
func (e *ReadinessError) Unwrap() error {
	if e == nil || len(e.Violations) == 0 {
		return nil
	}
	return e.Violations[0].Err
}

// ValidateReadiness validates all configured production contracts.
//
// Failure scenarios:
//   - Invalid HTTP production config.
//   - Invalid metadata or tenant isolation contract.
//   - Unsafe or missing migrations when required.
//   - Invalid repository specs.
//   - Service-supplied custom check failures.
func ValidateReadiness(cfg Config) error {
	violations := ReadinessViolations(cfg)
	if len(violations) == 0 {
		return nil
	}
	return &ReadinessError{Violations: violations}
}

// MustValidateReadiness panics when ValidateReadiness fails. It is intended for
// binaries that prefer fail-fast boot wiring over returning startup errors.
func MustValidateReadiness(cfg Config) {
	if err := ValidateReadiness(cfg); err != nil {
		panic(err)
	}
}

// ReadinessViolations returns every failed production readiness contract.
//
// Side effects:
//   - Executes service-supplied custom checks.
//   - Reads migration files when a migration directory is configured.
func ReadinessViolations(cfg Config) []Violation {
	var violations []Violation
	if cfg.HTTP != nil {
		if err := httpx.ValidateProductionConfig(*cfg.HTTP); err != nil {
			violations = append(violations, violation("http", "production_config", "invalid production http config", err))
		}
	}
	violations = append(violations, resourceViolations(cfg.Resources)...)
	violations = append(violations, queryLimitViolations(cfg.QueryLimits)...)
	violations = append(violations, migrationViolations(cfg.MigrationsDir, cfg.RequireMigrations, cfg.Resources)...)
	violations = append(violations, repositorySpecViolations(cfg.RepositoryDB, cfg.RepositorySpecs)...)
	violations = append(violations, customCheckViolations(cfg.Checks)...)
	return violations
}

func resourceViolations(resources []basemetadata.ResourceDefinition) []Violation {
	violations := make([]Violation, 0)
	for _, resource := range resources {
		name := resource.Name
		if strings.TrimSpace(name) == "" {
			name = resource.TableName
		}
		if err := basemetadata.ValidateResourceDefinition(resource); err != nil {
			violations = append(violations, violation("metadata", name, "invalid resource definition", err))
		}
		if err := basemetadata.ValidateTenantIsolation(resource); err != nil {
			violations = append(violations, violation("tenant", name, "invalid tenant isolation", err))
		}
	}
	return violations
}

func queryLimitViolations(limits query.Limits) []Violation {
	if limits.MaxLimit < 0 {
		return []Violation{violation("query", "limits", "max limit cannot be negative", nil)}
	}
	if limits.MaxOffset < 0 {
		return []Violation{violation("query", "limits", "max offset cannot be negative", nil)}
	}
	if limits.MaxIncludeDepth < 0 {
		return []Violation{violation("query", "limits", "max include depth cannot be negative", nil)}
	}
	if limits.MaxIncludeCount < 0 {
		return []Violation{violation("query", "limits", "max include count cannot be negative", nil)}
	}
	if limits.MaxSelectFields < 0 {
		return []Violation{violation("query", "limits", "max select fields cannot be negative", nil)}
	}
	if limits.MaxSortFields < 0 {
		return []Violation{violation("query", "limits", "max sort fields cannot be negative", nil)}
	}
	if limits.MaxFilterConditions < 0 {
		return []Violation{violation("query", "limits", "max filter conditions cannot be negative", nil)}
	}
	if limits.MaxFilterDepth < 0 {
		return []Violation{violation("query", "limits", "max filter depth cannot be negative", nil)}
	}
	if limits.MaxInValues < 0 {
		return []Violation{violation("query", "limits", "max in values cannot be negative", nil)}
	}
	normalized := query.NormalizeLimits(limits)
	if normalized.MaxLimit <= 0 {
		return []Violation{violation("query", "limits", "max limit must be positive", nil)}
	}
	if normalized.MaxOffset < 0 {
		return []Violation{violation("query", "limits", "max offset cannot be negative", nil)}
	}
	if normalized.MaxIncludeDepth <= 0 {
		return []Violation{violation("query", "limits", "max include depth must be positive", nil)}
	}
	if normalized.MaxIncludeCount <= 0 {
		return []Violation{violation("query", "limits", "max include count must be positive", nil)}
	}
	if normalized.MaxSelectFields <= 0 {
		return []Violation{violation("query", "limits", "max select fields must be positive", nil)}
	}
	if normalized.MaxSortFields <= 0 {
		return []Violation{violation("query", "limits", "max sort fields must be positive", nil)}
	}
	if normalized.MaxFilterConditions <= 0 {
		return []Violation{violation("query", "limits", "max filter conditions must be positive", nil)}
	}
	if normalized.MaxFilterDepth <= 0 {
		return []Violation{violation("query", "limits", "max filter depth must be positive", nil)}
	}
	if normalized.MaxInValues <= 0 {
		return []Violation{violation("query", "limits", "max in values must be positive", nil)}
	}
	return nil
}

func migrationViolations(dir string, required bool, resources []basemetadata.ResourceDefinition) []Violation {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		if required {
			return []Violation{violation("migration", "directory", "migrations directory is required", nil)}
		}
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		if required || !errors.Is(err, os.ErrNotExist) {
			return []Violation{violation("migration", "directory", "migrations directory is not readable", err)}
		}
		return nil
	}
	if !info.IsDir() {
		return []Violation{violation("migration", "directory", "migrations path must be a directory", nil)}
	}
	errs, err := migration.ValidateDir(dir)
	if err != nil {
		return []Violation{violation("migration", "directory", "migration validation failed", err)}
	}
	violations := make([]Violation, 0, len(errs))
	for _, item := range errs {
		violations = append(violations, violation("migration", item.File, item.Message, nil))
	}
	if len(resources) > 0 {
		metadataErrs, err := migration.ValidateMetadataDir(dir, resources)
		if err != nil {
			violations = append(violations, violation("migration", "metadata", "migration metadata validation failed", err))
			return violations
		}
		for _, item := range metadataErrs {
			violations = append(violations, violation("migration_metadata", item.File, item.Message, nil))
		}
	}
	return violations
}

func repositorySpecViolations(db *gorm.DB, specs []repository.RegisteredSpec) []Violation {
	if len(specs) == 0 {
		return nil
	}
	violations := make([]Violation, 0)
	if db == nil {
		return []Violation{violation("repository", "specs", "repository spec db is required", nil)}
	}
	for _, spec := range specs {
		name := strings.TrimSpace(spec.Name)
		if name == "" {
			name = "repository spec"
		}
		if err := spec.Validate(db); err != nil {
			violations = append(violations, violation("repository", name, "invalid repository spec", err))
		}
	}
	return violations
}

func customCheckViolations(checks []Check) []Violation {
	violations := make([]Violation, 0)
	for i, check := range checks {
		name := strings.TrimSpace(check.Name)
		if name == "" {
			name = fmt.Sprintf("check_%d", i+1)
		}
		if check.Fn == nil {
			violations = append(violations, violation("check", name, "check function is required", nil))
			continue
		}
		if err := check.Fn(); err != nil {
			violations = append(violations, violation("check", name, "check failed", err))
		}
	}
	return violations
}

func violation(area string, name string, message string, err error) Violation {
	if err == nil {
		err = baseerrors.New(baseerrors.KindValidation, message, nil)
	}
	return Violation{
		Area:    area,
		Name:    name,
		Message: message,
		Err:     err,
	}
}
