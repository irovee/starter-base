package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func writeMapperFile(dir, pkg string, typeName string, dtoImport string, modulePath string, fields []fieldInfo, tenantCfg tenantInfo, updateDTO string, eavCfg eavInfo) error {
	if dtoImport == "" {
		return nil
	}
	if shouldSkipGen(dir, "mapper.go") {
		return nil
	}
	updateType := updateDTO
	if updateType == "" {
		updateType = typeName + "UpdateRequest"
	}
	if !strings.HasPrefix(updateType, "dto.") {
		updateType = "dto." + updateType
	}
	inputFields := filterTenantOwnershipFields(fields, tenantCfg)
	updateFields := updateInputFields(inputFields, false)
	patchFields := patchInputFields(fields, updateFields)
	path := filepath.Join(dir, "mapper.gen.go")
	var b strings.Builder
	writeHeader(&b, pkg)

	imports := map[string]struct{}{
		"fmt":                                  {},
		dtoImport:                              {},
		"github.com/irovee/starter-base/query": {},
	}
	if eavCfg.Enabled {
		imports["github.com/irovee/starter-base/eav"] = struct{}{}
	}
	if mapperUsesTime(fields, patchFields) {
		imports["time"] = struct{}{}
	}
	relImports := relationImports(modulePath, fields)
	for imp := range relImports {
		imports[imp] = struct{}{}
	}

	writeSortedImportBlock(&b, imports)

	b.WriteString("func " + typeName + "CreateToDomain(req dto." + typeName + "CreateRequest) *" + typeName + " {\n")
	b.WriteString("\tentity := &" + typeName + "{\n")
	for _, f := range inputFields {
		if f.InputCreate {
			if fieldIsTime(f) {
				b.WriteString("\t\t" + f.Name + ": " + timeFromReqExpr(f) + ",\n")
			} else {
				b.WriteString("\t\t" + f.Name + ": req." + toCamel(f.API) + ",\n")
			}
		}
	}
	b.WriteString("\t}\n")
	if eavCfg.Enabled {
		b.WriteString("\tif req.CustomValues != nil { entity.EAV = &eav.Payload{SchemaVersion: req.CustomValues.SchemaVersion, Values: req.CustomValues.Values} }\n")
	}
	b.WriteString("\treturn entity\n")
	b.WriteString("}\n\n")

	b.WriteString("func " + typeName + "UpdateToDomain(entity *" + typeName + ", req " + updateType + ") {\n")
	b.WriteString("\tif entity == nil {\n")
	b.WriteString("\t\treturn\n")
	b.WriteString("\t}\n")
	for _, f := range updateFields {
		if fieldIsTime(f) {
			b.WriteString("\tentity." + f.Name + " = " + timeFromReqExpr(f) + "\n")
		} else {
			b.WriteString("\tentity." + f.Name + " = req." + toCamel(f.API) + "\n")
		}
	}
	if eavCfg.Enabled {
		b.WriteString("\tif req.CustomValues != nil { entity.EAV = &eav.Payload{SchemaVersion: req.CustomValues.SchemaVersion, Values: req.CustomValues.Values} }\n")
	}
	b.WriteString("}\n\n")

	b.WriteString("func " + typeName + "PatchToDomain(entity *" + typeName + ", req dto." + typeName + "PatchRequest) {\n")
	b.WriteString("\tif entity == nil {\n")
	b.WriteString("\t\treturn\n")
	b.WriteString("\t}\n")
	for _, f := range patchFields {
		reqField := "req." + toCamel(f.API)
		if fieldIsTime(f) {
			if fieldIsTimePointer(f) {
				b.WriteString("\tif " + reqField + " != nil {\n")
				b.WriteString("\t\tentity." + f.Name + " = parseTimePtr(*" + reqField + ")\n")
				b.WriteString("\t}\n")
			} else {
				b.WriteString("\tif " + reqField + " != nil {\n")
				b.WriteString("\t\tentity." + f.Name + " = parseTimeValue(*" + reqField + ")\n")
				b.WriteString("\t}\n")
			}
			continue
		}
		if strings.HasPrefix(fieldGoType(f), "*") {
			b.WriteString("\tif " + reqField + " != nil {\n")
			b.WriteString("\t\tentity." + f.Name + " = " + reqField + "\n")
			b.WriteString("\t}\n")
			continue
		}
		b.WriteString("\tif " + reqField + " != nil {\n")
		b.WriteString("\t\tentity." + f.Name + " = *" + reqField + "\n")
		b.WriteString("\t}\n")
	}
	if eavCfg.Enabled {
		b.WriteString("\tif req.CustomValues != nil { entity.EAV = &eav.Payload{SchemaVersion: req.CustomValues.SchemaVersion, Values: req.CustomValues.Values} }\n")
	}
	b.WriteString("}\n\n")

	b.WriteString("func " + typeName + "ToResponse(entity *" + typeName + ") dto." + typeName + "Response {\n")
	b.WriteString("\tif entity == nil {\n")
	b.WriteString("\t\treturn dto." + typeName + "Response{}\n")
	b.WriteString("\t}\n")
	writeRelationResponse(&b, fields)
	b.WriteString("\tresp := dto." + typeName + "Response{\n")
	for _, f := range fields {
		if !includeInResponse(f) {
			continue
		}
		if f.MapFunc != "" {
			continue
		}
		if fieldIsTime(f) {
			continue
		}
		b.WriteString("\t\t" + toCamel(f.API) + ": entity." + f.Name + ",\n")
	}
	b.WriteString("\t}\n")
	for _, f := range fields {
		if includeInResponse(f) && fieldIsTime(f) {
			if fieldIsTimePointer(f) {
				b.WriteString("\tif entity." + f.Name + " != nil && !entity." + f.Name + ".IsZero() {\n")
				b.WriteString("\t\tresp." + toCamel(f.API) + " = entity." + f.Name + ".UTC().Format(time.RFC3339)\n")
				b.WriteString("\t}\n")
			} else {
				b.WriteString("\tif !entity." + f.Name + ".IsZero() {\n")
				b.WriteString("\t\tresp." + toCamel(f.API) + " = entity." + f.Name + ".UTC().Format(time.RFC3339)\n")
				b.WriteString("\t}\n")
			}
		}
	}
	writeRelationAssign(&b, fields)
	if eavCfg.Enabled {
		b.WriteString("\tif entity.EAV != nil { resp.CustomValues = &dto." + typeName + "CustomValues{SchemaVersion: entity.EAV.SchemaVersion, Values: entity.EAV.Values} }\n")
	}
	b.WriteString("\treturn resp\n")
	b.WriteString("}\n\n")

	b.WriteString("func " + typeName + "ListToResponse(items []" + typeName + ", q query.Query[FilterField]) dto." + typeName + "ListResponse {\n")
	b.WriteString("\tresponses := make([]dto." + typeName + "Response, 0, len(items))\n")
	b.WriteString("\tfor i := range items {\n")
	b.WriteString("\t\tresponses = append(responses, " + typeName + "ToResponse(&items[i]))\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn " + typeName + "ListFromResponses(responses, q)\n")
	b.WriteString("}\n\n")

	b.WriteString("func " + typeName + "ListFromResponses(items []dto." + typeName + "Response, q query.Query[FilterField]) dto." + typeName + "ListResponse {\n")
	b.WriteString("\tpage := query.PageFromQuery(q)\n")
	b.WriteString("\treturn dto." + typeName + "ListResponse{\n")
	b.WriteString("\t\tItems:  items,\n")
	b.WriteString("\t\tLimit:  page.Limit,\n")
	b.WriteString("\t\tOffset: page.Offset,\n")
	b.WriteString("\t\tTotal:  q.Total,\n")
	b.WriteString("\t\tNextCursor: query.NextCursorFromItems(items, q, " + lowerFirst(typeName) + "CursorValue),\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n\n")
	b.WriteString("func " + lowerFirst(typeName) + "CursorValue(item dto." + typeName + "Response, cursor query.CursorPage[FilterField]) string {\n")
	b.WriteString("\tswitch cursor.Column {\n")
	for _, f := range fields {
		if !includeInResponse(f) || f.Relation || f.Column == "" {
			continue
		}
		b.WriteString("\tcase " + strconv.Quote(f.Column) + ":\n")
		b.WriteString("\t\treturn fmt.Sprint(item." + toCamel(f.API) + ")\n")
	}
	b.WriteString("\tdefault:\n")
	b.WriteString("\t\treturn \"\"\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n")

	if hasInputTimeField(fields) || len(patchFields) > 0 {
		b.WriteString("\nfunc parseTimePtr(v string) *time.Time {\n")
		b.WriteString("\tif v == \"\" {\n")
		b.WriteString("\t\treturn nil\n")
		b.WriteString("\t}\n")
		b.WriteString("\tparsed, err := time.Parse(time.RFC3339, v)\n")
		b.WriteString("\tif err != nil {\n")
		b.WriteString("\t\treturn nil\n")
		b.WriteString("\t}\n")
		b.WriteString("\tparsed = parsed.UTC()\n")
		b.WriteString("\treturn &parsed\n")
		b.WriteString("}\n")
		b.WriteString("\nfunc parseTimeValue(v string) time.Time {\n")
		b.WriteString("\tif v == \"\" {\n")
		b.WriteString("\t\treturn time.Time{}\n")
		b.WriteString("\t}\n")
		b.WriteString("\tparsed, err := time.Parse(time.RFC3339, v)\n")
		b.WriteString("\tif err != nil {\n")
		b.WriteString("\t\treturn time.Time{}\n")
		b.WriteString("\t}\n")
		b.WriteString("\treturn parsed.UTC()\n")
		b.WriteString("}\n")
	}

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func relationImports(modulePath string, fields []fieldInfo) map[string]struct{} {
	out := make(map[string]struct{})
	for _, f := range fields {
		if f.MapFunc == "" {
			continue
		}
		pkg := mapPackage(f.MapFunc)
		if pkg == "" {
			continue
		}
		out[modulePath+"/internal/domain/"+pkg] = struct{}{}
	}
	return out
}

func writeRelationResponse(b *strings.Builder, fields []fieldInfo) {
	for _, f := range fields {
		if f.MapFunc == "" || !includeInResponse(f) {
			continue
		}
		pkg := mapPackage(f.MapFunc)
		fn := mapFuncName(f.MapFunc)
		if isSliceType(f.TypeExpr) {
			respName := toCamel(f.API)
			elemType := strings.TrimPrefix(relationResponseType(f.TypeExpr), "[]")
			b.WriteString("\tvar " + respName + " []dto." + elemType + "\n")
			b.WriteString("\tif len(entity." + f.Name + ") > 0 {\n")
			b.WriteString("\t\t" + respName + " = make([]dto." + elemType + ", 0, len(entity." + f.Name + "))\n")
			b.WriteString("\t\tfor _, item := range entity." + f.Name + " {\n")
			b.WriteString("\t\t\t" + respName + " = append(" + respName + ", " + pkg + "." + fn + "(&item))\n")
			b.WriteString("\t\t}\n")
			b.WriteString("\t}\n")
		} else {
			respName := toCamel(f.API)
			b.WriteString("\tvar " + respName + " *dto." + respName + "Response\n")
			b.WriteString("\tif entity." + f.Name + " != (" + fieldGoType(f) + "{}) {\n")
			b.WriteString("\t\tresp := " + pkg + "." + fn + "(&entity." + f.Name + ")\n")
			b.WriteString("\t\t" + respName + " = &resp\n")
			b.WriteString("\t}\n")
		}
	}
}

func writeRelationAssign(b *strings.Builder, fields []fieldInfo) {
	for _, f := range fields {
		if f.MapFunc == "" || !includeInResponse(f) {
			continue
		}
		respName := toCamel(f.API)
		b.WriteString("\tresp." + respName + " = " + respName + "\n")
	}
}

func includeInResponse(f fieldInfo) bool {
	if f.RespSet {
		return f.Resp
	}
	if f.MapFunc != "" {
		return true
	}
	return true
}

func mapperUsesTime(fields []fieldInfo, patchFields []fieldInfo) bool {
	if hasInputTimeField(fields) {
		return true
	}
	for _, f := range fields {
		if includeInResponse(f) && fieldIsTime(f) {
			return true
		}
	}
	for _, f := range patchFields {
		if fieldIsTime(f) {
			return true
		}
	}
	return false
}

func mapPackage(val string) string {
	parts := strings.Split(val, ".")
	if len(parts) != 2 {
		return ""
	}
	return parts[0]
}

func mapFuncName(val string) string {
	parts := strings.Split(val, ".")
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

func isSliceType(expr ast.Expr) bool {
	_, ok := expr.(*ast.ArrayType)
	return ok
}

func isTimeType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "Time"
	case *ast.StarExpr:
		return isTimeType(t.X)
	default:
		return false
	}
}

func isTimePtr(expr ast.Expr) bool {
	if _, ok := expr.(*ast.StarExpr); ok {
		return isTimeType(expr)
	}
	return false
}

func timeFromReqExpr(f fieldInfo) string {
	if fieldIsTimePointer(f) {
		return "parseTimePtr(req." + toCamel(f.API) + ")"
	}
	return "parseTimeValue(req." + toCamel(f.API) + ")"
}

func hasInputTimeField(fields []fieldInfo) bool {
	for _, f := range fields {
		if f.InputCreate || f.InputUpdate {
			if fieldIsTime(f) {
				return true
			}
		}
	}
	return false
}

func singularCamel(name string) string {
	if strings.HasSuffix(name, "ies") && len(name) > 3 {
		return name[:len(name)-3] + "y"
	}
	if strings.HasSuffix(name, "s") && len(name) > 1 {
		return name[:len(name)-1]
	}
	return name
}

func typeExprString(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			return pkg.Name + "." + t.Sel.Name
		}
	case *ast.StarExpr:
		return "*" + typeExprString(t.X)
	case *ast.ArrayType:
		return "[]" + typeExprString(t.Elt)
	case *ast.MapType:
		return "map[" + typeExprString(t.Key) + "]" + typeExprString(t.Value)
	}
	return ""
}
