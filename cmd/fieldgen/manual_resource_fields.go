package main

import (
	"go/ast"
	"go/parser"
	"sort"
)

func fieldsFromManualDefinitions(defs map[string]manualFieldDefinition) []fieldInfo {
	items := make([]manualFieldDefinition, 0, len(defs))
	for _, def := range defs {
		items = append(items, def)
	}
	sort.SliceStable(items, func(i, j int) bool {
		left := fieldOrder(items[i].Name)
		right := fieldOrder(items[j].Name)
		if left != right {
			return left < right
		}
		return items[i].Name < items[j].Name
	})
	fields := make([]fieldInfo, 0, len(items))
	for _, def := range items {
		goType := def.GoType
		if goType == "" {
			goType = defaultGoTypeForMetadataType(def.DataType, def.Nullable)
		}
		api := def.JSONName
		if api == "" {
			api = def.DBColumn
		}
		if api == "" {
			api = toSnake(def.Name)
		}
		column := def.DBColumn
		if column == "" {
			column = api
		}
		info := fieldInfo{
			Name:           def.Name,
			Column:         column,
			API:            api,
			DataType:       def.DataType,
			GoType:         goType,
			TypeExpr:       mustParseTypeExpr(goType),
			NullableSet:    def.NullableSet,
			Nullable:       def.Nullable,
			Search:         def.Filterable,
			Root:           def.Filterable || def.Sortable,
			Patch:          def.Patchable,
			InputCreate:    def.Creatable,
			InputUpdate:    def.Updatable,
			Sensitive:      def.Sensitive,
			RespSet:        true,
			Resp:           def.Responseable,
			RequiredSet:    true,
			Required:       def.Required,
			GormNotNull:    def.Required,
			GormPrimaryKey: column == "id",
			Vector:         def.Vector,
		}
		if def.GORMOptions != "" {
			attrs := parseGormAttrs(def.GORMOptions)
			info.GormType = attrs.Type
			info.GormSize = attrs.Size
			info.GormNotNull = attrs.NotNull
			info.GormPrimaryKey = attrs.PrimaryKey
			info.GormDefault = attrs.Default
			info.Checks = attrs.Checks
			info.Index = attrs.Index
			info.IndexName = attrs.IndexName
			info.IndexPriority = attrs.IndexPriority
			info.IndexSpecs = attrs.IndexSpecs
			info.UniqueIndex = attrs.UniqueIndex
			info.UniquePriority = attrs.UniquePriority
			info.UniqueSpecs = attrs.UniqueSpecs
			info.Unique = attrs.Unique
			info.FKTable = attrs.FKTable
			info.FKColumn = attrs.FKColumn
			info.FKOnDelete = attrs.FKOnDelete
			info.FKOnUpdate = attrs.FKOnUpdate
		}
		fields = append(fields, info)
	}
	return fields
}

func relationFieldsFromManualDefinitions(defs map[string]manualRelationshipDefinition) []fieldInfo {
	items := make([]manualRelationshipDefinition, 0, len(defs))
	for _, def := range defs {
		items = append(items, def)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	fields := make([]fieldInfo, 0, len(items))
	for _, def := range items {
		if def.FieldName == "" || def.TargetPackage == "" || def.TargetResource == "" {
			continue
		}
		typeExpr := relationFieldTypeExpr(def.TargetPackage, def.TargetResource, def.Collection)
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

func fieldOrder(name string) int {
	switch name {
	case "CreatedAt":
		return 10
	case "UpdatedAt":
		return 20
	case "CreatedBy":
		return 30
	case "UpdatedBy":
		return 40
	case "ID":
		return 50
	default:
		return 1000
	}
}

func mustParseTypeExpr(goType string) ast.Expr {
	if goType == "" {
		goType = "string"
	}
	expr, err := parser.ParseExpr(goType)
	if err != nil {
		return ast.NewIdent("string")
	}
	return expr
}

func relationFieldTypeExpr(pkg string, typeName string, collection bool) ast.Expr {
	selector := &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(typeName)}
	if collection {
		return &ast.ArrayType{Elt: selector}
	}
	return selector
}
