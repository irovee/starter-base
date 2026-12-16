package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func defaultJoinColumns(tableName string, typeName string, rel relationInfo) (string, string) {
	joinParent := rel.JoinParent
	joinRemote := rel.JoinRemote
	if joinParent != "" && joinRemote != "" {
		return joinParent, joinRemote
	}
	rootTable := tableName
	if rootTable == "" {
		rootTable = toSnake(typeName) + "s"
	}
	switch rel.Kind {
	case "belongs_to":
		if joinParent == "" {
			joinParent = rootTable + "." + toSnake(rel.FieldName) + "_id"
		}
		if joinRemote == "" {
			joinRemote = "id"
		}
	default:
		if joinParent == "" {
			joinParent = rootTable + ".id"
		}
		if joinRemote == "" {
			joinRemote = toSnake(typeName) + "_id"
		}
	}
	return joinParent, joinRemote
}

func columnName(input string) string {
	if input == "" {
		return ""
	}
	parts := strings.Split(input, ".")
	return parts[len(parts)-1]
}
func writeRelationsFile(dir, pkg string, typeName string, modulePath string, tableName string, relations []relationInfo) error {
	path := filepath.Join(dir, "relations.gen.go")
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	var b strings.Builder
	writeHeader(&b, pkg)
	imports := []string{
		"github.com/irovee/starter-base/basemetadata",
		"github.com/irovee/starter-base/query",
		"github.com/irovee/starter-base/repository",
	}
	for _, rel := range relations {
		if rel.PkgName != "" {
			imports = append(imports, modulePath+"/internal/domain/"+rel.PkgName)
		}
	}
	if len(imports) > 0 {
		b.WriteString("import (\n")
		for _, imp := range imports {
			b.WriteString("\t\"" + imp + "\"\n")
		}
		b.WriteString(")\n\n")
	}

	b.WriteString("const RootProviderAlias = \"" + strings.ToLower(typeName) + "\"\n\n")

	b.WriteString("var RelationResourceDefinitions = buildRelationResourceDefinitions()\n\n")
	b.WriteString("func buildRelationResourceDefinitions() map[string]basemetadata.ResourceDefinition {\n")
	b.WriteString("\tdefs := map[string]basemetadata.ResourceDefinition{}\n")
	for _, rel := range relations {
		alias := strconv.Quote(rel.Alias)
		if rel.PkgName != "" {
			b.WriteString("\tdefs[" + alias + "] = " + rel.PkgName + ".ResourceDefinition\n")
			b.WriteString("\tfor key, def := range " + rel.PkgName + ".RelationResourceDefinitions {\n")
			b.WriteString("\t\tdefs[" + alias + "+\".\"+key] = def\n")
			b.WriteString("\t}\n")
		}
	}
	b.WriteString("\treturn defs\n")
	b.WriteString("}\n\n")

	if len(relations) > 0 {
		b.WriteString("var RelationRegistries = buildRelationRegistries()\n\n")
		b.WriteString("func buildRelationRegistries() map[string]query.RelationRegistry {\n")
		b.WriteString("\tregs := map[string]query.RelationRegistry{\n")
		for _, rel := range relations {
			alias := strconv.Quote(rel.Alias)
			if rel.PkgName != "" {
				b.WriteString("\t\t" + alias + ": " + rel.PkgName + ".Relations.Query,\n")
			}
		}
		b.WriteString("\t}\n")
		for _, rel := range relations {
			alias := strconv.Quote(rel.Alias)
			if rel.PkgName != "" {
				b.WriteString("\tfor key, reg := range " + rel.PkgName + ".RelationRegistries {\n")
				b.WriteString("\t\tregs[" + alias + "+\".\"+key] = reg\n")
				b.WriteString("\t}\n")
			}
		}
		b.WriteString("\treturn regs\n")
		b.WriteString("}\n\n")
	} else {
		b.WriteString("var RelationRegistries = map[string]query.RelationRegistry{}\n\n")
	}
	b.WriteString("var RelationExcludePaths = buildRelationExcludePaths()\n\n")
	b.WriteString("func buildRelationExcludePaths() map[string][]string {\n")
	b.WriteString("\tpaths := map[string][]string{}\n")
	for _, rel := range relations {
		alias := strconv.Quote(rel.Alias)
		if len(rel.ExcludeProfiles) == 0 {
			continue
		}
		for _, profile := range rel.ExcludeProfiles {
			b.WriteString("\tpaths[\"" + profile + "\"] = append(paths[\"" + profile + "\"], " + alias + ")\n")
		}
	}
	for _, rel := range relations {
		alias := strconv.Quote(rel.Alias)
		if rel.PkgName == "" {
			continue
		}
		b.WriteString("\tfor profile, fields := range " + rel.PkgName + ".RelationExcludePaths {\n")
		b.WriteString("\t\tfor _, field := range fields {\n")
		b.WriteString("\t\t\tpaths[profile] = append(paths[profile], " + alias + "+\".\"+field)\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}
	b.WriteString("\treturn paths\n")
	b.WriteString("}\n\n")
	b.WriteString("var Relations = buildRelations()\n\n")
	b.WriteString("func buildRelations() repository.RelationSet[" + typeName + ", string, FilterField] {\n")
	b.WriteString("\tdefs := []repository.RelationDef[" + typeName + ", string, FilterField]{\n")
	if len(relations) == 0 {
		b.WriteString("\t}\n")
		b.WriteString("\treturn repository.BuildRelationSet(RootProviderAlias, query.ProviderFromTypedColumn[FilterField](FilterField.Column), defs)\n")
		b.WriteString("}\n")
		return os.WriteFile(path, []byte(b.String()), 0o644)
	}
	for _, rel := range relations {
		alias := strconv.Quote(rel.Alias)
		if rel.Kind == "has_many" && rel.Distinct == "" {
			rootTable := tableName
			if rootTable == "" {
				rootTable = toSnake(typeName) + "s"
			}
			rel.Distinct = rootTable + ".id"
		}
		joinParent := rel.JoinParent
		joinRemote := rel.JoinRemote
		if joinParent == "" || joinRemote == "" {
			joinParent, joinRemote = defaultJoinColumns(tableName, typeName, rel)
		}
		joinRemoteCol := columnName(joinRemote)
		b.WriteString("\t\t{\n")
		b.WriteString("\t\t\tMeta: repository.RelationMeta{\n")
		b.WriteString("\t\t\t\tAlias: " + alias + ",\n")
		b.WriteString("\t\t\t\tRelationName: \"" + rel.FieldName + "\",\n")
		if rel.PkgName != "" {
			b.WriteString("\t\t\t\tProvider: query.FilterProviderFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
			b.WriteString("\t\t\t\tSelectProvider: query.SelectProviderFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
		}
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t\tConfig: func(registry query.RelationRegistry) repository.RelationConfig[" + typeName + ", FilterField] {\n")
		if rel.Kind == "belongs_to" {
			b.WriteString("\t\t\t\treturn repository.BuildBelongsTo(\n")
			b.WriteString("\t\t\t\t\trepository.BelongsToSpec[" + typeName + ", string, FilterField, " + rel.PkgName + "." + rel.TypeName + "]{\n")
			b.WriteString("\t\t\t\t\t\tRelationSpecBase: repository.RelationSpecBase[FilterField]{\n")
			b.WriteString("\t\t\t\t\t\t\tName: " + alias + ",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinOnInclude: true,\n")
			b.WriteString("\t\t\t\t\t\t\tJoinOnSelect: true,\n")
			b.WriteString("\t\t\t\t\t\t\tSelectInMain: true,\n")
			b.WriteString("\t\t\t\t\t\t\tUsesField: func(f FilterField) bool { return query.IsRelationField(f, " + alias + ") },\n")
			b.WriteString("\t\t\t\t\t\t\tSelectColumn: func(field string) string {\n")
			b.WriteString("\t\t\t\t\t\t\t\treturn query.RelationSelectColumnFromRegistry(" + alias + ", field, registry)\n")
			b.WriteString("\t\t\t\t\t\t\t},\n")
			if rel.SelectAll {
				b.WriteString("\t\t\t\t\t\t\tSelectAll: repository.SelectAllColumnsFromDefinition(\"" + rel.JoinAlias + "\", " + rel.PkgName + ".ResourceDefinition),\n")
			}
			b.WriteString("\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\tJoinSpec: repository.JoinSpec{\n")
			if rel.Filter != "" {
				b.WriteString("\t\t\t\t\t\t\tJoinSQL: repository.JoinSQL(" + rel.JoinTable + ", \"" + rel.JoinAlias + "\", \"" + joinParent + "\", \"" + joinRemote + "\") + \" AND " + rel.Filter + "\",\n")
				b.WriteString("\t\t\t\t\t\t\tFilterSQL: \"" + rel.Filter + "\",\n")
			}
			b.WriteString("\t\t\t\t\t\t\tJoinTable: " + rel.JoinTable + ",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinAlias: \"" + rel.JoinAlias + "\",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinParent: \"" + joinParent + "\",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinRemote: \"" + joinRemoteCol + "\",\n")
			b.WriteString("\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\tParentID: func(item *" + typeName + ") string { return item." + rel.FieldName + "ID },\n")
			b.WriteString("\t\t\t\t\t\tRelID: func(item *" + rel.PkgName + "." + rel.TypeName + ") string { return item.ID },\n")
			b.WriteString("\t\t\t\t\t\tSet: func(item *" + typeName + ", rel " + rel.PkgName + "." + rel.TypeName + ") { item." + rel.FieldName + " = rel },\n")
			b.WriteString("\t\t\t\t\t\tModel: &" + rel.PkgName + "." + rel.TypeName + "{},\n")
			b.WriteString("\t\t\t\t\t\tIDColumn: \"" + joinRemoteCol + "\",\n")
			b.WriteString("\t\t\t\t\t\tTable: " + rel.PkgName + ".TableName,\n")
			b.WriteString("\t\t\t\t\t\tTenant: repository.TenantConfigFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
			b.WriteString("\t\t\t\t\t\tSoftDelete: repository.SoftDeleteConfigFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
			b.WriteString("\t\t\t\t\t\tSkipOnFields: true,\n")
			b.WriteString("\t\t\t\t\t\tChildIncludeLoaders: repository.BuildIncludeLoaders(" + rel.PkgName + ".Relations.Repo.Configs()),\n")
			b.WriteString("\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t)\n")
		} else {
			b.WriteString("\t\t\t\treturn repository.BuildHasMany(\n")
			b.WriteString("\t\t\t\t\trepository.HasManySpec[" + typeName + ", string, FilterField, " + rel.PkgName + "." + rel.TypeName + "]{\n")
			b.WriteString("\t\t\t\t\t\tRelationSpecBase: repository.RelationSpecBase[FilterField]{\n")
			b.WriteString("\t\t\t\t\t\t\tName: " + alias + ",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinOnInclude: false,\n")
			b.WriteString("\t\t\t\t\t\t\tJoinOnSelect: false,\n")
			b.WriteString("\t\t\t\t\t\t\tSelectInMain: false,\n")
			b.WriteString("\t\t\t\t\t\t\tUsesField: func(f FilterField) bool { return query.IsRelationField(f, " + alias + ") },\n")
			b.WriteString("\t\t\t\t\t\t\tSelectColumn: func(field string) string {\n")
			b.WriteString("\t\t\t\t\t\t\t\treturn query.RelationSelectColumnFromRegistry(" + alias + ", field, registry)\n")
			b.WriteString("\t\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\tJoinSpec: repository.JoinSpec{\n")
			if rel.Filter != "" {
				b.WriteString("\t\t\t\t\t\t\tJoinSQL: repository.JoinSQL(" + rel.JoinTable + ", \"" + rel.JoinAlias + "\", \"" + joinParent + "\", \"" + joinRemote + "\") + \" AND " + rel.Filter + "\",\n")
				b.WriteString("\t\t\t\t\t\t\tFilterSQL: \"" + rel.Filter + "\",\n")
			}
			b.WriteString("\t\t\t\t\t\t\tJoinTable: " + rel.JoinTable + ",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinAlias: \"" + rel.JoinAlias + "\",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinParent: \"" + joinParent + "\",\n")
			b.WriteString("\t\t\t\t\t\t\tJoinRemote: \"" + joinRemoteCol + "\",\n")
			if rel.Distinct != "" {
				b.WriteString("\t\t\t\t\t\t\tDistinctOn: \"" + rel.Distinct + "\",\n")
			}
			b.WriteString("\t\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t\t\tParentID: func(item *" + typeName + ") string { return item.ID },\n")
			b.WriteString("\t\t\t\t\t\tChildFK: func(item *" + rel.PkgName + "." + rel.TypeName + ") string { return item." + toCamel(joinRemoteCol) + " },\n")
			b.WriteString("\t\t\t\t\t\tSet: func(item *" + typeName + ", items []" + rel.PkgName + "." + rel.TypeName + ") { item." + rel.FieldName + " = items },\n")
			b.WriteString("\t\t\t\t\t\tModel: &" + rel.PkgName + "." + rel.TypeName + "{},\n")
			b.WriteString("\t\t\t\t\t\tFKColumn: \"" + joinRemoteCol + "\",\n")
			b.WriteString("\t\t\t\t\t\tTenant: repository.TenantConfigFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
			b.WriteString("\t\t\t\t\t\tSoftDelete: repository.SoftDeleteConfigFromDefinition(" + rel.PkgName + ".ResourceDefinition),\n")
			if len(rel.SelectColumns) > 0 {
				b.WriteString("\t\t\t\t\t\tSelectColumns: repository.SelectColumnsIfFields(\n")
				b.WriteString("\t\t\t\t\t\t\t[]string{\"" + strings.Join(rel.SelectColumns, "\", \"") + "\"},\n")
				b.WriteString("\t\t\t\t\t\t\tfunc(f " + rel.PkgName + ".FilterField) string { return f.Column() },\n")
				b.WriteString("\t\t\t\t\t\t),\n")
			} else if joinRemoteCol != "" {
				joinTableExpr := rel.JoinTable
				if joinTableExpr == "" {
					joinTableExpr = "\"" + tableName + "\""
				}
				if joinRemoteCol == "id" {
					b.WriteString("\t\t\t\t\t\tSelectColumns: repository.SelectColumnsIfFields(\n")
					b.WriteString("\t\t\t\t\t\t\t[]string{" + joinTableExpr + " + \".id\"},\n")
					b.WriteString("\t\t\t\t\t\t\tfunc(f " + rel.PkgName + ".FilterField) string { return f.Column() },\n")
					b.WriteString("\t\t\t\t\t\t),\n")
				} else {
					b.WriteString("\t\t\t\t\t\tSelectColumns: repository.SelectColumnsIfFields(\n")
					b.WriteString("\t\t\t\t\t\t\t[]string{" + joinTableExpr + " + \".id\", \"" + joinRemoteCol + "\"},\n")
					b.WriteString("\t\t\t\t\t\t\tfunc(f " + rel.PkgName + ".FilterField) string { return f.Column() },\n")
					b.WriteString("\t\t\t\t\t\t),\n")
				}
			}
			b.WriteString("\t\t\t\t\t\tChildIncludeLoaders: repository.BuildIncludeLoaders(" + rel.PkgName + ".Relations.Repo.Configs()),\n")
			b.WriteString("\t\t\t\t\t\tChildTable: " + rel.PkgName + ".TableName,\n")
			b.WriteString("\t\t\t\t\t\tChildJoins: repository.BuildJoinRulesAny(" + rel.PkgName + ".Relations.Repo.Configs()),\n")
			b.WriteString("\t\t\t\t\t},\n")
			b.WriteString("\t\t\t\t)\n")
		}
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t}\n")
	b.WriteString("\treturn repository.BuildRelationSet(RootProviderAlias, query.ProviderFromTypedColumn[FilterField](FilterField.Column), defs)\n")
	b.WriteString("}\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}
