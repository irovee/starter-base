package main

import "fmt"

// fieldgenOptions is the command-level contract for one fieldgen invocation.
//
// Ownership:
//   - Input shape is owned by the CLI.
//   - Output file selection is owned by runFieldgen.
type fieldgenOptions struct {
	TypeName     string
	OutDir       string
	DTOImport    string
	DTOOut       string
	UpdateDTO    string
	DTOOnly      bool
	MigrateOut   string
	Scaffold     bool
	ResourceJSON string
}

// runFieldgen generates metadata, repository, DTO, mapper, scaffold, and
// migration artifacts for one domain model.
//
// ARCHITECTURE-CONTRACT:
// Domain annotations and existing manual resource definitions are the source of
// truth. Generated files should be updated here rather than hand-edited after
// generation.
//
// Failure scenarios:
//   - Missing target type.
//   - Missing or unparseable domain fields.
//   - Module discovery failure.
//   - File generation or formatting failure.
func runFieldgen(opts fieldgenOptions) error {
	if opts.ResourceJSON != "" {
		return runResourceDefinitionFieldgen(opts)
	}
	if opts.TypeName == "" {
		return fmt.Errorf("type is required")
	}

	loadResult, err := loadFields(opts.OutDir, opts.TypeName)
	if err != nil {
		return err
	}

	if len(loadResult.Fields) == 0 {
		return fmt.Errorf("no fields found for type %s", opts.TypeName)
	}

	modulePath, moduleRoot, err := findModule(opts.OutDir)
	if err != nil {
		return err
	}

	if !opts.DTOOnly {
		if err := ensureDir(opts.OutDir); err != nil {
			return err
		}
		if !loadResult.HasManualResourceDefinition {
			if !loadResult.HasTableNameConst {
				if err := writeTableNameFile(opts.OutDir, loadResult.PackageName, loadResult.TableName); err != nil {
					return err
				}
			}
			if err := writeFieldFile(opts.OutDir, loadResult.PackageName, loadResult.Fields); err != nil {
				return err
			}
			if err := writeFilterFieldFile(opts.OutDir, loadResult.PackageName, loadResult.Fields); err != nil {
				return err
			}
			if err := writeRootFieldsFile(opts.OutDir, loadResult.PackageName, loadResult.Fields); err != nil {
				return err
			}
			if err := writePatchFieldsFile(opts.OutDir, loadResult.PackageName, loadResult.Fields); err != nil {
				return err
			}
			if err := writeResourceDefinitionFile(opts.OutDir, loadResult.PackageName, opts.TypeName, modulePath, loadResult.TableName, loadResult.Fields, loadResult.Relations, loadResult.Tenant, loadResult.SoftDelete, loadResult.EAV); err != nil {
				return err
			}
			if err := writeRepositoryFile(opts.OutDir, loadResult.PackageName, opts.TypeName, "TableName", loadResult.Fields); err != nil {
				return err
			}
			if err := writeRepositorySpecTestFile(opts.OutDir, loadResult.PackageName); err != nil {
				return err
			}
			if err := writeRelationsFile(opts.OutDir, loadResult.PackageName, opts.TypeName, modulePath, loadResult.TableName, loadResult.Relations); err != nil {
				return err
			}
			if err := writeFieldMetaFile(opts.OutDir, loadResult.PackageName, loadResult.Fields); err != nil {
				return err
			}
			if err := writePaginationFile(opts.OutDir, loadResult.PackageName, loadResult.Pagination); err != nil {
				return err
			}
			if err := writeTenantFile(opts.OutDir, loadResult.PackageName, opts.TypeName, loadResult.Tenant); err != nil {
				return err
			}
			if err := writeSoftDeleteFile(opts.OutDir, loadResult.PackageName, loadResult.SoftDelete); err != nil {
				return err
			}
		} else {
			if err := writeEntityFile(opts.OutDir, loadResult.PackageName, opts.TypeName, modulePath, loadResult.Fields, loadResult.EAV); err != nil {
				return err
			}
		}
		if err := writeResourceDefinitionTestFile(opts.OutDir, loadResult.PackageName); err != nil {
			return err
		}
		if err := writeResourceRegistryFile(opts.OutDir, loadResult.PackageName); err != nil {
			return err
		}
		if err := writeMapperFile(opts.OutDir, loadResult.PackageName, opts.TypeName, opts.DTOImport, modulePath, loadResult.Fields, loadResult.Tenant, opts.UpdateDTO, loadResult.EAV); err != nil {
			return err
		}
	}
	if opts.DTOOut != "" {
		if err := ensureDir(opts.DTOOut); err != nil {
			return err
		}
		if err := writeDTORequestFile(opts.DTOOut, opts.TypeName, loadResult.Fields, loadResult.Tenant, opts.UpdateDTO, loadResult.EAV); err != nil {
			return err
		}
		if err := writeDTOResponseFile(opts.DTOOut, opts.TypeName, loadResult.Fields, loadResult.EAV); err != nil {
			return err
		}
	}
	if opts.MigrateOut != "" {
		if err := ensureDir(opts.MigrateOut); err != nil {
			return err
		}
		if err := writeMigrationFiles(opts.MigrateOut, opts.TypeName, loadResult.TableName, loadResult.Fields, loadResult.EAV); err != nil {
			return err
		}
	}
	if opts.Scaffold && !loadResult.HasManualResourceDefinition {
		if err := writeScaffolds(moduleRoot, modulePath, loadResult.PackageName, opts.TypeName, loadResult.Fields, opts.UpdateDTO, loadResult.EAV); err != nil {
			return err
		}
	}
	return nil
}
