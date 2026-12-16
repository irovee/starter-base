package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/irovee/starter-base/generated"
	"github.com/irovee/starter-base/migration"
	"github.com/irovee/starter-base/moduleops"
)

var migrationVersionPattern = regexp.MustCompile(`^[0-9]{6}$`)

func runMigrations(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: monkgen migrations <validate|moduleops|moduleops-background-operations|moduleops-background-work-storage|moduleops-unified-background-work|moduleops-inbox-integrity|moduleops-dead-letter-replay-receipt|moduleops-purge-eligibility|moduleops-purge-retain-indefinitely|moduleops-transport-recovery|moduleops-retention-planning|moduleops-outbox-terminal-failures|moduleops-event-outbox-tenant-context|event-outbox|purge-runtime|purge-runtime-v2|baseline> [flags]")
	}
	switch args[0] {
	case "validate":
		fs := flag.NewFlagSet("migrations validate", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "migrations directory")
		profile := fs.String("profile", "strict", "migration validation profile: strict, release, generated, legacy")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		errs, err := migration.ValidateDir(*dir)
		if err != nil {
			return err
		}
		errs = filterMigrationErrors(errs, *profile)
		if len(errs) == 0 {
			fmt.Fprintf(os.Stdout, "migration validation passed: %s\n", *dir)
			return nil
		}
		for _, validationErr := range errs {
			fmt.Fprintf(os.Stderr, "%s: %s\n", validationErr.File, validationErr.Message)
		}
		return fmt.Errorf("migration validation failed: %d violation(s)", len(errs))
	case "moduleops":
		fs := flag.NewFlagSet("migrations moduleops", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "migrations directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateModuleOperationsMigration(*dir, *version)
	case "moduleops-inbox-integrity":
		fs := flag.NewFlagSet("migrations moduleops-inbox-integrity", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateInboxIntegrityMigration(*moduleDir, *version)
	case "moduleops-dead-letter-replay-receipt":
		fs := flag.NewFlagSet("migrations moduleops-dead-letter-replay-receipt", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateDeadLetterReplayReceiptMigration(*moduleDir, *version)
	case "moduleops-purge-eligibility":
		fs := flag.NewFlagSet("migrations moduleops-purge-eligibility", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generatePurgeEligibilityMigration(*moduleDir, *version)
	case "moduleops-purge-retain-indefinitely":
		fs := flag.NewFlagSet("migrations moduleops-purge-retain-indefinitely", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generatePurgeRetainIndefinitelyMigration(*moduleDir, *version)
	case "moduleops-transport-recovery":
		fs := flag.NewFlagSet("migrations moduleops-transport-recovery", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateTransportRecoveryMigration(*moduleDir, *version)
	case "moduleops-retention-planning":
		fs := flag.NewFlagSet("migrations moduleops-retention-planning", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateRetentionPlanningMigration(*moduleDir, *version)
	case "moduleops-outbox-terminal-failures":
		fs := flag.NewFlagSet("migrations moduleops-outbox-terminal-failures", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateOutboxTerminalFailuresMigration(*moduleDir, *version)
	case "moduleops-job-availability":
		fs := flag.NewFlagSet("migrations moduleops-job-availability", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		version := fs.String("version", "", "migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateModuleOperationsAdditiveMigration(*moduleDir, *version, "moduleops_job_availability", "moduleops job availability", moduleops.PostgresJobAvailabilitySchemaUp(), moduleops.PostgresJobAvailabilitySchemaDown())
	case "moduleops-background-operations":
		fs := flag.NewFlagSet("migrations moduleops-background-operations", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", ".", "module directory")
		version := fs.String("version", "", "migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateModuleOperationsAdditiveMigration(*moduleDir, *version, "moduleops_background_operations", "moduleops background operations", moduleops.PostgresBackgroundOperationsSchemaUp(), moduleops.PostgresBackgroundOperationsSchemaDown())
	case "moduleops-unified-background-work":
		fs := flag.NewFlagSet("migrations moduleops-unified-background-work", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateUnifiedBackgroundWorkMigration(*moduleDir, *version)
	case "moduleops-background-work-storage":
		fs := flag.NewFlagSet("migrations moduleops-background-work-storage", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateBackgroundWorkStorageMigration(*moduleDir, *version)
	case "event-outbox":
		fs := flag.NewFlagSet("migrations event-outbox", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "migrations directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateEventOutboxMigration(*dir, *version)
	case "moduleops-event-outbox-tenant-context":
		fs := flag.NewFlagSet("migrations moduleops-event-outbox-tenant-context", flag.ContinueOnError)
		moduleDir := fs.String("module-dir", "", "direct module directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateOutboxTenantContextMigration(*moduleDir, *version)
	case "purge-runtime":
		fs := flag.NewFlagSet("migrations purge-runtime", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "migrations directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generatePurgeRuntimeMigration(*dir, *version)
	case "purge-runtime-v2":
		fs := flag.NewFlagSet("migrations purge-runtime-v2", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "migrations directory")
		version := fs.String("version", "", "six-digit migration version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generatePurgeRuntimeV2Migration(*dir, *version)
	case "baseline":
		fs := flag.NewFlagSet("migrations baseline", flag.ContinueOnError)
		dir := fs.String("dir", "migrations", "generated migration directory")
		name := fs.String("name", "production_baseline", "baseline migration name")
		extraUp := fs.String("extra-up", "", "optional authored up SQL appended after generated schema")
		extraDown := fs.String("extra-down", "", "optional authored down SQL prepended before generated teardown")
		replace := fs.Bool("replace", false, "remove source migration pairs after writing the baseline")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return generateMigrationBaseline(*dir, *name, *extraUp, *extraDown, *replace)
	default:
		return errors.New("usage: monkgen migrations <validate|moduleops|moduleops-background-operations|moduleops-background-work-storage|moduleops-unified-background-work|moduleops-inbox-integrity|moduleops-dead-letter-replay-receipt|moduleops-purge-eligibility|moduleops-purge-retain-indefinitely|moduleops-transport-recovery|moduleops-retention-planning|moduleops-outbox-terminal-failures|moduleops-event-outbox-tenant-context|event-outbox|purge-runtime|purge-runtime-v2|baseline> [flags]")
	}
}

func generateDeadLetterReplayReceiptMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_dead_letter_replay_receipt",
		"moduleops dead-letter replay receipt",
		moduleops.PostgresDeadLetterReplayReceiptSchemaUp(),
		moduleops.PostgresDeadLetterReplayReceiptSchemaDown(),
	)
}

func generateOutboxTerminalFailuresMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_outbox_terminal_failures",
		"moduleops outbox terminal failures",
		moduleops.PostgresOutboxTerminalFailuresSchemaUp(),
		moduleops.PostgresOutboxTerminalFailuresSchemaDown(),
	)
}

func generateUnifiedBackgroundWorkMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_unified_background_work",
		"moduleops unified background work",
		moduleops.PostgresUnifiedBackgroundWorkSchemaUp(),
		moduleops.PostgresUnifiedBackgroundWorkSchemaDown(),
	)
}

func generateBackgroundWorkStorageMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_background_work_storage",
		"moduleops background work storage",
		moduleops.PostgresBackgroundWorkStorageSchemaUp(),
		moduleops.PostgresBackgroundWorkStorageSchemaDown(),
	)
}

func generateTransportRecoveryMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_transport_recovery",
		"moduleops transport recovery",
		moduleops.PostgresRecoveryEvidenceSchemaUp(),
		moduleops.PostgresRecoveryEvidenceSchemaDown(),
	)
}

func generateRetentionPlanningMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_retention_planning",
		"moduleops retention planning",
		moduleops.PostgresRetentionPlanningSchemaUp(),
		moduleops.PostgresRetentionPlanningSchemaDown(),
	)
}

func generateModuleOperationsAdditiveMigration(moduleDir, version, suffix, label, schemaUp, schemaDown string) error {
	moduleDir, version = filepath.Clean(strings.TrimSpace(moduleDir)), strings.TrimSpace(version)
	if moduleDir == "." || moduleDir == "" || !migrationVersionPattern.MatchString(version) {
		return fmt.Errorf("%s migration requires a module directory and six-digit version", label)
	}
	migrationDir := filepath.Join(moduleDir, "migrations")
	baseName := version + "_" + suffix
	upPath := filepath.Join(migrationDir, baseName+".up.sql")
	downPath := filepath.Join(migrationDir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("%s migration already exists: %s", label, upPath)
	}
	up := "-- Code generated by monkgen " + label + ". DO NOT EDIT.\n" + schemaUp
	down := "-- Code generated by monkgen " + label + ". DO NOT EDIT.\n-- base:allow-drop\n" + schemaDown
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	if err := generated.WriteManifest(moduleDir); err != nil {
		_ = os.Remove(upPath)
		_ = os.Remove(downPath)
		return fmt.Errorf("refresh generated manifest: %w", err)
	}
	fmt.Fprintf(os.Stdout, "generated %s migration: %s\n", label, baseName)
	return nil
}

func generatePurgeRetainIndefinitelyMigration(moduleDir, version string) error {
	moduleDir, version = filepath.Clean(strings.TrimSpace(moduleDir)), strings.TrimSpace(version)
	if moduleDir == "." || moduleDir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("moduleops purge retain-indefinitely migration requires a module directory and six-digit version")
	}
	migrationDir := filepath.Join(moduleDir, "migrations")
	baseName := version + "_moduleops_purge_retain_indefinitely"
	upPath := filepath.Join(migrationDir, baseName+".up.sql")
	downPath := filepath.Join(migrationDir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("moduleops purge retain-indefinitely migration already exists: %s", upPath)
	}
	up := "-- Code generated by monkgen moduleops purge retain-indefinitely. DO NOT EDIT.\n" + moduleops.PostgresPurgeRetainIndefinitelySchemaUp()
	down := "-- Code generated by monkgen moduleops purge retain-indefinitely. DO NOT EDIT.\n-- base:allow-drop\n" + moduleops.PostgresPurgeRetainIndefinitelySchemaDown()
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	if err := generated.WriteManifest(moduleDir); err != nil {
		_ = os.Remove(upPath)
		_ = os.Remove(downPath)
		return fmt.Errorf("refresh generated manifest: %w", err)
	}
	fmt.Fprintf(os.Stdout, "generated moduleops purge retain-indefinitely migration: %s\n", baseName)
	return nil
}

func generatePurgeEligibilityMigration(moduleDir, version string) error {
	moduleDir, version = filepath.Clean(strings.TrimSpace(moduleDir)), strings.TrimSpace(version)
	if moduleDir == "." || moduleDir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("moduleops purge eligibility migration requires a module directory and six-digit version")
	}
	migrationDir := filepath.Join(moduleDir, "migrations")
	baseName := version + "_moduleops_purge_eligibility"
	upPath := filepath.Join(migrationDir, baseName+".up.sql")
	downPath := filepath.Join(migrationDir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("moduleops purge eligibility migration already exists: %s", upPath)
	}
	up := "-- Code generated by monkgen moduleops purge eligibility. DO NOT EDIT.\n-- base:not-null-backfill\n" + moduleops.PostgresPurgeEligibilitySchemaUp()
	down := "-- Code generated by monkgen moduleops purge eligibility. DO NOT EDIT.\n-- base:allow-drop\n" + moduleops.PostgresPurgeEligibilitySchemaDown()
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	if err := generated.WriteManifest(moduleDir); err != nil {
		_ = os.Remove(upPath)
		_ = os.Remove(downPath)
		return fmt.Errorf("refresh generated manifest: %w", err)
	}
	fmt.Fprintf(os.Stdout, "generated moduleops purge eligibility migration: %s\n", baseName)
	return nil
}

func generateInboxIntegrityMigration(moduleDir, version string) error {
	moduleDir, version = filepath.Clean(strings.TrimSpace(moduleDir)), strings.TrimSpace(version)
	if moduleDir == "." || moduleDir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("moduleops inbox integrity migration requires a module directory and six-digit version")
	}
	migrationDir := filepath.Join(moduleDir, "migrations")
	files, err := filepath.Glob(filepath.Join(migrationDir, "*.up.sql"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("module %s has no migration source", moduleDir)
	}
	hasInbox := false
	for _, path := range files {
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if bytes.Contains(bytes.ToLower(body), []byte("create table if not exists event_inbox")) || bytes.Contains(bytes.ToLower(body), []byte("create table event_inbox")) {
			hasInbox = true
			break
		}
	}
	if !hasInbox {
		return fmt.Errorf("module %s does not own event_inbox capability", moduleDir)
	}
	baseName := version + "_moduleops_inbox_integrity"
	upPath := filepath.Join(migrationDir, baseName+".up.sql")
	downPath := filepath.Join(migrationDir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("moduleops inbox integrity migration already exists: %s", upPath)
	}
	up := "-- Code generated by monkgen moduleops inbox integrity. DO NOT EDIT.\n" + moduleops.PostgresInboxIntegritySchemaUp()
	down := "-- Code generated by monkgen moduleops inbox integrity. DO NOT EDIT.\n-- base:allow-drop\n" + moduleops.PostgresInboxIntegritySchemaDown()
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	if err := generated.WriteManifest(moduleDir); err != nil {
		_ = os.Remove(upPath)
		_ = os.Remove(downPath)
		return fmt.Errorf("refresh generated manifest: %w", err)
	}
	fmt.Fprintf(os.Stdout, "generated moduleops inbox integrity migration: %s\n", baseName)
	return nil
}

func generateEventOutboxMigration(dir, version string) error {
	dir, version = filepath.Clean(strings.TrimSpace(dir)), strings.TrimSpace(version)
	if dir == "." || dir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("event outbox migration requires a directory and six-digit version")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	baseName := version + "_ensure_standard_event_outbox"
	upPath, downPath := filepath.Join(dir, baseName+".up.sql"), filepath.Join(dir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("event outbox migration already exists: %s", upPath)
	}
	if err := os.WriteFile(upPath, []byte("-- Code generated by monkgen event outbox. DO NOT EDIT.\n"+moduleops.PostgresEventOutboxSchemaUp()), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte("-- Code generated by monkgen event outbox. DO NOT EDIT.\n-- base:allow-drop\n"+moduleops.PostgresEventOutboxSchemaDown()), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	fmt.Fprintf(os.Stdout, "generated event outbox migration: %s\n", baseName)
	return nil
}

func generateOutboxTenantContextMigration(moduleDir, version string) error {
	return generateModuleOperationsAdditiveMigration(
		moduleDir,
		version,
		"moduleops_event_outbox_tenant_context",
		"moduleops event-outbox tenant-context",
		moduleops.PostgresEventOutboxTenantContextSchemaUp(),
		moduleops.PostgresEventOutboxTenantContextSchemaDown(),
	)
}

func generatePurgeRuntimeV2Migration(dir, version string) error {
	dir, version = filepath.Clean(strings.TrimSpace(dir)), strings.TrimSpace(version)
	if dir == "." || dir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("purge runtime v2 migration requires a directory and six-digit version")
	}
	baseName := version + "_purge_runtime_v2"
	upPath, downPath := filepath.Join(dir, baseName+".up.sql"), filepath.Join(dir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("purge runtime v2 migration already exists: %s", upPath)
	}
	if err := os.WriteFile(upPath, []byte("-- Code generated by monkgen purge runtime v2. DO NOT EDIT.\n"+moduleops.PostgresPurgeV2SchemaUp()), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte("-- Code generated by monkgen purge runtime v2. DO NOT EDIT.\n-- base:allow-drop\n"+moduleops.PostgresPurgeV2SchemaDown()), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	fmt.Fprintf(os.Stdout, "generated purge runtime v2 migration: %s\n", baseName)
	return nil
}

func generatePurgeRuntimeMigration(dir, version string) error {
	dir = filepath.Clean(strings.TrimSpace(dir))
	version = strings.TrimSpace(version)
	if dir == "." || dir == "" || !migrationVersionPattern.MatchString(version) {
		return errors.New("purge runtime migration requires a directory and six-digit version")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	baseName := version + "_purge_runtime"
	upPath := filepath.Join(dir, baseName+".up.sql")
	downPath := filepath.Join(dir, baseName+".down.sql")
	if _, err := os.Stat(upPath); err == nil {
		return fmt.Errorf("purge runtime migration already exists: %s", upPath)
	}
	up := "-- Code generated by monkgen purge runtime. DO NOT EDIT.\n" + moduleops.PostgresPurgeSchemaUp()
	down := "-- Code generated by monkgen purge runtime. DO NOT EDIT.\n-- base:allow-drop\n" + moduleops.PostgresPurgeSchemaDown()
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return err
	}
	fmt.Fprintf(os.Stdout, "generated purge runtime migration: %s\n", baseName)
	return nil
}

func generateMigrationBaseline(dir, name, extraUp, extraDown string, replace bool) error {
	dir = filepath.Clean(strings.TrimSpace(dir))
	name = strings.TrimSpace(name)
	if dir == "." || dir == "" || !regexp.MustCompile(`^[a-z0-9_]+$`).MatchString(name) {
		return errors.New("baseline requires a migration directory and snake_case name")
	}
	upFiles, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		return err
	}
	downFiles, err := filepath.Glob(filepath.Join(dir, "*.down.sql"))
	if err != nil {
		return err
	}
	outputBase := "000001_" + name
	outputUp := filepath.Join(dir, outputBase+".up.sql")
	outputDown := filepath.Join(dir, outputBase+".down.sql")
	upFiles = excludeMigrationPath(upFiles, outputUp)
	downFiles = excludeMigrationPath(downFiles, outputDown)
	if len(upFiles) == 0 || len(upFiles) != len(downFiles) {
		return fmt.Errorf("baseline requires matching generated up/down migrations")
	}
	sort.Slice(upFiles, func(i, j int) bool {
		return migrationBaselineOrder(upFiles[i], false) < migrationBaselineOrder(upFiles[j], false)
	})
	sort.Slice(downFiles, func(i, j int) bool {
		return migrationBaselineOrder(downFiles[i], true) < migrationBaselineOrder(downFiles[j], true)
	})
	up, err := composeMigrationFiles("-- Code generated by monkgen baseline. DO NOT EDIT.\n-- base:migration-execution=exactly-once\n-- base:allow-drop\n-- base:allow-missing-fk-index\n-- base:allow-missing-policy-index\n", upFiles, extraUp)
	if err != nil {
		return err
	}
	down, err := composeMigrationFiles("-- Code generated by monkgen baseline. DO NOT EDIT.\n-- base:migration-execution=exactly-once\n-- base:allow-drop\n", appendPath(extraDown, downFiles...))
	if err != nil {
		return err
	}
	up, down, err = preserveCanonicalModuleOperations(up, down)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outputUp, up, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(outputDown, down, 0o644); err != nil {
		_ = os.Remove(outputUp)
		return err
	}
	if replace {
		for _, path := range append(upFiles, downFiles...) {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove baseline source %s: %w", path, err)
			}
		}
	}
	if filepath.Base(dir) == "migrations" {
		if err := generated.WriteManifest(filepath.Dir(dir)); err != nil {
			return fmt.Errorf("refresh generated manifest: %w", err)
		}
	}
	fmt.Fprintf(os.Stdout, "generated migration baseline: %s\n", outputBase)
	return nil
}

func preserveCanonicalModuleOperations(up, down []byte) ([]byte, []byte, error) {
	found := make([]string, 0, len(moduleops.CanonicalSchemaTables))
	for _, table := range moduleops.CanonicalSchemaTables {
		if bytes.Contains(up, []byte("CREATE TABLE IF NOT EXISTS "+table)) {
			found = append(found, table)
		}
	}
	if len(found) == len(moduleops.CanonicalSchemaTables) {
		return up, down, nil
	}
	if len(found) != 0 {
		return nil, nil, fmt.Errorf("baseline contains partial Base module operations schema (%s); regenerate the source with monkgen migrations moduleops before consolidation", strings.Join(found, ", "))
	}
	up = append(up, []byte("\n-- Source: base/moduleops/schema/postgres.up.sql\n")...)
	up = append(up, []byte(moduleops.PostgresSchemaUp())...)
	down = append(down, []byte("\n-- Source: base/moduleops/schema/postgres.down.sql\n")...)
	down = append(down, []byte(moduleops.PostgresSchemaDown())...)
	return up, down, nil
}

func migrationBaselineOrder(path string, down bool) string {
	name := filepath.Base(path)
	category := "1"
	body, _ := os.ReadFile(path)
	switch {
	case strings.Contains(name, "_add_constraints_") || bytes.Contains(bytes.ToUpper(body), []byte("ADD CONSTRAINT")):
		category = "4"
	case strings.Contains(name, "_add_indexes_"):
		category = "3"
	case strings.Contains(name, "_sync_schema_"):
		category = "2"
	case strings.Contains(name, "_create_"):
		category = "1"
	}
	if down {
		switch category {
		case "4":
			category = "1"
		case "3":
			category = "2"
		case "2":
			category = "3"
		default:
			category = "4"
		}
		return category + "_" + reverseMigrationVersion(name)
	}
	return category + "_" + name
}

func reverseMigrationVersion(name string) string {
	if len(name) < 6 {
		return name
	}
	version, err := strconv.Atoi(name[:6])
	if err != nil {
		return name
	}
	return fmt.Sprintf("%06d_%s", 999999-version, name[6:])
}

func composeMigrationFiles(header string, paths ...any) ([]byte, error) {
	var files []string
	for _, value := range paths {
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				files = append(files, typed)
			}
		case []string:
			files = append(files, typed...)
		}
	}
	var out strings.Builder
	out.WriteString(header)
	for _, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read migration fragment %s: %w", path, err)
		}
		out.WriteString("\n-- Source: " + filepath.Base(path) + "\n")
		out.Write(bytes.TrimSpace(body))
		out.WriteString("\n")
	}
	return []byte(out.String()), nil
}

func appendPath(path string, files ...string) []string {
	if strings.TrimSpace(path) == "" {
		return files
	}
	return append([]string{path}, files...)
}

func excludeMigrationPath(paths []string, excluded string) []string {
	out := paths[:0]
	for _, path := range paths {
		if filepath.Clean(path) != filepath.Clean(excluded) {
			out = append(out, path)
		}
	}
	return out
}

func generateModuleOperationsMigration(dir, version string) error {
	dir = filepath.Clean(strings.TrimSpace(dir))
	version = strings.TrimSpace(version)
	if dir == "." || dir == "" {
		return errors.New("module operations migration directory is required")
	}
	if !migrationVersionPattern.MatchString(version) {
		return errors.New("module operations migration version must contain exactly six digits")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create migration directory: %w", err)
	}
	existing, err := filepath.Glob(filepath.Join(dir, "*_module_operations.*.sql"))
	if err != nil {
		return fmt.Errorf("inspect module operations migrations: %w", err)
	}
	if len(existing) > 0 {
		return fmt.Errorf("module operations migration already exists: %s", existing[0])
	}

	baseName := version + "_module_operations"
	upPath := filepath.Join(dir, baseName+".up.sql")
	downPath := filepath.Join(dir, baseName+".down.sql")
	up := "-- Code generated by monkgen moduleops. DO NOT EDIT.\n" + moduleops.PostgresSchemaUp()
	down := "-- Code generated by monkgen moduleops. DO NOT EDIT.\n-- base:allow-drop\n" + moduleops.PostgresSchemaDown()
	if err := os.WriteFile(upPath, []byte(up), 0o644); err != nil {
		return fmt.Errorf("write module operations up migration: %w", err)
	}
	if err := os.WriteFile(downPath, []byte(down), 0o644); err != nil {
		_ = os.Remove(upPath)
		return fmt.Errorf("write module operations down migration: %w", err)
	}
	fmt.Fprintf(os.Stdout, "generated module operations migration: %s\n", baseName)
	return nil
}
