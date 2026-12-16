package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var indexNameInDefinitionPattern = regexp.MustCompile(`(?i)(CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?)\w+`)

func validateQueryIndexCatalog(moduleDir string, strict bool) error {
	path := filepath.Join(moduleDir, queryIndexCatalogFile)
	contents, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read query/index catalog: %w", err)
	}
	var catalog queryIndexCatalog
	if err := yaml.Unmarshal(contents, &catalog); err != nil {
		return fmt.Errorf("parse query/index catalog: %w", err)
	}
	if catalog.Version != "base.query-index-catalog.v1" {
		return fmt.Errorf("query/index catalog version must be base.query-index-catalog.v1")
	}
	violations := make([]string, 0)
	for _, table := range catalog.Tables {
		byShape := map[string]string{}
		byName := map[string]bool{}
		for _, index := range table.SchemaIndexes {
			byName[index.Name] = true
			shape := normalizeIndexShape(index.Definition)
			if prior, exists := byShape[shape]; exists && prior != index.Name {
				violations = append(violations, fmt.Sprintf("%s has equivalent indexes %s and %s", table.Table, prior, index.Name))
			} else {
				byShape[shape] = index.Name
			}
		}
		declared := map[string]bool{}
		for _, workload := range table.Workloads {
			if workload.Index != nil {
				declared[workload.Index.Name] = true
				if !byName[workload.Index.Name] {
					violations = append(violations, fmt.Sprintf("%s workload %s requires missing index %s", table.Table, workload.Name, workload.Index.Name))
				}
			}
		}
		if strict && table.Resource != "PRIVATE_OR_LEGACY_TABLE" {
			for _, index := range table.SchemaIndexes {
				if declared[index.Name] || isIntegrityIndex(index.Name) {
					continue
				}
				violations = append(violations, fmt.Sprintf("%s index %s has no workload or integrity role", table.Table, index.Name))
			}
		}
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		return fmt.Errorf("query/index contract validation failed:\n- %s", strings.Join(violations, "\n- "))
	}
	fmt.Printf("query/index contract validation passed: %s\n", moduleDir)
	return nil
}

func normalizeIndexShape(definition string) string {
	if location := regexp.MustCompile(`(?i)\bCREATE\s+(?:UNIQUE\s+)?INDEX\b`).FindStringIndex(definition); location != nil {
		definition = definition[location[0]:]
	}
	normalized := indexNameInDefinitionPattern.ReplaceAllString(definition, "$1<name>")
	return strings.ToLower(strings.Join(strings.Fields(normalized), " "))
}

func isIntegrityIndex(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(name, "uq_") || strings.HasPrefix(name, "uniq_") || strings.HasPrefix(name, "ux_") || strings.Contains(name, "_pkey")
}
