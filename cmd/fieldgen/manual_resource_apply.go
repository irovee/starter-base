package main

import "fmt"

func applyManualFieldDefinitions(typeName string, fields []fieldInfo, defs map[string]manualFieldDefinition) error {
	for i := range fields {
		if fields[i].Relation {
			continue
		}
		def, ok := defs[fields[i].Name]
		if !ok {
			return fmt.Errorf("%s.ResourceDefinition missing field definition for %s", typeName, fields[i].Name)
		}
		if def.JSONName != "" {
			fields[i].API = def.JSONName
		}
		if def.DBColumn != "" {
			fields[i].Column = def.DBColumn
		}
		fields[i].DataType = def.DataType
		if def.GoType != "" {
			fields[i].GoType = def.GoType
		} else if def.DataType != "" {
			fields[i].GoType = defaultGoTypeForMetadataType(def.DataType, def.Nullable)
		}
		if def.GORMOptions != "" {
			attrs := parseGormAttrs(def.GORMOptions)
			fields[i].GormType = attrs.Type
			fields[i].GormSize = attrs.Size
			fields[i].GormNotNull = attrs.NotNull
			fields[i].GormPrimaryKey = attrs.PrimaryKey
			fields[i].GormDefault = attrs.Default
			fields[i].Checks = attrs.Checks
			fields[i].Index = attrs.Index
			fields[i].IndexName = attrs.IndexName
			fields[i].IndexPriority = attrs.IndexPriority
			fields[i].IndexSpecs = attrs.IndexSpecs
			fields[i].UniqueIndex = attrs.UniqueIndex
			fields[i].UniquePriority = attrs.UniquePriority
			fields[i].UniqueSpecs = attrs.UniqueSpecs
			fields[i].Unique = attrs.Unique
			fields[i].FKTable = attrs.FKTable
			fields[i].FKColumn = attrs.FKColumn
			fields[i].FKOnDelete = attrs.FKOnDelete
			fields[i].FKOnUpdate = attrs.FKOnUpdate
		}
		fields[i].NullableSet = def.NullableSet
		fields[i].Nullable = def.Nullable
		fields[i].Search = def.Filterable
		fields[i].Root = def.Filterable || def.Sortable
		fields[i].Patch = def.Patchable
		fields[i].InputCreate = def.Creatable
		fields[i].InputUpdate = def.Updatable
		fields[i].Sensitive = def.Sensitive
		fields[i].RespSet = true
		fields[i].Resp = def.Responseable
		fields[i].RequiredSet = true
		fields[i].Required = def.Required
	}
	return nil
}

func applyManualRelationshipDefinitions(typeName string, fields []fieldInfo, defs map[string]manualRelationshipDefinition) error {
	if len(defs) == 0 {
		return nil
	}
	byName := make(map[string]*fieldInfo, len(fields))
	for i := range fields {
		byName[fields[i].Name] = &fields[i]
	}
	for relName, def := range defs {
		if def.FieldName == "" || def.ResponseMapper == "" {
			continue
		}
		field := byName[def.FieldName]
		if field == nil {
			return fmt.Errorf("%s.ResourceDefinition relationship %s references missing field %s", typeName, relName, def.FieldName)
		}
		field.Relation = true
		field.MapFunc = def.ResponseMapper
		if relName != "" {
			field.API = relName
		}
	}
	return nil
}
