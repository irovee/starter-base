package eav

// EAVable marks a domain entity as supporting custom-field value tables.
//
// The intended model is:
// - Each EAVable entity has its own value tables, for example:
//   - <entity>_custom_text_values
//   - <entity>_custom_number_values
//   - <entity>_custom_temporal_values
//   - <entity>_custom_reference_values
//
// Field definitions live in Master Data. Transactional values stay with the
// module that owns the entity.
type EAVable interface {
	// EAVEntityName returns the canonical entity name used for table naming.
	// Example: "users" -> users_number_values, users_string_values, users_date_values.
	EAVEntityName() string
}

// ValueTableNames returns the per-entity value table names.
type ValueTables struct {
	EntityType        string
	IdentityColumn    string
	IncludeEntityType bool
	Text              string
	Number            string
	Temporal          string
	Reference         string
}

func TypedValueTableNames(entityName string) ValueTables {
	return ConfiguredValueTableNames(entityName, "entity_id", true)
}

func ConfiguredValueTableNames(entityName, identityColumn string, includeEntityType bool) ValueTables {
	if identityColumn == "" {
		identityColumn = "entity_id"
	}
	return ValueTables{
		EntityType:        entityName,
		IdentityColumn:    identityColumn,
		IncludeEntityType: includeEntityType,
		Text:              entityName + "_custom_text_values",
		Number:            entityName + "_custom_number_values",
		Temporal:          entityName + "_custom_temporal_values",
		Reference:         entityName + "_custom_reference_values",
	}
}

// ValueTableNames preserves the three-value API for older callers while using
// the locked custom-field table groups.
func ValueTableNames(entityName string) (numberTable, stringTable, dateTable string) {
	tables := TypedValueTableNames(entityName)
	return tables.Number, tables.Text, tables.Temporal
}
