package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func writeFieldFile(dir, pkg string, fields []fieldInfo) error {
	path := filepath.Join(dir, "field.gen.go")
	if shouldSkipGen(dir, "field.go") {
		return nil
	}
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("type DomainField string\n\n")
	b.WriteString("const (\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		b.WriteString("\tField" + f.Name + " DomainField = \"" + f.API + "\"\n")
	}
	b.WriteString(")\n\n")
	b.WriteString("var AllFields = []DomainField{\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		b.WriteString("\tField" + f.Name + ",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func (f DomainField) Column() string { return string(f) }\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeFilterFieldFile(dir, pkg string, fields []fieldInfo) error {
	path := filepath.Join(dir, "filter_field.gen.go")
	if shouldSkipGen(dir, "filter_field.go") {
		return nil
	}
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("type FilterField string\n\n")
	b.WriteString("const (\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		b.WriteString("\tFilterField" + f.Name + " FilterField = " + strconv.Quote(f.API) + "\n")
	}
	b.WriteString(")\n\n")
	b.WriteString("var FilterFields = []FilterField{\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		b.WriteString("\tFilterField" + f.Name + ",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func (f FilterField) Column() string { return string(f) }\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeRootFieldsFile(dir, pkg string, fields []fieldInfo) error {
	path := filepath.Join(dir, "root_fields.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import \"github.com/irovee/starter-base/query\"\n\n")
	b.WriteString("var rootFieldMap = map[FilterField]FilterField{\n")
	for _, f := range fields {
		if f.Relation || f.Sensitive || !f.Root {
			continue
		}
		b.WriteString("\tFilterField" + f.Name + ": FilterField" + f.Name + ",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var RootFields = query.RootFieldsFromAllowed(rootFieldMap)\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writePatchFieldsFile(dir, pkg string, fields []fieldInfo) error {
	path := filepath.Join(dir, "patch_field.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import \"github.com/irovee/starter-base/query\"\n\n")
	b.WriteString("var PatchFields = []FilterField{\n")
	for _, f := range fields {
		if f.Relation || f.Sensitive || !f.Patch {
			continue
		}
		b.WriteString("\tFilterField" + f.Name + ",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var patchFieldMap = map[FilterField]FilterField{\n")
	for _, f := range fields {
		if f.Relation || f.Sensitive || !f.Patch {
			continue
		}
		b.WriteString("\tFilterField" + f.Name + ": FilterField" + f.Name + ",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var PatchFieldMap = query.RootFieldsFromAllowed(patchFieldMap)\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeEntityFile(dir, pkg string, typeName string, modulePath string, fields []fieldInfo, eavCfg eavInfo) error {
	path := filepath.Join(dir, "entity.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)

	imports := map[string]struct{}{
		"github.com/irovee/starter-base/model": {},
	}
	if eavCfg.Enabled {
		imports["github.com/irovee/starter-base/eav"] = struct{}{}
	}
	for _, f := range fields {
		if isBaseModelField(f.Name) {
			continue
		}
		if f.Relation {
			pkgName, _, _ := typeFromExpr(f.TypeExpr)
			if pkgName != "" && pkgName != pkg {
				imports[modulePath+"/internal/domain/"+pkgName] = struct{}{}
			}
			continue
		}
		collectGoTypeImports(fieldGoType(f), imports)
	}
	if len(imports) > 0 {
		writeSortedImportBlock(&b, imports)
	}

	b.WriteString("type " + typeName + " struct {\n")
	b.WriteString("\tmodel.BaseModel\n")
	for _, f := range fields {
		if isBaseModelField(f.Name) {
			continue
		}
		goType := fieldGoType(f)
		tag := entityGORMTag(f)
		if f.Relation {
			tag = relationGORMTag(typeName, f)
		}
		if tag != "" {
			b.WriteString("\t" + f.Name + " " + goType + " `" + tag + "`\n")
			continue
		}
		b.WriteString("\t" + f.Name + " " + goType + "\n")
	}
	if eavCfg.Enabled {
		b.WriteString("\tEAV *eav.Payload `gorm:\"-\" json:\"-\"`\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func (" + typeName + ") TableName() string {\n")
	b.WriteString("\treturn ResourceDefinition.TableName\n")
	b.WriteString("}\n")
	if eavCfg.Enabled {
		b.WriteString("\nfunc (e *" + typeName + ") EAVIdentity() (string, string) { return e.ID, e.TenantID.String() }\n")
		b.WriteString("func (e *" + typeName + ") EAVActor() string { if e.UpdatedBy != \"\" { return e.UpdatedBy }; return e.CreatedBy }\n")
		b.WriteString("func (e *" + typeName + ") EAVPayload() *eav.Payload { return e.EAV }\n")
		b.WriteString("func (e *" + typeName + ") SetEAVPayload(value *eav.Payload) { e.EAV = value }\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func isBaseModelField(name string) bool {
	switch name {
	case "CreatedAt", "UpdatedAt", "CreatedBy", "UpdatedBy":
		return true
	default:
		return false
	}
}

func entityGORMTag(f fieldInfo) string {
	parts := []string{}
	if f.Column != "" {
		parts = append(parts, "column:"+f.Column)
	}
	if f.GormPrimaryKey {
		parts = append(parts, "primaryKey")
	}
	if f.GormType != "" {
		parts = append(parts, "type:"+f.GormType)
	}
	if strings.EqualFold(f.DataType, "JSON") {
		parts = append(parts, "serializer:json")
	}
	if f.GormSize != "" {
		parts = append(parts, "size:"+f.GormSize)
	}
	if f.GormNotNull {
		parts = append(parts, "not null")
	}
	if len(f.UniqueSpecs) > 0 {
		for _, spec := range f.UniqueSpecs {
			tag := "uniqueIndex"
			if spec.Name != "" {
				tag += ":" + spec.Name
			}
			if spec.Priority > 0 {
				tag += ",priority:" + strconv.Itoa(spec.Priority)
			}
			if spec.Scope != "" {
				tag += ",scope:" + spec.Scope
			}
			if spec.Where != "" {
				tag += ",where:" + spec.Where
			}
			parts = append(parts, tag)
		}
	} else if f.Unique {
		if f.UniqueIndex != "" {
			parts = append(parts, "uniqueIndex:"+f.UniqueIndex)
		} else {
			parts = append(parts, "uniqueIndex")
		}
	}
	if len(f.IndexSpecs) > 0 {
		for _, spec := range f.IndexSpecs {
			tag := "index"
			if spec.Name != "" {
				tag += ":" + spec.Name
			}
			if spec.Priority > 0 {
				tag += ",priority:" + strconv.Itoa(spec.Priority)
			}
			if spec.Where != "" {
				tag += ",where:" + spec.Where
			}
			parts = append(parts, tag)
		}
	} else if f.Index {
		if f.IndexName != "" {
			parts = append(parts, "index:"+f.IndexName)
		} else {
			parts = append(parts, "index")
		}
	}
	if f.GormDefault != "" {
		parts = append(parts, "default:"+f.GormDefault)
	}
	if len(parts) == 0 {
		return ""
	}
	for _, check := range f.Checks {
		parts = append(parts, "check:"+check.Name+","+check.Expression)
	}
	return "gorm:" + strconv.Quote(strings.Join(parts, ";"))
}

func relationGORMTag(typeName string, f fieldInfo) string {
	if _, ok := f.TypeExpr.(*ast.ArrayType); ok {
		return "gorm:" + strconv.Quote("foreignKey:"+typeName+"ID")
	}
	return "gorm:" + strconv.Quote("foreignKey:"+f.Name+"ID")
}

func writeFieldMetaFile(dir, pkg string, fields []fieldInfo) error {
	path := filepath.Join(dir, "field_meta.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("type FieldMeta struct {\n")
	b.WriteString("\tDBColumn string `json:\"db_column\"`\n")
	b.WriteString("\tRequestable bool `json:\"requestable\"`\n")
	b.WriteString("\tResponseable bool `json:\"responseable\"`\n")
	b.WriteString("\tFilterable bool `json:\"filterable\"`\n")
	b.WriteString("\tSortable bool `json:\"sortable\"`\n")
	b.WriteString("\tPatchable bool `json:\"patchable\"`\n")
	b.WriteString("}\n\n")
	b.WriteString("var FieldMetaMap = map[DomainField]FieldMeta{\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		requestable := f.InputCreate || f.InputUpdate
		responseable := includeInResponse(f)
		filterable := !f.Sensitive && (f.Search || f.Root)
		sortable := !f.Sensitive && f.Root
		b.WriteString("\tField" + f.Name + ": {\n")
		b.WriteString("\t\tDBColumn: " + strconv.Quote(f.Column) + ",\n")
		b.WriteString("\t\tRequestable: " + strconv.FormatBool(requestable) + ",\n")
		b.WriteString("\t\tResponseable: " + strconv.FormatBool(responseable) + ",\n")
		b.WriteString("\t\tFilterable: " + strconv.FormatBool(filterable) + ",\n")
		b.WriteString("\t\tSortable: " + strconv.FormatBool(sortable) + ",\n")
		b.WriteString("\t\tPatchable: " + strconv.FormatBool(f.Patch) + ",\n")
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeTableNameFile(dir, pkg string, tableName string) error {
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("const TableName = " + strconv.Quote(tableName) + "\n")
	return os.WriteFile(filepath.Join(dir, "table_name.gen.go"), []byte(b.String()), 0o644)
}

func writeResourceDefinitionFile(dir, pkg string, typeName string, modulePath string, tableName string, fields []fieldInfo, relations []relationInfo, tenantCfg tenantInfo, softDeleteCfg softDeleteInfo, eavCfg eavInfo) error {
	path := filepath.Join(dir, "resource_definition.gen.go")
	updateFields := updateInputFields(fields, false)
	patchFields := patchInputFields(fields, updateFields)
	updatableSet := make(map[string]struct{}, len(updateFields))
	for _, f := range updateFields {
		updatableSet[f.Name] = struct{}{}
	}
	patchableSet := make(map[string]struct{}, len(patchFields))
	for _, f := range patchFields {
		patchableSet[f.Name] = struct{}{}
	}
	imports := []string{"github.com/irovee/starter-base/basemetadata"}
	importSet := map[string]struct{}{
		"github.com/irovee/starter-base/basemetadata": {},
	}
	for _, rel := range relations {
		if rel.PkgName == "" {
			continue
		}
		imp := modulePath + "/internal/domain/" + rel.PkgName
		if imp == "" {
			continue
		}
		if _, ok := importSet[imp]; ok {
			continue
		}
		importSet[imp] = struct{}{}
		imports = append(imports, imp)
	}
	sort.Strings(imports)

	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import (\n")
	for _, imp := range imports {
		b.WriteString("\t\"" + imp + "\"\n")
	}
	b.WriteString(")\n\n")

	for _, f := range fields {
		if f.Relation || len(f.EnumValues) == 0 {
			continue
		}
		enumName := typeName + f.Name + "Enum"
		b.WriteString("var " + enumName + " = basemetadata.EnumDefinition{\n")
		b.WriteString("\tName: " + strconv.Quote(typeName+f.Name) + ",\n")
		b.WriteString("\tValues: []basemetadata.EnumValue{\n")
		for _, val := range f.EnumValues {
			b.WriteString("\t\t{Value: " + strconv.Quote(val) + ", Label: " + strconv.Quote(enumLabel(val)) + "},\n")
		}
		b.WriteString("\t},\n")
		b.WriteString("}\n\n")
	}

	b.WriteString("var ResourceDefinition = buildResourceDefinition()\n\n")
	b.WriteString("func buildResourceDefinition() basemetadata.ResourceDefinition {\n")
	b.WriteString("\treturn basemetadata.ResourceDefinition{\n")
	b.WriteString("\t\tName: " + strconv.Quote(typeName) + ",\n")
	b.WriteString("\t\tTableName: TableName,\n")
	b.WriteString("\t\tPrimaryKey: \"id\",\n")
	b.WriteString("\t\tFields: map[string]basemetadata.FieldDefinition{\n")
	for _, f := range fields {
		if f.Relation {
			continue
		}
		_, updatable := updatableSet[f.Name]
		_, patchable := patchableSet[f.Name]
		requestable := f.InputCreate || updatable || patchable
		responseable := includeInResponse(f)
		filterable := !f.Sensitive && (f.Search || f.Root)
		sortable := !f.Sensitive && f.Root
		selectable := !f.Sensitive && responseable
		required := bindingHasRule(f.BindingRules, "required")
		b.WriteString("\t\t\t" + strconv.Quote(f.API) + ": {\n")
		b.WriteString("\t\t\t\tName: " + strconv.Quote(f.Name) + ",\n")
		b.WriteString("\t\t\t\tJSONName: " + strconv.Quote(f.API) + ",\n")
		b.WriteString("\t\t\t\tDBColumn: " + strconv.Quote(f.Column) + ",\n")
		b.WriteString("\t\t\t\tDataType: " + metadataFieldTypeExpr(f) + ",\n")
		b.WriteString("\t\t\t\tGoType: " + strconv.Quote(fieldGoType(f)) + ",\n")
		b.WriteString("\t\t\t\tNullable: " + strconv.FormatBool(strings.HasPrefix(fieldGoType(f), "*")) + ",\n")
		b.WriteString("\t\t\t\tRequestable: " + strconv.FormatBool(requestable) + ",\n")
		b.WriteString("\t\t\t\tResponseable: " + strconv.FormatBool(responseable) + ",\n")
		b.WriteString("\t\t\t\tCreatable: " + strconv.FormatBool(f.InputCreate) + ",\n")
		b.WriteString("\t\t\t\tUpdatable: " + strconv.FormatBool(updatable) + ",\n")
		b.WriteString("\t\t\t\tPatchable: " + strconv.FormatBool(patchable) + ",\n")
		b.WriteString("\t\t\t\tFilterable: " + strconv.FormatBool(filterable) + ",\n")
		b.WriteString("\t\t\t\tSortable: " + strconv.FormatBool(sortable) + ",\n")
		b.WriteString("\t\t\t\tSelectable: " + strconv.FormatBool(selectable) + ",\n")
		b.WriteString("\t\t\t\tRequired: " + strconv.FormatBool(required) + ",\n")
		b.WriteString("\t\t\t\tDefault: " + strconv.FormatBool(f.GormDefault != "") + ",\n")
		b.WriteString("\t\t\t\tSensitive: " + strconv.FormatBool(f.Sensitive) + ",\n")
		if len(f.EnumValues) > 0 {
			b.WriteString("\t\t\t\tEnum: &" + typeName + f.Name + "Enum,\n")
		}
		if rules := validationRulesExpr(f); rules != "" {
			b.WriteString("\t\t\t\tValidation: " + rules + ",\n")
		}
		b.WriteString("\t\t\t},\n")
	}
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tRelationships: map[string]basemetadata.RelationshipDefinition{\n")
	for _, rel := range relations {
		joinParent, joinRemote := defaultJoinColumns(tableName, typeName, rel)
		targetColumn := joinRemote
		if !strings.Contains(targetColumn, ".") && rel.JoinTable != "" {
			targetColumn = rel.JoinTable + " + \".\" + " + strconv.Quote(columnName(joinRemote))
		}
		b.WriteString("\t\t\tRelation" + toCamel(rel.Alias) + ": {\n")
		b.WriteString("\t\t\t\tName: Relation" + toCamel(rel.Alias) + ",\n")
		b.WriteString("\t\t\t\tTargetResource: " + strconv.Quote(rel.TypeName) + ",\n")
		b.WriteString("\t\t\t\tRelationType: " + relationTypeExpr(rel) + ",\n")
		b.WriteString("\t\t\t\tJoinType: basemetadata.LEFT,\n")
		b.WriteString("\t\t\t\tJoinConfig: basemetadata.JoinConfig{\n")
		b.WriteString("\t\t\t\t\tSourceColumn: " + strconv.Quote(joinParent) + ",\n")
		if strings.Contains(targetColumn, "+") {
			b.WriteString("\t\t\t\t\tTargetColumn: " + targetColumn + ",\n")
		} else {
			b.WriteString("\t\t\t\t\tTargetColumn: " + strconv.Quote(targetColumn) + ",\n")
		}
		if rel.JoinTable != "" {
			b.WriteString("\t\t\t\t\tJoinTable: " + rel.JoinTable + ",\n")
		}
		if rel.Kind == "many_to_many" {
			b.WriteString("\t\t\t\t\tJoinTableSourceColumn: " + strconv.Quote(joinParent) + ",\n")
			b.WriteString("\t\t\t\t\tJoinTableTargetColumn: " + strconv.Quote(joinRemote) + ",\n")
		}
		b.WriteString("\t\t\t\t},\n")
		b.WriteString("\t\t\t\tSelectable: true,\n")
		b.WriteString("\t\t\t\tFilterable: true,\n")
		b.WriteString("\t\t\t\tSortable: true,\n")
		b.WriteString("\t\t\t},\n")
	}
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tAllowedPaths: buildAllowedPaths(),\n")
	if tenantCfg.Enabled {
		b.WriteString("\t\tTenant: &basemetadata.TenantDefinition{\n")
		b.WriteString("\t\t\tEnabled: true,\n")
		b.WriteString("\t\t\tColumn: " + strconv.Quote(tenantCfg.Column) + ",\n")
		b.WriteString("\t\t\tRequired: " + strconv.FormatBool(tenantCfg.Required) + ",\n")
		b.WriteString("\t\t\tAllowGlobal: " + strconv.FormatBool(tenantCfg.AllowGlobal) + ",\n")
		b.WriteString("\t\t\tHeader: " + strconv.Quote(tenantCfg.Header) + ",\n")
		if tenantCfg.FieldName != "" {
			b.WriteString("\t\t\tFieldName: " + strconv.Quote(tenantCfg.FieldName) + ",\n")
		}
		b.WriteString("\t\t},\n")
	}
	if softDeleteCfg.Enabled {
		b.WriteString("\t\tSoftDelete: &basemetadata.SoftDeleteDefinition{\n")
		b.WriteString("\t\t\tEnabled: true,\n")
		b.WriteString("\t\t\tColumn: " + strconv.Quote(softDeleteCfg.Column) + ",\n")
		b.WriteString("\t\t\tMode: " + strconv.Quote(softDeleteCfg.Mode) + ",\n")
		b.WriteString("\t\t\tIncludeParam: " + strconv.Quote(softDeleteCfg.IncludeParam) + ",\n")
		b.WriteString("\t\t},\n")
	}
	if eavCfg.Enabled {
		entityName := eavCfg.EntityName
		if entityName == "" {
			entityName = tableName
		}
		b.WriteString("\t\tEAV: &basemetadata.EAVDefinition{\n")
		b.WriteString("\t\t\tEnabled: true,\n")
		b.WriteString("\t\t\tEntityName: " + strconv.Quote(entityName) + ",\n")
		if eavCfg.IdentityColumn != "" {
			b.WriteString("\t\t\tIdentityColumn: " + strconv.Quote(eavCfg.IdentityColumn) + ",\n")
		}
		if eavCfg.IdentifierSQLType != "" {
			b.WriteString("\t\t\tIdentifierSQLType: " + strconv.Quote(eavCfg.IdentifierSQLType) + ",\n")
		}
		if eavCfg.ActorSQLType != "" {
			b.WriteString("\t\t\tActorSQLType: " + strconv.Quote(eavCfg.ActorSQLType) + ",\n")
		}
		b.WriteString("\t\t\tIncludeEntityType: " + strconv.FormatBool(eavCfg.IncludeEntityType) + ",\n")
		b.WriteString("\t\t\tEnableSubmissions: " + strconv.FormatBool(eavCfg.EnableSubmissions) + ",\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t}\n")
	b.WriteString("}\n\n")

	b.WriteString("func buildAllowedPaths() map[string]basemetadata.PathDefinition {\n")
	b.WriteString("\tpaths := map[string]basemetadata.PathDefinition{}\n")
	for _, rel := range relations {
		key := "Relation" + toCamel(rel.Alias)
		b.WriteString("\tpaths[" + key + "] = basemetadata.PathDefinition{Path: " + key + ", Selectable: true, Filterable: true, Sortable: true}\n")
		if rel.PkgName != "" {
			b.WriteString("\tfor childPath, def := range " + rel.PkgName + ".ResourceDefinition.AllowedPaths {\n")
			b.WriteString("\t\tpath := " + key + " + \".\" + childPath\n")
			b.WriteString("\t\tpaths[path] = basemetadata.PathDefinition{Path: path, Selectable: def.Selectable, Filterable: def.Filterable, Sortable: def.Sortable}\n")
			b.WriteString("\t}\n")
		}
	}
	b.WriteString("\treturn paths\n")
	b.WriteString("}\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeResourceRegistryFile(dir, pkg string) error {
	path := filepath.Join(dir, "resource_registry.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import \"github.com/irovee/starter-base/basemetadata\"\n\n")
	b.WriteString("var Registry = basemetadata.MustRegistry(ResourceDefinition)\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeResourceDefinitionTestFile(dir, pkg string) error {
	path := filepath.Join(dir, "resource_definition.gen_test.go")
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import (\n")
	b.WriteString("\t\"testing\"\n\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basemetadata\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/querytest\"\n")
	b.WriteString(")\n\n")
	b.WriteString("func TestResourceDefinitionIsValid(t *testing.T) {\n")
	b.WriteString("\tif err := basemetadata.ValidateResourceDefinition(ResourceDefinition); err != nil {\n")
	b.WriteString("\t\tt.Fatalf(\"resource definition is invalid: %v\", err)\n")
	b.WriteString("\t}\n")
	b.WriteString("\tif err := basemetadata.ValidateTenantIsolation(ResourceDefinition); err != nil {\n")
	b.WriteString("\t\tt.Fatalf(\"resource tenant isolation is invalid: %v\", err)\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	b.WriteString("\n")
	b.WriteString("func TestResourceQueryContract(t *testing.T) {\n")
	b.WriteString("\tfilterField := firstFilterableField(ResourceDefinition)\n")
	b.WriteString("\tquerytest.AssertListContract[FilterField](t, querytest.ListContract[FilterField]{\n")
	b.WriteString("\t\tOptions: query.ParseOptions[FilterField]{\n")
	b.WriteString("\t\t\tRootFilterResolver: query.RootFilterResolverFromMap(basemetadata.FilterableFieldMap[FilterField](ResourceDefinition)),\n")
	b.WriteString("\t\t\tRootSortResolver: query.RootFilterResolverFromMap(basemetadata.SortableFieldMap[FilterField](ResourceDefinition)),\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tSelectField: firstSelectableField(ResourceDefinition),\n")
	b.WriteString("\t\tIncludePath: firstIncludedPath(ResourceDefinition),\n")
	b.WriteString("\t\tSimpleFilter: filterExpression(filterField),\n")
	b.WriteString("\t\tAdvancedFilter: advancedFilterExpression(filterField),\n")
	b.WriteString("\t\tSortField: firstSortableField(ResourceDefinition),\n")
	b.WriteString("\t})\n")
	b.WriteString("}\n\n")
	b.WriteString("func firstSelectableField(def basemetadata.ResourceDefinition) string {\n")
	b.WriteString("\tfields := basemetadata.SelectableFieldNames(def)\n")
	b.WriteString("\tif len(fields) == 0 {\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn fields[0]\n")
	b.WriteString("}\n\n")
	b.WriteString("func firstFilterableField(def basemetadata.ResourceDefinition) string {\n")
	b.WriteString("\tfields := basemetadata.FilterableFieldNames(def)\n")
	b.WriteString("\tif len(fields) == 0 {\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn fields[0]\n")
	b.WriteString("}\n\n")
	b.WriteString("func firstSortableField(def basemetadata.ResourceDefinition) string {\n")
	b.WriteString("\tfields := basemetadata.SortableFieldNames(def)\n")
	b.WriteString("\tif len(fields) == 0 {\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn fields[0]\n")
	b.WriteString("}\n\n")
	b.WriteString("func firstIncludedPath(def basemetadata.ResourceDefinition) string {\n")
	b.WriteString("\tpaths := basemetadata.IncludePathNames(def)\n")
	b.WriteString("\tfor _, path := range paths {\n")
	b.WriteString("\t\tif path != \"\" {\n")
	b.WriteString("\t\t\treturn path\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn \"\"\n")
	b.WriteString("}\n\n")
	b.WriteString("func filterExpression(field string) string {\n")
	b.WriteString("\tif field == \"\" {\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn field + \":eq:test\"\n")
	b.WriteString("}\n\n")
	b.WriteString("func advancedFilterExpression(field string) string {\n")
	b.WriteString("\tif field == \"\" {\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn field + \"='test'\"\n")
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func bindingHasRule(binding string, rule string) bool {
	if binding == "" {
		return false
	}
	for _, part := range strings.Split(binding, ",") {
		part = strings.TrimSpace(part)
		if part == rule || strings.HasPrefix(part, rule+"=") {
			return true
		}
	}
	return false
}

func validationRulesExpr(f fieldInfo) string {
	rules := parseValidationRules(f.BindingRules)
	if len(rules) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[]basemetadata.ValidationRule{")
	for i, rule := range rules {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{Type: " + strconv.Quote(rule.Type))
		if rule.Value != "" {
			b.WriteString(", Value: " + rule.Value)
		}
		b.WriteString("}")
	}
	b.WriteString("}")
	return b.String()
}

func parseValidationRules(binding string) []validationRuleSpec {
	if binding == "" {
		return nil
	}
	out := make([]validationRuleSpec, 0)
	for _, part := range strings.Split(binding, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch {
		case part == "required":
			out = append(out, validationRuleSpec{Type: "required"})
		case part == "email":
			out = append(out, validationRuleSpec{Type: "email"})
		case strings.HasPrefix(part, "max="):
			out = append(out, validationRuleSpec{Type: "maxLength", Value: strings.TrimPrefix(part, "max=")})
		case strings.HasPrefix(part, "min="):
			out = append(out, validationRuleSpec{Type: "minLength", Value: strings.TrimPrefix(part, "min=")})
		case strings.HasPrefix(part, "oneof="):
			values := splitCSV(strings.ReplaceAll(strings.TrimPrefix(part, "oneof="), " ", ","))
			var quoted []string
			for _, v := range values {
				quoted = append(quoted, strconv.Quote(v))
			}
			out = append(out, validationRuleSpec{Type: "oneOf", Value: "[]string{" + strings.Join(quoted, ", ") + "}"})
		}
	}
	return out
}

func metadataFieldTypeExpr(f fieldInfo) string {
	if f.DataType != "" {
		return "basemetadata." + f.DataType
	}
	switch {
	case len(f.EnumValues) > 0:
		return "basemetadata.ENUM"
	case fieldIsBool(f):
		return "basemetadata.BOOLEAN"
	case fieldIsTime(f):
		return "basemetadata.DATETIME"
	}
	expr := strings.TrimPrefix(fieldGoType(f), "*")
	switch expr {
	case "string":
		return "basemetadata.STRING"
	case "int", "int8", "int16", "int32":
		return "basemetadata.INTEGER"
	case "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		return "basemetadata.LONG"
	case "float32", "float64", "decimal.Decimal":
		return "basemetadata.DECIMAL"
	case "map[string]any", "json.RawMessage", "[]string":
		return "basemetadata.JSON"
	case "pgvector.Vector":
		return "basemetadata.VECTOR"
	default:
		return "basemetadata.STRING"
	}
}

func relationTypeExpr(rel relationInfo) string {
	switch rel.Kind {
	case "has_one":
		return "basemetadata.ONE_TO_ONE"
	case "many_to_many":
		return "basemetadata.MANY_TO_MANY"
	case "belongs_to":
		return "basemetadata.MANY_TO_ONE"
	default:
		return "basemetadata.ONE_TO_MANY"
	}
}

func enumLabel(val string) string {
	parts := strings.Split(strings.ToLower(val), "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func writeHeader(b *strings.Builder, pkg string) {
	b.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	b.WriteString("// Generator: monkgen base.v1\n")
	b.WriteString("package " + pkg + "\n\n")
}

func writeSortedImportBlock(b *strings.Builder, imports map[string]struct{}) {
	if len(imports) == 0 {
		return
	}
	ordered := make([]string, 0, len(imports))
	for imp := range imports {
		ordered = append(ordered, imp)
	}
	sort.Strings(ordered)
	b.WriteString("import (\n")
	for _, imp := range ordered {
		b.WriteString("\t\"" + imp + "\"\n")
	}
	b.WriteString(")\n\n")
}
