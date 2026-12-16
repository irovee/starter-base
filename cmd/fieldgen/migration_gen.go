package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func writeMigrationFiles(dir string, typeName string, tableName string, fields []fieldInfo, eavCfg eavInfo) error {
	if err := validateIntegrityFields(fields); err != nil {
		return err
	}
	if hasExplicitIntegrity(fields) {
		if err := writeExplicitIntegrityMigrations(dir, tableName, fields); err != nil {
			return err
		}
		if eavCfg.Enabled {
			return writeEAVValueMigrations(dir, eavCfg, tableName)
		}
		return nil
	}
	name := "create_" + tableName
	skip, err := migrationExists(dir, name, tableName)
	if err != nil {
		return err
	}
	if skip {
		if err := writeIndexMigrations(dir, tableName, fields); err != nil {
			return err
		}
		// Existing placeholder tables need their newly declared columns before
		// foreign-key and enum constraints can reference those columns.
		if err := writeIncrementalSchemaMigration(dir, tableName, fields); err != nil {
			return err
		}
		if err := writeConstraintMigrations(dir, tableName, fields); err != nil {
			return err
		}
		if !eavCfg.Enabled {
			return nil
		}
		return writeEAVValueMigrations(dir, eavCfg, tableName)
	}
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	upPath := filepath.Join(dir, fmt.Sprintf("%s_%s.up.sql", version, name))
	downPath := filepath.Join(dir, fmt.Sprintf("%s_%s.down.sql", version, name))

	upSQL, err := buildCreateTableSQL(tableName, fields)
	if err != nil {
		return err
	}
	if err := os.WriteFile(upPath, []byte(upSQL), 0o644); err != nil {
		return err
	}
	downSQL := fmt.Sprintf("-- base:allow-drop\nDROP TABLE IF EXISTS %s;\n", tableName)
	if err := os.WriteFile(downPath, []byte(downSQL), 0o644); err != nil {
		return err
	}
	if err := writeConstraintMigrations(dir, tableName, fields); err != nil {
		return err
	}
	if err := writeIndexMigrations(dir, tableName, fields); err != nil {
		return err
	}
	if !eavCfg.Enabled {
		return nil
	}
	return writeEAVValueMigrations(dir, eavCfg, tableName)
}
