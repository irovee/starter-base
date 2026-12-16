package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
)

func loadFields(dir, typeName string) (fieldLoadResult, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info os.FileInfo) bool {
		name := info.Name()
		if strings.HasSuffix(name, "_test.go") {
			return false
		}
		if strings.HasSuffix(name, ".gen.go") {
			return false
		}
		return true
	}, parser.ParseComments)
	if err != nil {
		return fieldLoadResult{}, err
	}

	for _, pkg := range pkgs {
		tableName := findTableName(pkg)
		hasTableNameConst := tableName != ""
		manualDefs, manualRels, manualEAV, hasManualResourceDefinition, err := parseManualResourceDefinition(pkg)
		if err != nil {
			return fieldLoadResult{}, err
		}
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.TYPE {
					continue
				}
				for _, spec := range gen.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name.Name != typeName {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						return fieldLoadResult{}, fmt.Errorf("%s is not a struct", typeName)
					}
					fields, relations := parseStructFields(st)
					if hasManualResourceDefinition {
						if err := applyManualFieldDefinitions(typeName, fields, manualDefs); err != nil {
							return fieldLoadResult{}, err
						}
						if err := applyManualRelationshipDefinitions(typeName, fields, manualRels); err != nil {
							return fieldLoadResult{}, err
						}
					}
					pagination := parsePagination(ts.Doc)
					tenantCfg := parseTenant(ts.Doc, fields)
					softDeleteCfg := parseSoftDelete(ts.Doc, fields)
					if tableName == "" {
						tableName = toSnake(typeName) + "s"
					}
					eavCfg := parseEAVable(ts.Doc, tableName)
					return fieldLoadResult{
						PackageName:                 pkg.Name,
						TableName:                   tableName,
						Fields:                      fields,
						Relations:                   relations,
						Pagination:                  pagination,
						Tenant:                      tenantCfg,
						SoftDelete:                  softDeleteCfg,
						EAV:                         eavCfg,
						HasManualResourceDefinition: hasManualResourceDefinition,
						HasTableNameConst:           hasTableNameConst,
					}, nil
				}
			}
		}
		if hasManualResourceDefinition {
			if tableName == "" {
				tableName = toSnake(typeName) + "s"
			}
			if manualEAV.Enabled && manualEAV.EntityName == "" {
				manualEAV.EntityName = tableName
			}
			fields := fieldsFromManualDefinitions(manualDefs)
			fields = append(fields, relationFieldsFromManualDefinitions(manualRels)...)
			return fieldLoadResult{
				PackageName: pkg.Name,
				TableName:   tableName,
				Fields:      fields,
				Pagination: paginationInfo{
					Mode:      "auto",
					CursorCol: "id",
				},
				Tenant: tenantInfo{
					Enabled:  false,
					Column:   "tenant_id",
					Required: false,
					Header:   "X-TENANT-ID",
				},
				SoftDelete: softDeleteInfo{
					Enabled:      false,
					Column:       "deleted_at",
					Mode:         "timestamp",
					IncludeParam: "include_deleted",
				},
				EAV:                         manualEAV,
				HasManualResourceDefinition: true,
				HasTableNameConst:           hasTableNameConst,
			}, nil
		}
	}
	return fieldLoadResult{}, fmt.Errorf("type %s not found", typeName)
}
