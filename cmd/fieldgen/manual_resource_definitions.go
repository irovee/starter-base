package main

import (
	"fmt"
	"go/ast"
)

func parseManualResourceFieldDefinitions(lit *ast.CompositeLit) (map[string]manualFieldDefinition, error) {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok || exprName(kv.Key) != "Fields" {
			continue
		}
		fieldsLit, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			return nil, fmt.Errorf("ResourceDefinition.Fields must be a map literal")
		}
		out := make(map[string]manualFieldDefinition, len(fieldsLit.Elts))
		for _, fieldElt := range fieldsLit.Elts {
			fieldKV, ok := fieldElt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			valueLit, ok := fieldKV.Value.(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("ResourceDefinition.Fields values must be metadata.FieldDefinition literals")
			}
			def := manualFieldDefinition{}
			for _, defElt := range valueLit.Elts {
				defKV, ok := defElt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch exprName(defKV.Key) {
				case "Name":
					def.Name = stringLiteral(defKV.Value)
				case "JSONName":
					def.JSONName = stringLiteral(defKV.Value)
				case "DBColumn":
					def.DBColumn = stringLiteral(defKV.Value)
				case "DataType":
					def.DataType = exprName(defKV.Value)
				case "GoType":
					def.GoType = stringLiteral(defKV.Value)
				case "GORMOptions", "GORMTag":
					def.GORMOptions = stringLiteral(defKV.Value)
				case "Nullable":
					def.NullableSet = true
					def.Nullable = boolLiteral(defKV.Value)
				case "Requestable":
					def.Requestable = boolLiteral(defKV.Value)
				case "Responseable":
					def.Responseable = boolLiteral(defKV.Value)
				case "Creatable":
					def.Creatable = boolLiteral(defKV.Value)
				case "Updatable":
					def.Updatable = boolLiteral(defKV.Value)
				case "Patchable":
					def.Patchable = boolLiteral(defKV.Value)
				case "Filterable":
					def.Filterable = boolLiteral(defKV.Value)
				case "Sortable":
					def.Sortable = boolLiteral(defKV.Value)
				case "Selectable":
					def.Selectable = boolLiteral(defKV.Value)
				case "Required":
					def.Required = boolLiteral(defKV.Value)
				case "Default":
					def.Default = boolLiteral(defKV.Value)
				case "Sensitive":
					def.Sensitive = boolLiteral(defKV.Value)
				}
			}
			if def.Name == "" {
				return nil, fmt.Errorf("every ResourceDefinition field must define Name")
			}
			out[def.Name] = def
		}
		return out, nil
	}
	return nil, fmt.Errorf("ResourceDefinition.Fields must be defined explicitly")
}

func parseManualResourceRelationshipDefinitions(lit *ast.CompositeLit) (map[string]manualRelationshipDefinition, error) {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok || exprName(kv.Key) != "Relationships" {
			continue
		}
		relsLit, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			return nil, fmt.Errorf("ResourceDefinition.Relationships must be a map literal")
		}
		out := make(map[string]manualRelationshipDefinition, len(relsLit.Elts))
		for _, relElt := range relsLit.Elts {
			relKV, ok := relElt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			def := manualRelationshipDefinition{Name: exprName(relKV.Key)}
			valueLit, ok := relKV.Value.(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("ResourceDefinition.Relationships values must be metadata.RelationshipDefinition literals")
			}
			for _, defElt := range valueLit.Elts {
				defKV, ok := defElt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch exprName(defKV.Key) {
				case "Name":
					if v := stringLiteral(defKV.Value); v != "" {
						def.Name = v
					}
				case "FieldName":
					def.FieldName = stringLiteral(defKV.Value)
				case "TargetResource":
					def.TargetResource = stringLiteral(defKV.Value)
				case "TargetPackage":
					def.TargetPackage = stringLiteral(defKV.Value)
				case "ResponseMapper":
					def.ResponseMapper = stringLiteral(defKV.Value)
				case "Collection":
					def.Collection = boolLiteral(defKV.Value)
				case "RelationType":
					def.RelationType = exprName(defKV.Value)
				case "JoinConfig":
					if join, ok := defKV.Value.(*ast.CompositeLit); ok {
						for _, joinElt := range join.Elts {
							joinKV, ok := joinElt.(*ast.KeyValueExpr)
							if !ok {
								continue
							}
							switch exprName(joinKV.Key) {
							case "SourceColumn":
								def.SourceColumn = stringLiteral(joinKV.Value)
							case "TargetColumn":
								def.TargetColumn = stringLiteral(joinKV.Value)
							}
						}
					}
				}
			}
			out[def.Name] = def
		}
		return out, nil
	}
	return map[string]manualRelationshipDefinition{}, nil
}
