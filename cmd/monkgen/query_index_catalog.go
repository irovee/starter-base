package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	"gopkg.in/yaml.v3"
)

const queryIndexCatalogFile = "query_index_catalog.gen.yaml"

type queryIndexCatalog struct {
	Version string                   `yaml:"version"`
	Module  string                   `yaml:"module"`
	Tables  []queryIndexCatalogTable `yaml:"tables"`
}

type queryIndexCatalogTable struct {
	Table         string                             `yaml:"table"`
	Resource      string                             `yaml:"resource"`
	PrimaryKey    string                             `yaml:"primary_key"`
	Workloads     []basemetadata.QueryWorkloadDefinition `yaml:"workloads"`
	SchemaIndexes []queryIndexCatalogIndex           `yaml:"schema_indexes,omitempty"`
}

type queryIndexCatalogIndex struct {
	Name       string `yaml:"name"`
	Definition string `yaml:"definition"`
	Source     string `yaml:"source"`
}

var (
	queryIndexCreatePattern = regexp.MustCompile(`(?is)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?"?([a-zA-Z0-9_]+)"?\s+ON\s+"?([a-zA-Z0-9_]+)"?\s+(.+)$`)
	queryIndexDropPattern   = regexp.MustCompile(`(?is)\bDROP\s+INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+EXISTS\s+)?"?([a-zA-Z0-9_]+)"?`)
)

func writeQueryIndexCatalog(moduleDir string, resources []resourceDefinitionExport) error {
	indexes, err := finalExplicitIndexes(filepath.Join(moduleDir, "migrations"))
	if err != nil {
		return err
	}
	tables := make([]queryIndexCatalogTable, 0, len(resources))
	seenTables := map[string]bool{}
	for _, resource := range resources {
		definition := resource.Resource
		table := queryIndexCatalogTable{
			Table:      definition.TableName,
			Resource:   definition.Name,
			PrimaryKey: definition.PrimaryKey,
			Workloads:  append([]basemetadata.QueryWorkloadDefinition(nil), definition.QueryWorkloads...),
		}
		for _, index := range indexes[definition.TableName] {
			table.SchemaIndexes = append(table.SchemaIndexes, index)
		}
		sort.Slice(table.Workloads, func(i, j int) bool { return table.Workloads[i].Name < table.Workloads[j].Name })
		tables = append(tables, table)
		seenTables[definition.TableName] = true
	}
	for tableName, schemaIndexes := range indexes {
		if seenTables[tableName] {
			continue
		}
		tables = append(tables, queryIndexCatalogTable{Table: tableName, Resource: "PRIVATE_OR_LEGACY_TABLE", SchemaIndexes: schemaIndexes})
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].Table < tables[j].Table })
	catalog := queryIndexCatalog{Version: "base.query-index-catalog.v1", Module: filepath.Base(filepath.Clean(moduleDir)), Tables: tables}
	contents, err := yaml.Marshal(catalog)
	if err != nil {
		return fmt.Errorf("marshal query/index catalog: %w", err)
	}
	return os.WriteFile(filepath.Join(moduleDir, queryIndexCatalogFile), contents, 0o644)
}

func finalExplicitIndexes(migrationDir string) (map[string][]queryIndexCatalogIndex, error) {
	files, err := filepath.Glob(filepath.Join(migrationDir, "*.up.sql"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	byName := map[string]queryIndexCatalogIndex{}
	tableByName := map[string]string{}
	for _, path := range files {
		contents, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		for _, statement := range strings.Split(string(contents), ";") {
			statement = strings.TrimSpace(stripSQLLineComments(statement))
			if statement == "" {
				continue
			}
			if match := queryIndexDropPattern.FindStringSubmatch(statement); len(match) == 2 {
				delete(byName, strings.ToLower(match[1]))
				delete(tableByName, strings.ToLower(match[1]))
				continue
			}
			match := queryIndexCreatePattern.FindStringSubmatch(statement)
			if len(match) != 4 {
				continue
			}
			name := strings.ToLower(match[1])
			table := strings.ToLower(match[2])
			byName[name] = queryIndexCatalogIndex{Name: name, Definition: compactSQL(statement), Source: filepath.Base(path)}
			tableByName[name] = table
		}
	}
	result := map[string][]queryIndexCatalogIndex{}
	for name, index := range byName {
		result[tableByName[name]] = append(result[tableByName[name]], index)
	}
	for table := range result {
		sort.Slice(result[table], func(i, j int) bool { return result[table][i].Name < result[table][j].Name })
	}
	return result, nil
}

func compactSQL(value string) string { return strings.Join(strings.Fields(value), " ") }

func stripSQLLineComments(value string) string {
	lines := strings.Split(value, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if marker := strings.Index(line, "--"); marker >= 0 {
			line = line[:marker]
		}
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
