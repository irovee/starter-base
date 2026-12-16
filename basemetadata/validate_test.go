package basemetadata

import (
	"strings"
	"testing"
)

func TestValidateResourceDefinitionRejectsInvalidDefinitions(t *testing.T) {
	err := ValidateResourceDefinition(ResourceDefinition{Name: "Test", TableName: "tests", PrimaryKey: "id"})
	if err == nil || !strings.Contains(err.Error(), "fields are required") {
		t.Fatalf("expected fields error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.Sensitive = true
		field.Responseable = true
		def.Fields["name"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "cannot be sensitive and responseable") {
		t.Fatalf("expected sensitive response error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.DataType = "BAD"
		def.Fields["name"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "invalid data type") {
		t.Fatalf("expected data type error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.Required = true
		field.Nullable = true
		def.Fields["name"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "cannot be required and nullable") {
		t.Fatalf("expected required nullable error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.JSONName = "id"
		def.Fields["name"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "duplicates json name") {
		t.Fatalf("expected duplicate json name error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.DataType = ENUM
		field.Enum = &EnumDefinition{Name: "Status", Values: []EnumValue{{Value: "ACTIVE"}, {Value: "ACTIVE"}}}
		def.Fields["name"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "enum duplicates value") {
		t.Fatalf("expected duplicate enum error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		rel := def.Relationships["children"]
		rel.RelationType = MANY_TO_MANY
		def.Relationships["children"] = rel
	}))
	if err == nil || !strings.Contains(err.Error(), "join table is required") {
		t.Fatalf("expected many-to-many join table error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.Relationships["name"] = RelationshipDefinition{
			Name:           "name",
			TargetResource: "Name",
			RelationType:   MANY_TO_ONE,
			JoinType:       LEFT,
			JoinConfig: JoinConfig{
				SourceColumn: "tests.name_id",
				TargetColumn: "names.id",
			},
			Selectable: true,
		}
		def.AllowedPaths["name"] = PathDefinition{Path: "name", Selectable: true}
	}))
	if err == nil || !strings.Contains(err.Error(), "conflicts with field") {
		t.Fatalf("expected relationship field collision error, got %v", err)
	}
}

func TestValidateResourceDefinitionAcceptsConfiguredEAVSQLTypes(t *testing.T) {
	definition := validResourceDefinition(func(def *ResourceDefinition) {
		def.EAV = &EAVDefinition{Enabled: true, EntityName: "tests", IdentifierSQLType: "VARCHAR(36)", ActorSQLType: "VARCHAR(64)"}
	})
	if err := ValidateResourceDefinition(definition); err != nil {
		t.Fatalf("expected configured EAV SQL types to be valid: %v", err)
	}
}

func TestValidateResourceDefinitionQueryWorkloads(t *testing.T) {
	valid := validResourceDefinition(func(def *ResourceDefinition) {
		def.QueryWorkloads = []QueryWorkloadDefinition{{
			Name:           "crud.list.by_id",
			Purpose:        "stable UUIDv7 newest-first list",
			Order:          []SortDefinition{{Field: "id", Direction: "DESC"}},
			UsesPrimaryKey: true,
		}}
	})
	if err := ValidateResourceDefinition(valid); err != nil {
		t.Fatalf("expected valid workload: %v", err)
	}

	err := ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.QueryWorkloads = []QueryWorkloadDefinition{{Name: "bad workload", Purpose: "test", UsesPrimaryKey: true}}
	}))
	if err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("expected stable workload name error, got %v", err)
	}

	err = ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.QueryWorkloads = []QueryWorkloadDefinition{{
			Name:    "search.by_missing",
			Purpose: "test missing field validation",
			Index: &WorkloadIndexDefinition{
				Name:    "idx_tests_missing",
				Columns: []SortDefinition{{Field: "missing", Direction: "ASC"}},
			},
		}}
	}))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown field error, got %v", err)
	}
}

func TestValidateResourceDefinitionRejectsUnsafeEAVSQLTypes(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*EAVDefinition)
		expected  string
	}{
		{name: "injected identifier type", configure: func(def *EAVDefinition) { def.IdentifierSQLType = "UUID; DROP TABLE users" }, expected: "EAV identifier SQL type"},
		{name: "oversized actor type", configure: func(def *EAVDefinition) { def.ActorSQLType = "VARCHAR(1025)" }, expected: "EAV actor SQL type"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition := validResourceDefinition(func(def *ResourceDefinition) {
				def.EAV = &EAVDefinition{Enabled: true, EntityName: "tests"}
				test.configure(def.EAV)
			})
			err := ValidateResourceDefinition(definition)
			if err == nil || !strings.Contains(err.Error(), test.expected) {
				t.Fatalf("expected error containing %q, got %v", test.expected, err)
			}
		})
	}
}

func TestValidateResourceDefinitionAcceptsNestedAllowedPaths(t *testing.T) {
	err := ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.AllowedPaths["children.author"] = PathDefinition{
			Path:       "children.author",
			Selectable: true,
		}
	}))
	if err != nil {
		t.Fatalf("validate resource definition: %v", err)
	}
}

func TestValidateResourceDefinitionRejectsInvalidAPICollectionPath(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{name: "unversioned", path: "/tickets"},
		{name: "trailing slash", path: "/v1/tickets/"},
		{name: "query", path: "/v1/tickets?status=open"},
		{name: "path parameter", path: "/v1/tickets/{id}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
				def.API.CollectionPath = tt.path
			}))
			if err == nil || !strings.Contains(err.Error(), "resource API collection path") {
				t.Fatalf("expected API collection path error, got %v", err)
			}
		})
	}
}

func TestValidateResourceDefinitionRejectsFrontendAPIPathDrift(t *testing.T) {
	err := ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.API.CollectionPath = "/v1/tickets"
		def.Frontend.Endpoint = "/v1/support-tickets"
	}))
	if err == nil || !strings.Contains(err.Error(), "must match resource API collection path") {
		t.Fatalf("expected frontend API path drift error, got %v", err)
	}
}

func TestValidateResourceDefinitionAcceptsJSONStringSlice(t *testing.T) {
	err := ValidateResourceDefinition(validResourceDefinition(func(def *ResourceDefinition) {
		def.Fields["permissions"] = FieldDefinition{
			Name:         "Permissions",
			JSONName:     "permissions",
			DBColumn:     "permissions",
			DataType:     JSON,
			GoType:       "[]string",
			Responseable: true,
			Requestable:  true,
			Creatable:    true,
			Updatable:    true,
			Patchable:    true,
			Selectable:   true,
			Default:      true,
		}
	}))
	if err != nil {
		t.Fatalf("validate resource definition with []string JSON: %v", err)
	}
}

func TestValidateResourceDefinitionAcceptsReadOnlyResource(t *testing.T) {
	def := AsReadOnly(validResourceDefinition())
	if err := ValidateResourceDefinition(def); err != nil {
		t.Fatalf("validate read-only resource definition: %v", err)
	}
	if !def.ReadOnly || def.Fields["name"].Requestable || def.Fields["name"].Patchable {
		t.Fatalf("read-only helper did not remove write capabilities: %#v", def.Fields["name"])
	}
}

func TestValidateResourceDefinitionRejectsWritableReadOnlyResource(t *testing.T) {
	def := AsReadOnly(validResourceDefinition())
	field := def.Fields["name"]
	field.Requestable = true
	def.Fields["name"] = field
	err := ValidateResourceDefinition(def)
	if err == nil || !strings.Contains(err.Error(), "read-only resource field name") {
		t.Fatalf("expected read-only write capability error, got %v", err)
	}
}

func TestValidateResourceDefinitionAcceptsCommandControlledWrites(t *testing.T) {
	def := AsCommandControlled(validResourceDefinition())
	if err := ValidateResourceDefinition(def); err != nil {
		t.Fatalf("validate command-controlled resource definition: %v", err)
	}
	if !def.CommandControlled || !def.Fields["name"].Requestable || !def.Fields["name"].Patchable || !IsPublicReadOnly(def) {
		t.Fatalf("command-controlled helper lost command fields: %#v", def)
	}
}

func TestValidateTenantIsolationAcceptsGlobalResource(t *testing.T) {
	if err := ValidateTenantIsolation(validResourceDefinition()); err != nil {
		t.Fatalf("validate tenant isolation: %v", err)
	}
}

func TestValidateTenantIsolationAcceptsTenantScopedResource(t *testing.T) {
	err := ValidateTenantIsolation(validTenantResourceDefinition())
	if err != nil {
		t.Fatalf("validate tenant isolation: %v", err)
	}
}

func TestValidateTenantIsolationRejectsTenantColumnWithoutTenantScope(t *testing.T) {
	err := ValidateTenantIsolation(validResourceDefinition(addTenantField))
	if err == nil || !strings.Contains(err.Error(), "tenant scoping is disabled") {
		t.Fatalf("expected disabled tenant scoping error, got %v", err)
	}
}

func TestValidateTenantIsolationRejectsOptionalTenantScope(t *testing.T) {
	err := ValidateTenantIsolation(validTenantResourceDefinition(func(def *ResourceDefinition) {
		def.Tenant.Required = false
	}))
	if err == nil || !strings.Contains(err.Error(), "must be required") {
		t.Fatalf("expected required tenant scoping error, got %v", err)
	}
}

func TestValidateTenantIsolationRejectsMissingTenantField(t *testing.T) {
	err := ValidateTenantIsolation(validTenantResourceDefinition(func(def *ResourceDefinition) {
		delete(def.Fields, "tenant_id")
	}))
	if err == nil || !strings.Contains(err.Error(), "has no field definition") {
		t.Fatalf("expected missing tenant field error, got %v", err)
	}
}

func TestValidateTenantIsolationRejectsNullableTenantField(t *testing.T) {
	err := ValidateTenantIsolation(validTenantResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["tenant_id"]
		field.Nullable = true
		def.Fields["tenant_id"] = field
	}))
	if err == nil || !strings.Contains(err.Error(), "cannot be nullable") {
		t.Fatalf("expected nullable tenant field error, got %v", err)
	}
}

func TestValidateTenantIsolationRejectsTenantFieldNameDrift(t *testing.T) {
	err := ValidateTenantIsolation(validTenantResourceDefinition(func(def *ResourceDefinition) {
		def.Tenant.FieldName = "OrgID"
	}))
	if err == nil || !strings.Contains(err.Error(), "does not match tenant field name") {
		t.Fatalf("expected tenant field name drift error, got %v", err)
	}
}

func validResourceDefinition(mutators ...func(*ResourceDefinition)) ResourceDefinition {
	def := ResourceDefinition{
		Name:       "Test",
		TableName:  "tests",
		PrimaryKey: "id",
		Fields: map[string]FieldDefinition{
			"id": {
				Name:         "ID",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     STRING,
				Responseable: true,
				Selectable:   true,
			},
			"name": {
				Name:         "Name",
				JSONName:     "name",
				DBColumn:     "name",
				DataType:     STRING,
				Responseable: true,
				Selectable:   true,
				Requestable:  true,
				Patchable:    true,
			},
		},
		Relationships: map[string]RelationshipDefinition{
			"children": {
				Name:           "children",
				TargetResource: "Child",
				ResponseMapper: "child.ToResponse",
				Collection:     true,
				RelationType:   ONE_TO_MANY,
				JoinType:       LEFT,
				JoinConfig: JoinConfig{
					SourceColumn: "tests.id",
					TargetColumn: "children.test_id",
				},
				Selectable: true,
			},
		},
		AllowedPaths: map[string]PathDefinition{
			"children": {
				Path:       "children",
				Selectable: true,
			},
		},
	}
	for _, mutate := range mutators {
		mutate(&def)
	}
	return def
}

func validTenantResourceDefinition(mutators ...func(*ResourceDefinition)) ResourceDefinition {
	def := validResourceDefinition(addTenantField)
	def.Tenant = &TenantDefinition{
		Enabled:   true,
		Column:    "tenant_id",
		Required:  true,
		Header:    "X-TENANT-ID",
		FieldName: "TenantID",
	}
	for _, mutate := range mutators {
		mutate(&def)
	}
	return def
}

func addTenantField(def *ResourceDefinition) {
	def.Fields["tenant_id"] = FieldDefinition{
		Name:         "TenantID",
		JSONName:     "tenant_id",
		DBColumn:     "tenant_id",
		DataType:     UUID,
		GoType:       "tenant.ID",
		Responseable: true,
		Selectable:   true,
		Filterable:   true,
		Sortable:     true,
	}
}

func TestValidateResourceDefinitionAccessContract(t *testing.T) {
	valid := validTenantResourceDefinition(func(def *ResourceDefinition) {
		def.Fields["legal_entity_id"] = ReferenceField("LegalEntityID", "legal_entity_id", "LegalEntity", "Legal entity", "not null;index", true, true, true, true, true)
		access := FixedScopeAccess("legal_entity", "legal_entity_id", AccessFinancial)
		def.Access = &access
	})
	if err := ValidateResourceDefinition(valid); err != nil {
		t.Fatalf("valid access contract: %v", err)
	}

	invalid := valid
	invalid.Access = &AccessDefinition{Scope: ScopeDefinition{Mode: ScopeFixed, Type: "legal_entity", IDField: "missing"}, Sensitivity: AccessFinancial}
	if err := ValidateResourceDefinition(invalid); err == nil {
		t.Fatal("expected missing scope field validation error")
	}

	unscoped := validResourceDefinition()
	unscoped.Access = &AccessDefinition{Scope: ScopeDefinition{Mode: ScopeTenant}, Sensitivity: AccessStandard}
	if err := ValidateResourceDefinition(unscoped); err == nil {
		t.Fatal("expected mandatory tenant validation error")
	}
}

func TestValidateResourceDefinitionGovernedPresentationAndRules(t *testing.T) {
	valid := validResourceDefinition(func(def *ResourceDefinition) {
		field := def.Fields["name"]
		field.Filterable = true
		field.Selectable = true
		field.Presentation = &FieldPresentationDefinition{
			Control: ControlAutocomplete,
			Options: &OptionSourceDefinition{Kind: OptionSourceSystemCatalog, Catalog: "timezones"},
		}
		field.Rule = &RuleFieldDefinition{Eligible: true, Indexed: true, Operators: []string{"eq", "in", "not_contains", "contains_any", "contains_all"}}
		def.Fields["name"] = field
	})
	if err := ValidateResourceDefinition(valid); err != nil {
		t.Fatalf("valid governed field: %v", err)
	}

	missingCatalog := valid
	field := missingCatalog.Fields["name"]
	field.Presentation.Options.Catalog = ""
	missingCatalog.Fields["name"] = field
	if err := ValidateResourceDefinition(missingCatalog); err == nil || !strings.Contains(err.Error(), "system option catalog is required") {
		t.Fatalf("expected catalog validation error, got %v", err)
	}

	unindexed := valid
	field = unindexed.Fields["name"]
	field.Presentation = &FieldPresentationDefinition{
		Control: ControlAutocomplete,
		Options: &OptionSourceDefinition{Kind: OptionSourceSystemCatalog, Catalog: "timezones"},
	}
	field.Rule = &RuleFieldDefinition{Eligible: true, Operators: []string{"eq"}}
	unindexed.Fields["name"] = field
	if err := ValidateResourceDefinition(unindexed); err == nil || !strings.Contains(err.Error(), "without an index declaration") {
		t.Fatalf("expected rule index validation error, got %v", err)
	}
}
