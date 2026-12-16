package main

import (
	"go/ast"
	"strings"
)

func parseRelationTag(fieldName string, expr ast.Expr, raw string) (relationInfo, bool) {
	values := parseKVTag(raw)
	alias := values["alias"]
	if alias == "" {
		alias = strings.ToLower(fieldName)
	}
	kind := values["kind"]
	if kind == "" {
		kind = defaultRelationKind(expr)
	}
	if alias == "" || kind == "" {
		return relationInfo{}, false
	}
	joinAlias := values["join_alias"]
	if joinAlias == "" {
		joinAlias = fieldName
	}
	excludeProfiles := splitCSV(values["exclude"])
	pkgName, typeName, isSlice := typeFromExpr(expr)
	joinTable := values["join_table"]
	if joinTable == "" && pkgName != "" {
		joinTable = pkgName + ".TableName"
	}
	return relationInfo{
		FieldName:       fieldName,
		Alias:           alias,
		Kind:            kind,
		JoinTable:       joinTable,
		JoinAlias:       joinAlias,
		JoinParent:      values["join_parent"],
		JoinRemote:      values["join_remote"],
		Distinct:        values["distinct"],
		SelectAll:       values["select_all"] == "true",
		SelectColumns:   splitCSV(values["select_columns"]),
		Filter:          values["rel_filter"],
		PkgName:         pkgName,
		TypeName:        typeName,
		IsSlice:         isSlice,
		ExcludeProfiles: excludeProfiles,
	}, true
}

func defaultRelationKind(expr ast.Expr) string {
	if isArrayType(expr) {
		return "has_many"
	}
	if isStructLike(expr) {
		return "belongs_to"
	}
	return ""
}
