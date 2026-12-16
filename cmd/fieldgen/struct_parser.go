package main

import (
	"go/ast"
	"strings"
)

func parseStructFields(st *ast.StructType) ([]fieldInfo, []relationInfo) {
	var out []fieldInfo
	var relations []relationInfo
	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			if isBaseModel(field.Type) {
				out = append(out, baseModelFields()...)
			}
			continue
		}
		name := field.Names[0].Name
		tag := parseTag(field.Tag)
		api := tag.Get("api")
		relTag := tag.Get("rel")
		mapFunc := tag.Get("map")
		if api == "-" {
			continue
		}
		if tag.Get("gorm") == "-" {
			continue
		}
		if isArrayType(field.Type) && relTag == "" && mapFunc == "" {
			continue
		}
		if api == "" && isStructLike(field.Type) && relTag == "" && mapFunc == "" {
			continue
		}
		attrs := parseGormAttrs(tag.Get("gorm"))
		column := attrs.Column
		if column == "" {
			column = toSnake(name)
		}
		if api == "" {
			api = column
		}
		info := fieldInfo{
			Name:           name,
			Column:         column,
			API:            api,
			EnumValues:     splitCSV(tag.Get("enum")),
			BindingRules:   strings.TrimSpace(tag.Get("binding")),
			Search:         parseBool(tag.Get("search")),
			Root:           parseBool(tag.Get("root")),
			Patch:          parseBool(tag.Get("patch")),
			InputCreate:    hasInput(tag.Get("input"), "create"),
			InputUpdate:    hasInput(tag.Get("input"), "update"),
			Sensitive:      parseBool(tag.Get("sensitive")),
			MapFunc:        mapFunc,
			TypeExpr:       field.Type,
			GormType:       attrs.Type,
			GormSize:       attrs.Size,
			GormNotNull:    attrs.NotNull,
			GormPrimaryKey: attrs.PrimaryKey,
			GormDefault:    attrs.Default,
			Index:          attrs.Index,
			IndexName:      attrs.IndexName,
			IndexPriority:  attrs.IndexPriority,
			IndexSpecs:     attrs.IndexSpecs,
			UniqueIndex:    attrs.UniqueIndex,
			UniquePriority: attrs.UniquePriority,
			UniqueSpecs:    attrs.UniqueSpecs,
			Checks:         attrs.Checks,
			Unique:         attrs.Unique,
			FKTable:        attrs.FKTable,
			FKColumn:       attrs.FKColumn,
			FKOnDelete:     attrs.FKOnDelete,
			FKOnUpdate:     attrs.FKOnUpdate,
		}
		if requiredTag := tag.Get("required"); requiredTag != "" {
			info.RequiredSet = true
			info.Required = parseBool(requiredTag)
		}
		if relTag != "" {
			if rel, ok := parseRelationTag(name, field.Type, relTag); ok {
				relations = append(relations, rel)
				info.Relation = true
			}
		}
		if info.MapFunc != "" {
			info.Relation = true
		}
		if respTag := tag.Get("resp"); respTag != "" {
			info.RespSet = true
			info.Resp = parseBool(respTag)
		}
		out = append(out, info)
	}
	return out, relations
}

func baseModelFields() []fieldInfo {
	return []fieldInfo{
		{Name: "CreatedAt", Column: "created_at", API: "created_at", Resp: true, TypeExpr: timeTypeExpr(), GormNotNull: true},
		{Name: "UpdatedAt", Column: "updated_at", API: "updated_at", Resp: true, TypeExpr: timeTypeExpr(), GormNotNull: true},
		{Name: "CreatedBy", Column: "created_by", API: "created_by", Resp: false, RespSet: true, TypeExpr: stringTypeExpr(), GormSize: "64"},
		{Name: "UpdatedBy", Column: "updated_by", API: "updated_by", Resp: false, RespSet: true, TypeExpr: stringTypeExpr(), GormSize: "64"},
	}
}

func isBaseModel(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == "BaseModel"
	case *ast.SelectorExpr:
		return t.Sel.Name == "BaseModel"
	default:
		return false
	}
}

func isBoolType(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == "bool"
}

func fieldGoType(f fieldInfo) string {
	if f.GoType != "" {
		return f.GoType
	}
	return typeExprString(f.TypeExpr)
}

func fieldIsBool(f fieldInfo) bool {
	if goType := strings.TrimPrefix(fieldGoType(f), "*"); goType != "" {
		return goType == "bool"
	}
	return isBoolType(f.TypeExpr)
}

func fieldIsTime(f fieldInfo) bool {
	if goType := strings.TrimPrefix(fieldGoType(f), "*"); goType != "" {
		return goType == "time.Time"
	}
	return isTimeType(f.TypeExpr)
}

func fieldIsTimePointer(f fieldInfo) bool {
	if f.GoType != "" {
		return strings.HasPrefix(f.GoType, "*") && fieldIsTime(f)
	}
	return isTimePtr(f.TypeExpr)
}

func defaultGoTypeForMetadataType(dataType string, nullable bool) string {
	base := "string"
	switch dataType {
	case "UUID", "REFERENCE":
		base = "string"
	case "INTEGER":
		base = "int"
	case "LONG":
		base = "int64"
	case "DECIMAL":
		base = "float64"
	case "BOOLEAN":
		base = "bool"
	case "DATE", "DATETIME":
		base = "time.Time"
	case "TIME":
		base = "string"
	case "JSON":
		base = "map[string]any"
	case "VECTOR":
		base = "pgvector.Vector"
	case "STRING", "ENUM":
		base = "string"
	}
	if nullable && !strings.HasPrefix(base, "*") {
		return "*" + base
	}
	return base
}

func isArrayType(expr ast.Expr) bool {
	switch expr.(type) {
	case *ast.ArrayType:
		return true
	default:
		return false
	}
}

func isStructLike(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.StructType:
		return true
	case *ast.SelectorExpr:
		return t.Sel.Name != "Time"
	default:
		return false
	}
}
