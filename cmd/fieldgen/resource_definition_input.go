package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func runResourceDefinitionFieldgen(opts fieldgenOptions) error {
	input, err := loadResourceDefinitionInput(opts.ResourceJSON)
	if err != nil {
		return err
	}
	resource := input.Resource
	if strings.TrimSpace(resource.Name) == "" {
		return fmt.Errorf("resource definition name is required")
	}
	if opts.TypeName == "" {
		opts.TypeName = resource.Name
	}
	if strings.TrimSpace(resource.TableName) == "" {
		return fmt.Errorf("%s resource definition table name is required", opts.TypeName)
	}
	if opts.OutDir == "" || opts.OutDir == "." {
		opts.OutDir = filepath.Join("internal", "domain", packageNameForResource(resource.Name))
	}
	pkg := input.PackageName
	if pkg == "" {
		pkg = filepath.Base(opts.OutDir)
	}
	modulePath := input.ModulePath
	moduleRoot := ""
	if modulePath == "" {
		var err error
		modulePath, moduleRoot, err = findModule(opts.OutDir)
		if err != nil {
			return err
		}
	} else {
		_, moduleRoot, err = findModule(opts.OutDir)
		if err != nil {
			return err
		}
	}

	fields, err := fieldsFromResourceDefinition(resource)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		return fmt.Errorf("no fields found for resource %s", resource.Name)
	}
	fields, err = applyQueryWorkloadIndexes(resource, fields)
	if err != nil {
		return err
	}
	relations := relationsFromResourceDefinition(resource)
	fields = append(fields, relationFieldsFromResourceDefinition(resource.Relationships)...)
	tenantCfg := tenantFromResourceDefinition(resource)
	fields, err = normalizeTenantIdentityField(fields, tenantCfg)
	if err != nil {
		return err
	}
	softDeleteCfg := softDeleteFromResourceDefinition(resource)
	paginationCfg := paginationFromResourceDefinition(resource)
	eav := eavFromResourceDefinition(resource)

	if !opts.DTOOnly {
		if err := ensureDir(opts.OutDir); err != nil {
			return err
		}
		if err := writeEntityFile(opts.OutDir, pkg, opts.TypeName, modulePath, fields, eav); err != nil {
			return err
		}
		if err := writeFieldFile(opts.OutDir, pkg, fields); err != nil {
			return err
		}
		if err := writeFieldMetaFile(opts.OutDir, pkg, fields); err != nil {
			return err
		}
		if err := writeFilterFieldFile(opts.OutDir, pkg, fields); err != nil {
			return err
		}
		if err := writeRootFieldsFile(opts.OutDir, pkg, fields); err != nil {
			return err
		}
		if err := writePatchFieldsFile(opts.OutDir, pkg, fields); err != nil {
			return err
		}
		if err := writeRepositoryFile(opts.OutDir, pkg, opts.TypeName, "ResourceDefinition.TableName", fields); err != nil {
			return err
		}
		if err := writeRepositorySpecTestFile(opts.OutDir, pkg); err != nil {
			return err
		}
		if err := writeRelationsFile(opts.OutDir, pkg, opts.TypeName, modulePath, resource.TableName, relations); err != nil {
			return err
		}
		if err := writePaginationFile(opts.OutDir, pkg, paginationCfg); err != nil {
			return err
		}
		if err := writeTenantFile(opts.OutDir, pkg, opts.TypeName, tenantCfg); err != nil {
			return err
		}
		if err := writeSoftDeleteFile(opts.OutDir, pkg, softDeleteCfg); err != nil {
			return err
		}
		if err := writeResourceDefinitionTestFile(opts.OutDir, pkg); err != nil {
			return err
		}
		if err := writeResourceRegistryFile(opts.OutDir, pkg); err != nil {
			return err
		}
		if err := writeMapperFile(opts.OutDir, pkg, opts.TypeName, opts.DTOImport, modulePath, fields, tenantCfg, opts.UpdateDTO, eav); err != nil {
			return err
		}
	}
	if opts.DTOOut != "" {
		if err := ensureDir(opts.DTOOut); err != nil {
			return err
		}
		if err := writeDTORequestFile(opts.DTOOut, opts.TypeName, fields, tenantCfg, opts.UpdateDTO, eav); err != nil {
			return err
		}
		if err := writeDTOResponseFile(opts.DTOOut, opts.TypeName, fields, eav); err != nil {
			return err
		}
	}
	if opts.MigrateOut != "" {
		if err := ensureDir(opts.MigrateOut); err != nil {
			return err
		}
		if err := writeMigrationFiles(opts.MigrateOut, opts.TypeName, resource.TableName, fields, eav); err != nil {
			return err
		}
	}
	if opts.Scaffold {
		if err := writeScaffolds(moduleRoot, modulePath, pkg, opts.TypeName, fields, opts.UpdateDTO, eav); err != nil {
			return err
		}
	}
	return nil
}

func normalizeTenantIdentityField(fields []fieldInfo, tenantCfg tenantInfo) ([]fieldInfo, error) {
	if !tenantCfg.Enabled || tenantCfg.FieldName == "" {
		return fields, nil
	}
	for index := range fields {
		if fields[index].Name != tenantCfg.FieldName {
			continue
		}
		goType := "tenant.ID"
		if !tenantCfg.Required && tenantCfg.AllowGlobal {
			goType = "*tenant.ID"
		}
		typeExpr, err := parseGoTypeExpr(goType)
		if err != nil {
			return nil, err
		}
		fields[index].GoType = goType
		fields[index].TypeExpr = typeExpr
		fields[index].Nullable = !tenantCfg.Required && tenantCfg.AllowGlobal
		fields[index].NullableSet = true
		return fields, nil
	}
	return nil, fmt.Errorf("tenant field %s is not declared", tenantCfg.FieldName)
}

func applyQueryWorkloadIndexes(resource metadataResourceDefinition, fields []fieldInfo) ([]fieldInfo, error) {
	positions := make(map[string]int, len(fields))
	for index := range fields {
		positions[fields[index].Column] = index
	}
	for _, workload := range resource.QueryWorkloads {
		if workload.Index == nil {
			continue
		}
		if strings.TrimSpace(workload.Index.Method) != "" && !strings.EqualFold(workload.Index.Method, "btree") {
			return nil, fmt.Errorf("query workload %s index method %q is not supported by fieldgen", workload.Name, workload.Index.Method)
		}
		for priority, column := range workload.Index.Columns {
			position, ok := positions[column.Field]
			if !ok {
				return nil, fmt.Errorf("query workload %s index references unknown field %s", workload.Name, column.Field)
			}
			spec := indexSpec{Name: workload.Index.Name, Priority: priority + 1, Where: workload.Index.Predicate, Direction: strings.ToUpper(strings.TrimSpace(column.Direction))}
			if workload.Index.Unique {
				fields[position].UniqueSpecs = append(fields[position].UniqueSpecs, spec)
			} else {
				fields[position].Index = true
				fields[position].IndexSpecs = append(fields[position].IndexSpecs, spec)
			}
		}
	}
	return fields, nil
}

func loadResourceDefinitionInput(path string) (resourceDefinitionInput, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return resourceDefinitionInput{}, err
	}
	var input resourceDefinitionInput
	if err := json.Unmarshal(data, &input); err != nil {
		return resourceDefinitionInput{}, err
	}
	return input, nil
}

func writeResourceDefinitionJSONFile(dir, pkg string, resource metadataResourceDefinition) error {
	path := filepath.Join(dir, "resource_definition.gen.go")
	data, err := json.MarshalIndent(resource, "", "  ")
	if err != nil {
		return err
	}
	var b strings.Builder
	writeHeader(&b, pkg)
	b.WriteString("import (\n")
	b.WriteString("\t\"encoding/json\"\n\n")
	b.WriteString("\t\"github.com/irovee/starter-base/basemetadata\"\n")
	b.WriteString(")\n\n")
	b.WriteString("var ResourceDefinition = buildResourceDefinition()\n\n")
	b.WriteString("func buildResourceDefinition() metadata.ResourceDefinition {\n")
	b.WriteString("\tvar def metadata.ResourceDefinition\n")
	b.WriteString("\tif err := json.Unmarshal([]byte(resourceDefinitionJSON), &def); err != nil {\n")
	b.WriteString("\t\tpanic(err)\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn def\n")
	b.WriteString("}\n\n")
	b.WriteString("const resourceDefinitionJSON = " + strconv.Quote(string(data)) + "\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func fieldsFromResourceDefinition(resource metadataResourceDefinition) ([]fieldInfo, error) {
	keys := make([]string, 0, len(resource.Fields))
	for key := range resource.Fields {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return fieldSortRank(keys[i]) < fieldSortRank(keys[j]) ||
			fieldSortRank(keys[i]) == fieldSortRank(keys[j]) && keys[i] < keys[j]
	})
	fields := make([]fieldInfo, 0, len(keys))
	for _, key := range keys {
		def := resource.Fields[key]
		field, err := fieldInfoFromResourceField(def)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", resource.Name, key, err)
		}
		if resource.IndexPolicy == "workload" {
			field = applyWorkloadIndexPolicy(field)
		}
		fields = append(fields, field)
	}
	return fields, nil
}

func applyWorkloadIndexPolicy(field fieldInfo) fieldInfo {
	if field.Column == "tenant_id" {
		return field
	}
	kept := field.IndexSpecs[:0]
	for _, spec := range field.IndexSpecs {
		if strings.TrimSpace(spec.Name) != "" {
			kept = append(kept, spec)
		}
	}
	field.IndexSpecs = kept
	field.Index = len(kept) > 0
	if !field.Index {
		field.IndexName = ""
		field.IndexPriority = 0
	}
	return field
}

func relationFieldsFromResourceDefinition(defs map[string]metadataRelationshipDefinition) []fieldInfo {
	items := make([]metadataRelationshipDefinition, 0, len(defs))
	for _, def := range defs {
		items = append(items, def)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	fields := make([]fieldInfo, 0, len(items))
	for _, def := range items {
		if def.FieldName == "" || def.TargetPackage == "" || def.TargetResource == "" {
			continue
		}
		typeExpr, err := parseGoTypeExpr(relationGoType(def.TargetPackage, def.TargetResource, def.Collection))
		if err != nil {
			continue
		}
		fields = append(fields, fieldInfo{
			Name:     def.FieldName,
			API:      def.Name,
			Relation: true,
			MapFunc:  def.ResponseMapper,
			TypeExpr: typeExpr,
			RespSet:  true,
			Resp:     true,
		})
	}
	return fields
}

func relationsFromResourceDefinition(resource metadataResourceDefinition) []relationInfo {
	keys := make([]string, 0, len(resource.Relationships))
	for key := range resource.Relationships {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	relations := make([]relationInfo, 0, len(keys))
	for _, key := range keys {
		def := resource.Relationships[key]
		if def.Name == "" {
			def.Name = key
		}
		if def.FieldName == "" || def.TargetPackage == "" || def.TargetResource == "" {
			continue
		}
		relations = append(relations, relationInfo{
			FieldName:     def.FieldName,
			Alias:         def.Name,
			Kind:          relationKindFromMetadata(def.RelationType, def.Collection),
			JoinTable:     def.TargetPackage + ".TableName",
			JoinAlias:     def.FieldName,
			JoinParent:    def.JoinConfig.SourceColumn,
			JoinRemote:    def.JoinConfig.TargetColumn,
			PkgName:       def.TargetPackage,
			TypeName:      def.TargetResource,
			IsSlice:       def.Collection,
			SelectAll:     def.Selectable,
			SelectColumns: nil,
		})
	}
	return relations
}

func fieldInfoFromResourceField(def metadataFieldDefinition) (fieldInfo, error) {
	goType := def.GoType
	if goType == "" {
		goType = defaultGoTypeForMetadataType(def.DataType, def.Nullable)
	}
	typeExpr, err := parseGoTypeExpr(goType)
	if err != nil {
		return fieldInfo{}, err
	}
	attrs := parseGormAttrs(def.GORMOptions)
	if err := validateIntegrityAttrs(attrs); err != nil {
		return fieldInfo{}, fmt.Errorf("field %s: %w", def.Name, err)
	}
	enumValues := make([]string, 0)
	if def.Enum != nil {
		for _, value := range def.Enum.Values {
			if strings.TrimSpace(value.Value) != "" {
				enumValues = append(enumValues, value.Value)
			}
		}
	}
	bindingRules := ""
	if len(enumValues) > 0 {
		bindingRules = "oneof=" + strings.Join(enumValues, " ")
	}
	return fieldInfo{
		Name:           def.Name,
		Column:         def.DBColumn,
		API:            def.JSONName,
		DataType:       def.DataType,
		GoType:         goType,
		Nullable:       def.Nullable,
		NullableSet:    true,
		EnumValues:     enumValues,
		BindingRules:   bindingRules,
		Required:       def.Required,
		RequiredSet:    true,
		Search:         def.Filterable,
		Root:           def.Filterable || def.Sortable,
		Patch:          def.Patchable,
		InputCreate:    def.Creatable,
		InputUpdate:    def.Updatable,
		Sensitive:      def.Sensitive,
		Resp:           def.Responseable,
		RespSet:        true,
		TypeExpr:       typeExpr,
		GormType:       attrs.Type,
		GormSize:       attrs.Size,
		GormNotNull:    attrs.NotNull,
		GormPrimaryKey: attrs.PrimaryKey,
		GormDefault:    attrs.Default,
		Checks:         attrs.Checks,
		Index:          attrs.Index,
		IndexName:      attrs.IndexName,
		IndexPriority:  attrs.IndexPriority,
		IndexSpecs:     attrs.IndexSpecs,
		UniqueIndex:    attrs.UniqueIndex,
		UniquePriority: attrs.UniquePriority,
		UniqueSpecs:    attrs.UniqueSpecs,
		Unique:         attrs.Unique,
		FKTable:        attrs.FKTable,
		FKColumn:       attrs.FKColumn,
		FKColumns:      attrs.FKLocalColumns,
		FKRefColumns:   attrs.FKColumns,
		FKOnDelete:     attrs.FKOnDelete,
		FKOnUpdate:     attrs.FKOnUpdate,
		Vector:         def.Vector,
	}, nil
}

func parseGoTypeExpr(goType string) (ast.Expr, error) {
	expr, err := parser.ParseExpr(goType)
	if err != nil {
		return nil, fmt.Errorf("parse go type %q: %w", goType, err)
	}
	return expr, nil
}

func tenantFromResourceDefinition(resource metadataResourceDefinition) tenantInfo {
	if resource.Tenant == nil {
		return tenantInfo{Column: "tenant_id", Header: "X-TENANT-ID"}
	}
	return tenantInfo{
		Enabled:     resource.Tenant.Enabled,
		Column:      resource.Tenant.Column,
		Required:    resource.Tenant.Required,
		AllowGlobal: resource.Tenant.AllowGlobal,
		Header:      resource.Tenant.Header,
		FieldName:   resource.Tenant.FieldName,
	}
}

func softDeleteFromResourceDefinition(resource metadataResourceDefinition) softDeleteInfo {
	if resource.SoftDelete == nil {
		return softDeleteInfo{Column: "deleted_at", Mode: "timestamp", IncludeParam: "include_deleted"}
	}
	return softDeleteInfo{
		Enabled:      resource.SoftDelete.Enabled,
		Column:       resource.SoftDelete.Column,
		Mode:         resource.SoftDelete.Mode,
		IncludeParam: resource.SoftDelete.IncludeParam,
	}
}

func paginationFromResourceDefinition(resource metadataResourceDefinition) paginationInfo {
	if resource.Pagination == nil {
		return paginationInfo{Mode: "cursor", CursorCol: "id"}
	}
	return paginationInfo{
		Mode:       resource.Pagination.Mode,
		CursorCol:  resource.Pagination.CursorCol,
		CursorDesc: resource.Pagination.CursorDesc,
	}
}

func eavFromResourceDefinition(resource metadataResourceDefinition) eavInfo {
	if resource.EAV == nil {
		return eavInfo{}
	}
	identityColumn := resource.EAV.IdentityColumn
	if identityColumn == "" {
		identityColumn = "entity_id"
	}
	return eavInfo{
		Enabled:           resource.EAV.Enabled,
		EntityName:        resource.EAV.EntityName,
		IdentityColumn:    identityColumn,
		IdentifierSQLType: resource.EAV.IdentifierSQLType,
		ActorSQLType:      resource.EAV.ActorSQLType,
		IncludeEntityType: resource.EAV.IncludeEntityType,
		EnableSubmissions: resource.EAV.EnableSubmissions,
	}
}

func fieldSortRank(key string) int {
	switch key {
	case "id":
		return 0
	case "tenant_id":
		return 1
	case "created_at":
		return 1000
	case "updated_at":
		return 1001
	case "created_by":
		return 1002
	case "updated_by":
		return 1003
	case "deleted_at":
		return 1004
	default:
		return 100
	}
}

func packageNameForResource(resource string) string {
	return strings.ToLower(resource)
}

func relationGoType(pkg string, typeName string, collection bool) string {
	if collection {
		return "[]" + pkg + "." + typeName
	}
	return pkg + "." + typeName
}

func relationKindFromMetadata(relationType string, collection bool) string {
	switch relationType {
	case "ONE_TO_ONE":
		return "has_one"
	case "MANY_TO_ONE":
		return "belongs_to"
	case "MANY_TO_MANY":
		return "many_to_many"
	case "ONE_TO_MANY":
		return "has_many"
	}
	if collection {
		return "has_many"
	}
	return "belongs_to"
}
