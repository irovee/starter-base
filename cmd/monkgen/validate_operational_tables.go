package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	basevalidation "github.com/irovee/starter-base/validation"
	"gopkg.in/yaml.v3"
)

const operationalTableAdoptionInventory = "architecture/base/operational_table_adoption.yaml"

type operationalTableAdoption struct {
	Version string                          `yaml:"version"`
	Kind    string                          `yaml:"kind"`
	Tables  []operationalTableAdoptionEntry `yaml:"tables"`
}

type operationalTableAdoptionEntry struct {
	Module           string `yaml:"module"`
	CurrentTable     string `yaml:"current_table"`
	TargetTable      string `yaml:"target_table"`
	Disposition      string `yaml:"disposition"`
	Owner            string `yaml:"owner"`
	ReviewBy         string `yaml:"review_by"`
	ExitCriteria     string `yaml:"exit_criteria"`
	Mapping          string `yaml:"mapping"`
	Backfill         string `yaml:"backfill"`
	Compatibility    string `yaml:"compatibility"`
	Reconciliation   string `yaml:"reconciliation"`
	Rollback         string `yaml:"rollback"`
	DeletionCriteria string `yaml:"deletion_criteria"`
	Explanation      string `yaml:"explanation"`
	Certification    string `yaml:"certification"`
}

var createTablePattern = regexp.MustCompile(`(?i)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z][a-z0-9_]*)`)

func validateOperationalTableAdoption(repositoryRoot string, now time.Time) []basevalidation.Violation {
	path := filepath.Join(repositoryRoot, operationalTableAdoptionInventory)
	contents, err := os.ReadFile(path)
	if err != nil {
		return []basevalidation.Violation{{File: operationalTableAdoptionInventory, Code: basevalidation.CodeModuleOperationsInventoryInvalid, Message: fmt.Sprintf("operational table adoption inventory cannot be read: %v", err)}}
	}
	var inventory operationalTableAdoption
	if err := yaml.Unmarshal(contents, &inventory); err != nil {
		return []basevalidation.Violation{{File: operationalTableAdoptionInventory, Code: basevalidation.CodeModuleOperationsInventoryInvalid, Message: fmt.Sprintf("operational table adoption inventory cannot be parsed: %v", err)}}
	}
	violations := make([]basevalidation.Violation, 0)
	violate := func(message string) {
		violations = append(violations, basevalidation.Violation{File: operationalTableAdoptionInventory, Code: basevalidation.CodeModuleOperationsInventoryInvalid, Message: message})
	}
	if inventory.Version != "v2" || inventory.Kind != "operational_table_adoption" {
		violate("operational table adoption inventory must use version v2 and kind operational_table_adoption")
	}
	entries := make(map[string]operationalTableAdoptionEntry, len(inventory.Tables))
	for _, entry := range inventory.Tables {
		entry.Module, entry.CurrentTable, entry.TargetTable = strings.TrimSpace(entry.Module), strings.TrimSpace(entry.CurrentTable), strings.TrimSpace(entry.TargetTable)
		key := entry.Module + "/" + entry.CurrentTable
		if entry.Module == "" || entry.CurrentTable == "" || entry.TargetTable == "" {
			violate("every operational table entry requires module, current_table, and target_table")
			continue
		}
		if _, exists := entries[key]; exists {
			violate(fmt.Sprintf("duplicate operational table adoption entry %q", key))
			continue
		}
		entries[key] = entry
		switch entry.Disposition {
		case "legacy_compatibility_pending_cutover":
			if entry.Owner == "" || entry.ReviewBy == "" || anyBlank(entry.ExitCriteria, entry.Mapping, entry.Backfill, entry.Compatibility, entry.Reconciliation, entry.Rollback, entry.DeletionCriteria) {
				violate(fmt.Sprintf("entry %q requires owner, review_by, exit_criteria, mapping, backfill, compatibility, reconciliation, rollback, and deletion_criteria", key))
				continue
			}
		case "keep_domain":
			if entry.Owner == "" || strings.TrimSpace(entry.Explanation) == "" {
				violate(fmt.Sprintf("entry %q KEEP_DOMAIN requires owner and explanation", key))
			}
			continue
		case "certified_retired":
			if entry.Owner == "" || strings.TrimSpace(entry.Certification) == "" {
				violate(fmt.Sprintf("entry %q CERTIFIED_RETIRED requires owner and certification", key))
			}
			continue
		default:
			violate(fmt.Sprintf("entry %q has invalid disposition %q", key, entry.Disposition))
			continue
		}
		reviewBy, err := time.Parse("2006-01-02", entry.ReviewBy)
		if err != nil {
			violate(fmt.Sprintf("entry %q review_by must use YYYY-MM-DD", key))
			continue
		}
		today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
		if reviewBy.Before(today) {
			violate(fmt.Sprintf("entry %q review deadline %s has expired", key, entry.ReviewBy))
		}
	}
	discovered, err := discoverNonstandardOperationalTables(repositoryRoot)
	if err != nil {
		violate(fmt.Sprintf("cannot inspect module migrations: %v", err))
	} else {
		for _, key := range discovered {
			if _, exists := entries[key]; !exists {
				violate(fmt.Sprintf("nonstandard operational table %q requires an adoption entry", key))
			}
		}
	}
	missingIntegrity, err := discoverInboxIntegrityGaps(repositoryRoot)
	if err != nil {
		violate(fmt.Sprintf("cannot inspect inbox integrity adoption: %v", err))
	} else {
		for _, module := range missingIntegrity {
			violate(fmt.Sprintf("module %q owns event_inbox but lacks a generated moduleops inbox-integrity migration or complete generated canonical baseline", module))
		}
	}
	return violations
}

func discoverInboxIntegrityGaps(repositoryRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(repositoryRoot, "modules"))
	if err != nil {
		return nil, err
	}
	var gaps []string
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "base" {
			continue
		}
		files, globErr := filepath.Glob(filepath.Join(repositoryRoot, "modules", entry.Name(), "migrations", "*.up.sql"))
		if globErr != nil {
			return nil, globErr
		}
		owns, adopted := false, false
		for _, path := range files {
			body, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil, readErr
			}
			lower := strings.ToLower(string(body))
			if strings.Contains(lower, "create table if not exists event_inbox") || strings.Contains(lower, "create table event_inbox") {
				owns = true
			}
			if hasGeneratedInboxIntegrityAdoption(lower) {
				adopted = true
			}
		}
		if owns && !adopted {
			gaps = append(gaps, entry.Name())
		}
	}
	sort.Strings(gaps)
	return gaps, nil
}

func hasGeneratedInboxIntegrityAdoption(lowerSQL string) bool {
	normalized := strings.Join(strings.Fields(strings.ToLower(lowerSQL)), " ")
	hasSchema := strings.Contains(normalized, "event_dead_letters") &&
		strings.Contains(normalized, "envelope_digest") &&
		strings.Contains(normalized, "payload_digest")
	if strings.Contains(normalized, "code generated by monkgen moduleops inbox integrity") {
		return hasSchema
	}
	if !strings.Contains(normalized, "code generated by monkgen baseline. do not edit.") ||
		!strings.Contains(normalized, "create table if not exists event_inbox") ||
		!strings.Contains(normalized, "create table if not exists event_dead_letters") {
		return false
	}
	return hasSchema &&
		strings.Contains(normalized, "envelope_digest char(64) not null") &&
		strings.Contains(normalized, "payload_digest char(64) not null") &&
		strings.Contains(normalized, "check (envelope_digest ~ '^[0-9a-f]{64}$')") &&
		strings.Contains(normalized, "check (payload_digest ~ '^[0-9a-f]{64}$')")
}

func anyBlank(values ...string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return true
		}
	}
	return false
}

func discoverNonstandardOperationalTables(repositoryRoot string) ([]string, error) {
	modulesRoot := filepath.Join(repositoryRoot, "modules")
	modules, err := os.ReadDir(modulesRoot)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, module := range modules {
		if !module.IsDir() || module.Name() == "base" {
			continue
		}
		migrationRoot := filepath.Join(modulesRoot, module.Name(), "migrations")
		files, err := filepath.Glob(filepath.Join(migrationRoot, "*.up.sql"))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			contents, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			for _, match := range createTablePattern.FindAllStringSubmatch(string(contents), -1) {
				table := strings.ToLower(match[1])
				if nonstandardOperationalTable(module.Name(), table) {
					found[module.Name()+"/"+table] = true
				}
			}
		}
	}
	result := make([]string, 0, len(found))
	for key := range found {
		result = append(result, key)
	}
	sort.Strings(result)
	return result, nil
}

func nonstandardOperationalTable(module, table string) bool {
	if module == "audit" && table == "audit_events" {
		return false
	}
	for _, standard := range []string{"module_settings", "module_setting_versions", "scheduled_jobs", "job_runs", "event_outbox", "event_inbox", "idempotency_keys"} {
		if table == standard {
			return false
		}
	}
	if table == "audit_events" && module != "audit" {
		return true
	}
	for _, suffix := range []string{"_event_outbox", "_event_inbox", "_idempotency_keys", "_idempotency_records", "_job_runs", "_scheduled_jobs", "_module_settings", "_module_setting_versions", "_outbox_attempts", "_outbox_delivery_attempts", "_audit_events"} {
		if strings.HasSuffix(table, suffix) {
			return true
		}
	}
	return strings.HasSuffix(table, "_outbox")
}
