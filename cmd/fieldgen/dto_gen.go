package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func writeDTORequestFile(dir string, typeName string, fields []fieldInfo, tenantCfg tenantInfo, updateDTO string, eav eavInfo) error {
	createName := typeName + "CreateRequest"
	updateName := updateDTO
	if updateName == "" {
		updateName = typeName + "UpdateRequest"
	}
	patchName := typeName + "PatchRequest"
	path := filepath.Join(dir, strings.ToLower(typeName)+"_request.gen.go")
	var b strings.Builder
	writeHeader(&b, "dto")
	if eav.Enabled {
		b.WriteString("import \"github.com/irovee/starter-base/eav\"\n\n")
		b.WriteString("type " + typeName + "CustomValues struct {\n")
		b.WriteString("\tSchemaVersion int `json:\"schema_version\" binding:\"required,min=1\"`\n")
		b.WriteString("\tValues map[string]eav.InputValue `json:\"values\" binding:\"required\"`\n")
		b.WriteString("}\n\n")
	}

	createFields := make([]fieldInfo, 0)
	for _, f := range fields {
		if f.Relation {
			continue
		}
		if f.InputCreate && !isTenantOwnershipField(f, tenantCfg) {
			createFields = append(createFields, f)
		}
	}

	updateFields := updateInputFields(filterTenantOwnershipFields(fields, tenantCfg), false)
	patchFields := patchInputFields(fields, updateFields)

	imports := collectDTOImports(append(append(createFields, updateFields...), patchFields...))
	if len(imports) > 0 {
		b.WriteString("import (\n")
		for _, imp := range imports {
			b.WriteString("\t\"" + imp + "\"\n")
		}
		b.WriteString(")\n\n")
	}

	b.WriteString("// @name " + createName + "\n")
	b.WriteString("type " + createName + " struct {\n")
	for _, f := range createFields {
		tag := "json:\"" + f.API + "\""
		if binding := dtoBindingTag(f, isRequiredCreateField(f)); binding != "" {
			tag += " binding:\"" + binding + "\""
		}
		b.WriteString("\t" + toCamel(f.API) + " " + dtoTypeString(f) + " `" + tag + "`\n")
	}
	if eav.Enabled {
		b.WriteString("\tCustomValues *" + typeName + "CustomValues `json:\"customValues,omitempty\"`\n")
	}
	b.WriteString("}\n")

	b.WriteString("\n")
	b.WriteString("// @name " + updateName + "\n")
	b.WriteString("type " + updateName + " struct {\n")
	for _, f := range updateFields {
		tag := "json:\"" + f.API + "\""
		if binding := dtoBindingTag(f, false); binding != "" {
			tag += " binding:\"" + binding + "\""
		}
		b.WriteString("\t" + toCamel(f.API) + " " + dtoTypeString(f) + " `" + tag + "`\n")
	}
	if eav.Enabled {
		b.WriteString("\tCustomValues *" + typeName + "CustomValues `json:\"customValues,omitempty\"`\n")
	}
	b.WriteString("}\n")

	b.WriteString("\n")
	b.WriteString("// @name " + patchName + "\n")
	b.WriteString("type " + patchName + " struct {\n")
	for _, f := range patchFields {
		tag := "json:\"" + f.API + ",omitempty\""
		if binding := dtoPatchBindingTag(f); binding != "" {
			tag += " binding:\"" + binding + "\""
		}
		b.WriteString("\t" + toCamel(f.API) + " " + dtoPatchTypeString(f) + " `" + tag + "`\n")
	}
	if eav.Enabled {
		b.WriteString("\tCustomValues *" + typeName + "CustomValues `json:\"customValues,omitempty\"`\n")
	}
	b.WriteString("}\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func filterTenantOwnershipFields(fields []fieldInfo, tenantCfg tenantInfo) []fieldInfo {
	if !tenantCfg.Enabled {
		return fields
	}
	out := make([]fieldInfo, 0, len(fields))
	for _, f := range fields {
		if isTenantOwnershipField(f, tenantCfg) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func isTenantOwnershipField(f fieldInfo, tenantCfg tenantInfo) bool {
	if !tenantCfg.Enabled {
		return false
	}
	if tenantCfg.FieldName != "" && f.Name == tenantCfg.FieldName {
		return true
	}
	if tenantCfg.Column != "" && f.Column == tenantCfg.Column {
		return true
	}
	return false
}

func dtoTypeString(f fieldInfo) string {
	if fieldIsTime(f) {
		return "string"
	}
	return fieldGoType(f)
}

func dtoPatchTypeString(f fieldInfo) string {
	if fieldIsTime(f) {
		return "*string"
	}
	base := fieldGoType(f)
	if strings.HasPrefix(base, "*") {
		return base
	}
	return "*" + base
}

func isRequiredCreateField(f fieldInfo) bool {
	if f.RequiredSet {
		return f.Required && f.InputCreate
	}
	if !f.GormNotNull || f.GormPrimaryKey {
		return false
	}
	if f.GormDefault != "" {
		return false
	}
	return true
}

func dtoBindingTag(f fieldInfo, required bool) string {
	rules := make([]string, 0, 4)
	addRule := func(rule string) {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			return
		}
		for _, existing := range rules {
			if existing == rule {
				return
			}
		}
		rules = append(rules, rule)
	}

	customRules := splitAndTrimRules(f.BindingRules)
	hasCustomRequired := containsRule(customRules, "required")
	hasCustomOneOf := hasRulePrefix(customRules, "oneof=")

	if required && !hasCustomRequired {
		addRule("required")
	}
	if !required && len(f.EnumValues) > 0 && !containsRule(customRules, "omitempty") {
		addRule("omitempty")
	}
	if len(f.EnumValues) > 0 && !hasCustomOneOf {
		addRule("oneof=" + strings.Join(f.EnumValues, " "))
	}
	for _, rule := range customRules {
		addRule(rule)
	}
	return strings.Join(rules, ",")
}

func dtoPatchBindingTag(f fieldInfo) string {
	customRules := splitAndTrimRules(f.BindingRules)
	rules := make([]string, 0, len(customRules)+2)
	addRule := func(rule string) {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			return
		}
		for _, existing := range rules {
			if existing == rule {
				return
			}
		}
		rules = append(rules, rule)
	}
	addRule("omitempty")
	if len(f.EnumValues) > 0 && !hasRulePrefix(customRules, "oneof=") {
		addRule("oneof=" + strings.Join(f.EnumValues, " "))
	}
	for _, rule := range customRules {
		if rule == "required" {
			continue
		}
		addRule(rule)
	}
	return strings.Join(rules, ",")
}

func splitAndTrimRules(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func containsRule(rules []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, rule := range rules {
		if strings.TrimSpace(rule) == target {
			return true
		}
	}
	return false
}

func hasRulePrefix(rules []string, prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	for _, rule := range rules {
		if strings.HasPrefix(strings.TrimSpace(rule), prefix) {
			return true
		}
	}
	return false
}

func writeDTOResponseFile(dir string, typeName string, fields []fieldInfo, eav eavInfo) error {
	path := filepath.Join(dir, strings.ToLower(typeName)+"_response.gen.go")
	var b strings.Builder
	writeHeader(&b, "dto")

	respFields := make([]fieldInfo, 0)
	for _, f := range fields {
		if !includeInResponse(f) {
			continue
		}
		if dtoResponseType(f) == "" {
			continue
		}
		respFields = append(respFields, f)
	}
	imports := collectDTOImports(respFields)
	if len(imports) > 0 {
		b.WriteString("import (\n")
		for _, imp := range imports {
			b.WriteString("\t\"" + imp + "\"\n")
		}
		b.WriteString(")\n\n")
	}

	b.WriteString("// @name " + typeName + "Response\n")
	b.WriteString("type " + typeName + "Response struct {\n")
	for _, f := range fields {
		if !includeInResponse(f) {
			continue
		}
		respType := dtoResponseType(f)
		if respType == "" {
			continue
		}
		b.WriteString("\t" + toCamel(f.API) + " " + respType + " `json:\"" + f.API + ",omitempty\"`\n")
	}
	if eav.Enabled {
		b.WriteString("\tCustomValues *" + typeName + "CustomValues `json:\"customValues,omitempty\"`\n")
	}
	b.WriteString("}\n\n")

	b.WriteString("// @name " + typeName + "ListResponse\n")
	b.WriteString("type " + typeName + "ListResponse struct {\n")
	b.WriteString("\tItems  []" + typeName + "Response `json:\"items\"`\n")
	b.WriteString("\tLimit  int `json:\"limit\"`\n")
	b.WriteString("\tOffset int `json:\"offset\"`\n")
	b.WriteString("\tTotal  *int64 `json:\"total,omitempty\"`\n")
	b.WriteString("\tNextCursor *string `json:\"next_cursor,omitempty\"`\n")
	b.WriteString("}\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func dtoResponseType(f fieldInfo) string {
	if f.MapFunc != "" {
		return relationResponseType(f.TypeExpr)
	}
	if f.Relation {
		return relationResponseType(f.TypeExpr)
	}
	if fieldIsTime(f) {
		return "string"
	}
	return fieldGoType(f)
}

func relationResponseType(expr ast.Expr) string {
	slice := false
	switch t := expr.(type) {
	case *ast.ArrayType:
		slice = true
		expr = t.Elt
	case *ast.StarExpr:
		expr = t.X
	}
	base := typeBaseName(expr)
	if base == "" {
		return ""
	}
	resp := base + "Response"
	if slice {
		return "[]" + resp
	}
	return "*" + resp
}

func typeBaseName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	default:
		return ""
	}
}

func collectDTOImports(fields []fieldInfo) []string {
	importSet := map[string]struct{}{}
	for _, f := range fields {
		if fieldIsTime(f) {
			continue
		}
		if f.GoType != "" {
			collectGoTypeImports(f.GoType, importSet)
			continue
		}
		collectTypeImports(f.TypeExpr, importSet)
	}
	if len(importSet) == 0 {
		return nil
	}
	imports := make([]string, 0, len(importSet))
	for imp := range importSet {
		imports = append(imports, imp)
	}
	sort.Strings(imports)
	return imports
}

func collectTypeImports(expr ast.Expr, out map[string]struct{}) {
	switch t := expr.(type) {
	case *ast.Ident:
		return
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			if pkg.Name == "time" {
				out["time"] = struct{}{}
			}
			if pkg.Name == "decimal" {
				out["github.com/shopspring/decimal"] = struct{}{}
			}
		}
		collectTypeImports(t.Sel, out)
	case *ast.StarExpr:
		collectTypeImports(t.X, out)
	case *ast.ArrayType:
		collectTypeImports(t.Elt, out)
	case *ast.MapType:
		collectTypeImports(t.Key, out)
		collectTypeImports(t.Value, out)
	case *ast.ChanType:
		collectTypeImports(t.Value, out)
	}
}

func collectGoTypeImports(goType string, out map[string]struct{}) {
	if strings.Contains(goType, "time.Time") {
		out["time"] = struct{}{}
	}
	if strings.Contains(goType, "decimal.Decimal") {
		out["github.com/shopspring/decimal"] = struct{}{}
	}
	if strings.Contains(goType, "pgvector.Vector") {
		out["github.com/pgvector/pgvector-go"] = struct{}{}
	}
	if strings.Contains(goType, "tenant.ID") {
		out["github.com/irovee/starter-base/tenant"] = struct{}{}
	}
}
