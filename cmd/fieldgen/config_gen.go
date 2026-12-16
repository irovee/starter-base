package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func writeRepositoryFile(dir, pkg string, typeName string, tableExpr string, fields []fieldInfo) error {
	if strings.TrimSpace(tableExpr) == "" {
		tableExpr = "TableName"
	}
	hasUpdatedAt := false
	for _, field := range fields {
		if field.Column == "updated_at" {
			hasUpdatedAt = true
			break
		}
	}
	path := filepath.Join(dir, "domain_repository.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import (\n")
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString(")\n\n")
	b.WriteString("var RepositorySpec = repository.Spec[" + typeName + ", string, FilterField]{\n")
	b.WriteString("\tModel:    &" + typeName + "{},\n")
	b.WriteString("\tTable:    " + tableExpr + ",\n")
	b.WriteString("\tIDColumn: \"id\",\n")
	b.WriteString("\tFields: query.FieldResolverFunc[FilterField](func(f FilterField) string {\n")
	b.WriteString("\t\treturn query.ResolveField(f, Relations.Query, FilterField.Column)\n")
	b.WriteString("\t}),\n")
	b.WriteString("\tRelations: Relations.Repo,\n")
	b.WriteString("\tDefaultSort: []query.Sort[FilterField]{\n")
	b.WriteString("\t\t{Field: FilterField(\"id\"), Desc: true},\n")
	b.WriteString("\t},\n")
	b.WriteString("\tTenant: repository.TenantConfig{\n")
	b.WriteString("\t\tEnabled:  ResourceDefinition.Tenant != nil && ResourceDefinition.Tenant.Enabled,\n")
	b.WriteString("\t\tColumn:   func() string { if ResourceDefinition.Tenant == nil { return \"\" }; return ResourceDefinition.Tenant.Column }(),\n")
	b.WriteString("\t\tRequired: ResourceDefinition.Tenant != nil && ResourceDefinition.Tenant.Required,\n")
	b.WriteString("\t\tAllowGlobal: ResourceDefinition.Tenant != nil && ResourceDefinition.Tenant.AllowGlobal,\n")
	b.WriteString("\t},\n")
	b.WriteString("\tSoftDelete: repository.SoftDeleteConfig{\n")
	b.WriteString("\t\tEnabled:      ResourceDefinition.SoftDelete != nil && ResourceDefinition.SoftDelete.Enabled,\n")
	b.WriteString("\t\tColumn:       func() string { if ResourceDefinition.SoftDelete == nil { return \"\" }; return ResourceDefinition.SoftDelete.Column }(),\n")
	b.WriteString("\t\tMode:         func() repository.SoftDeleteMode { if ResourceDefinition.SoftDelete == nil { return \"\" }; return repository.SoftDeleteMode(ResourceDefinition.SoftDelete.Mode) }(),\n")
	b.WriteString("\t\tIncludeParam: func() string { if ResourceDefinition.SoftDelete == nil { return \"\" }; return ResourceDefinition.SoftDelete.IncludeParam }(),\n")
	b.WriteString("\t},\n")
	b.WriteString("\tAccess: repository.AccessConfigFromDefinition(ResourceDefinition.Access),\n")
	if hasUpdatedAt {
		b.WriteString("\tOptimisticLock: repository.OptimisticLockConfig{\n")
		b.WriteString("\t\tEnabled: true,\n")
		b.WriteString("\t\tColumn:  \"updated_at\",\n")
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeRepositorySpecTestFile(dir, pkg string) error {
	path := filepath.Join(dir, "repository_spec.gen_test.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import (\n")
	b.WriteString("\t\"testing\"\n\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basecontract\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString(")\n\n")
	b.WriteString("func TestRepositorySpecContract(t *testing.T) {\n")
	b.WriteString("\tbasecontract.TestRepositoryContract(t, func() error {\n")
	b.WriteString("\t\treturn repository.ValidateSpecContract(RepositorySpec)\n")
	b.WriteString("\t})\n")
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writePaginationFile(dir, pkg string, info paginationInfo) error {
	path := filepath.Join(dir, "pagination.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import \"github.com/irovee/starter-base/query\"\n\n")

	mode := strings.ToLower(info.Mode)
	modeConst := "query.PaginationAuto"
	switch mode {
	case "cursor":
		modeConst = "query.PaginationCursor"
	case "offset":
		modeConst = "query.PaginationOffset"
	case "auto":
		modeConst = "query.PaginationAuto"
	}
	column := info.CursorCol
	if column == "" {
		column = "id"
	}
	b.WriteString("const PaginationMode = " + modeConst + "\n")
	b.WriteString("const CursorColumn = \"" + column + "\"\n")
	b.WriteString("const CursorDesc = " + strconv.FormatBool(info.CursorDesc) + "\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeTenantFile(dir, pkg string, typeName string, info tenantInfo) error {
	path := filepath.Join(dir, "tenant.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	if info.Enabled && info.FieldName != "" {
		b.WriteString("import \"github.com/irovee/starter-base/tenant\"\n\n")
	}
	b.WriteString("const TenantEnabled = " + strconv.FormatBool(info.Enabled) + "\n")
	column := info.Column
	if column == "" {
		column = "tenant_id"
	}
	b.WriteString("const TenantColumn = \"" + column + "\"\n")
	b.WriteString("const TenantRequired = " + strconv.FormatBool(info.Required) + "\n")
	header := info.Header
	if header == "" {
		header = "X-TENANT-ID"
	}
	b.WriteString("const TenantHeader = \"" + header + "\"\n")
	if info.Enabled && info.FieldName != "" {
		b.WriteString("\n")
		b.WriteString("func (e *" + typeName + ") SetTenantID(value tenant.ID) {\n")
		if info.Required {
			b.WriteString("\te." + info.FieldName + " = value\n")
		} else {
			b.WriteString("\te." + info.FieldName + " = &value\n")
		}
		b.WriteString("}\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeSoftDeleteFile(dir, pkg string, info softDeleteInfo) error {
	path := filepath.Join(dir, "soft_delete.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import \"github.com/irovee/starter-base/repository\"\n\n")
	b.WriteString("const SoftDeleteEnabled = " + strconv.FormatBool(info.Enabled) + "\n")
	column := info.Column
	if column == "" {
		column = "deleted_at"
	}
	b.WriteString("const SoftDeleteColumn = \"" + column + "\"\n")
	mode := info.Mode
	if mode == "" {
		mode = "timestamp"
	}
	modeConst := "repository.SoftDeleteTimestamp"
	if strings.ToLower(mode) == "bool" {
		modeConst = "repository.SoftDeleteBool"
	}
	b.WriteString("const SoftDeleteMode = " + modeConst + "\n")
	param := info.IncludeParam
	if param == "" {
		param = "include_deleted"
	}
	b.WriteString("const SoftDeleteParam = \"" + param + "\"\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
