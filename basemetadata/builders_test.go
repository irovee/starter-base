package basemetadata

import (
	"strings"
	"testing"
)

func TestNullableUUIDPointerFieldUsesPointerProjection(t *testing.T) {
	field := NullableUUIDPointerField("MembershipID", "membership_id", "index", false, true, true, false)
	if field.GoType != "*string" || !field.Nullable {
		t.Fatalf("nullable UUID projection = (%q, %t), want (*string, true)", field.GoType, field.Nullable)
	}
}

func TestResourceAPICollectionPath(t *testing.T) {
	resource := ResourceDefinition{TableName: "order_items"}
	if got := ResourceAPICollectionPath(resource); got != "/v1/order-items" {
		t.Fatalf("default collection path = %q, want %q", got, "/v1/order-items")
	}
	if got := ResourceAPIRoutePath(resource); got != "/order-items" {
		t.Fatalf("default route path = %q, want %q", got, "/order-items")
	}

	resource = WithAPICollectionPath(resource, " /v1/items ")
	if got := ResourceAPICollectionPath(resource); got != "/v1/items" {
		t.Fatalf("explicit collection path = %q, want %q", got, "/v1/items")
	}
	if got := ResourceAPIRoutePath(resource); got != "/items" {
		t.Fatalf("explicit route path = %q, want %q", got, "/items")
	}
}

func TestResourceAPICollectionPathSupportsLegacyFrontendEndpoint(t *testing.T) {
	resource := ResourceDefinition{
		TableName: "order_items",
		Frontend:  FrontendDefinition{Endpoint: "/v1/items"},
	}
	if got := ResourceAPICollectionPath(resource); got != "/v1/items" {
		t.Fatalf("legacy frontend endpoint = %q, want %q", got, "/v1/items")
	}
}

func TestScopeFieldDoesNotMakeScopeUnique(t *testing.T) {
	field := ScopeField("tenant_id", "widgets", "TenantID")
	if strings.Contains(strings.ToLower(field.GORMOptions), "unique") {
		t.Fatalf("scope ownership must allow multiple rows per scope: %q", field.GORMOptions)
	}
}

func tenantTestScope() TenantDefinition {
	return TenantDefinition{Enabled: true, Column: "tenant_id", Required: true, Header: "X-TENANT-ID", FieldName: "TenantID"}
}

func TestBaseScopedResourceBuildsStandardContracts(t *testing.T) {
	resource := BaseScopedResource("Article", "articles", tenantTestScope(), map[string]FieldDefinition{
		"title": StringField("Title", "title", "size:200;not null", true, true, true, true, true),
	})

	if resource.Name != "Article" || resource.TableName != "articles" || resource.PrimaryKey != "id" {
		t.Fatalf("unexpected resource identity: %#v", resource)
	}
	if resource.Tenant == nil || !resource.Tenant.Enabled || !resource.Tenant.Required || resource.Tenant.FieldName != "TenantID" {
		t.Fatalf("scope contract was not applied: %#v", resource.Tenant)
	}
	if resource.SoftDelete == nil || !resource.SoftDelete.Enabled || resource.SoftDelete.Column != "deleted_at" {
		t.Fatalf("soft delete contract was not applied: %#v", resource.SoftDelete)
	}
	if resource.Pagination == nil || resource.Pagination.Mode != "cursor" || resource.Pagination.CursorCol != "id" {
		t.Fatalf("pagination contract was not applied: %#v", resource.Pagination)
	}
	if len(resource.QueryWorkloads) != 1 || !resource.QueryWorkloads[0].UsesPrimaryKey || resource.QueryWorkloads[0].Order[0].Field != "id" {
		t.Fatalf("UUIDv7 list workload was not applied: %#v", resource.QueryWorkloads)
	}
	if resource.Fields["created_at"].Sortable || resource.Fields["updated_at"].Sortable {
		t.Fatalf("audit timestamps must be workload-sortable only")
	}
	if resource.Fields["tenant_id"].Requestable || resource.Fields["tenant_id"].Creatable || resource.Fields["tenant_id"].Updatable || resource.Fields["tenant_id"].Patchable {
		t.Fatalf("scope field must not be client writable: %#v", resource.Fields["tenant_id"])
	}
	if !resource.Fields["deleted_at"].Responseable {
		t.Fatalf("deleted_at should be responseable by default")
	}
	for _, key := range []string{"created_by", "updated_by"} {
		field, ok := resource.Fields[key]
		if !ok {
			t.Fatalf("%s audit actor field was not applied", key)
		}
		if field.Requestable || field.Creatable || field.Updatable || field.Patchable || field.Responseable || field.Selectable {
			t.Fatalf("%s audit actor must remain internal: %#v", key, field)
		}
		if field.DataType != UUID || field.GORMOptions != "type:uuid;not null" {
			t.Fatalf("%s audit actor persistence contract mismatch: %q", key, field.GORMOptions)
		}
	}
	if err := ValidateResourceDefinition(resource); err != nil {
		t.Fatalf("resource definition invalid: %v", err)
	}
	if err := ValidateTenantIsolation(resource); err != nil {
		t.Fatalf("scope isolation invalid: %v", err)
	}
}

func TestBaseScopedResourceAllowsDeletedAtResponseOverride(t *testing.T) {
	resource := BaseScopedResource("Article", "articles", tenantTestScope(), nil, WithDeletedAtResponseable(false))
	if resource.Fields["deleted_at"].Responseable {
		t.Fatalf("deleted_at response visibility override was ignored")
	}
}

func TestBaseScopedResourceAllowsScopeCompoundIndex(t *testing.T) {
	resource := BaseScopedResource("Balance", "balances", tenantTestScope(), nil,
		WithScopeGORMOptions("uniqueIndex:ux_balances_scope,priority:1"),
	)

	scope := resource.Fields["tenant_id"]
	if got, want := scope.GORMOptions, "type:uuid;not null;index:idx_balances_scope;uniqueIndex:ux_balances_scope,priority:1"; got != want {
		t.Fatalf("scope GORM options = %q, want %q", got, want)
	}
	if scope.Requestable || scope.Creatable || scope.Updatable || scope.Patchable {
		t.Fatal("scope field became client writable")
	}
}

func TestBaseScopedResourceSupportsParentAwareIdentityAndWorkloadIndexes(t *testing.T) {
	resource := BaseScopedResource("Version", "versions", tenantTestScope(), map[string]FieldDefinition{
		"parent_id": WithScopeParentIdentity(
			ScopedReferenceField("ParentID", "parent_id", "Parent", "name", "parents", "tenant_id", "not null", true, true, true, true, false),
			"ux_versions_id_parent_tenant",
		),
	}, WithScopeParentIdentityUnique("parent_id", "ux_versions_id_parent_tenant"), WithWorkloadIndexes())

	if resource.IndexPolicy != IndexPolicyWorkload {
		t.Fatalf("index policy = %q", resource.IndexPolicy)
	}
	if got := resource.Fields["id"].GORMOptions; !strings.Contains(got, "uniqueIndex:ux_versions_id_parent_tenant,priority:1") {
		t.Fatalf("id options = %q", got)
	}
	if got := resource.Fields["parent_id"].GORMOptions; !strings.Contains(got, "uniqueIndex:ux_versions_id_parent_tenant,priority:2") {
		t.Fatalf("parent options = %q", got)
	}
	if got := resource.Fields["tenant_id"].GORMOptions; !strings.Contains(got, "uniqueIndex:ux_versions_id_parent_tenant,priority:3") {
		t.Fatalf("scope options = %q", got)
	}
}

func TestScopedParentReferenceField(t *testing.T) {
	field := ScopedParentReferenceField("ActiveVersionID", "active_version_id", "Version", "version_number", "versions", "tenant_id", "id", "parent_id", "index", false, false, true, true, false)
	want := "fk_columns:active_version_id,id,tenant_id;fk:versions(id,parent_id,tenant_id)"
	if !strings.Contains(field.GORMOptions, want) {
		t.Fatalf("gorm options %q do not contain %q", field.GORMOptions, want)
	}
}

func TestFieldBuildersSetEnumReferenceAndNumericValidation(t *testing.T) {
	idField := StringIDField("primaryKey;size:36")
	if idField.Name != "ID" || idField.JSONName != "id" || !idField.Responseable || !idField.Selectable || idField.Sortable {
		t.Fatalf("string ID metadata was not built: %#v", idField)
	}

	tenantField := ScopeReferenceField("TenantID", "tenant_id", "Tenant", "size:36;not null;index")
	if tenantField.Reference == nil || tenantField.Reference.Resource != "Tenant" || tenantField.Responseable || !tenantField.Filterable || tenantField.Requestable {
		t.Fatalf("scope reference metadata was not built: %#v", tenantField)
	}

	enumField := EnumField("Status", "status", "article_status", "size:40", []string{"draft", "published"}, true, true, true, true, true)
	if enumField.Enum == nil || enumField.Enum.Name != "article_status" || len(enumField.Enum.Values) != 2 {
		t.Fatalf("enum metadata was not built: %#v", enumField.Enum)
	}

	nullableString := NullableStringField("ProviderRef", "provider_ref", "size:120", false, true, true, true, true)
	if !nullableString.Nullable || nullableString.Required || !nullableString.Requestable || !nullableString.Responseable || !nullableString.Filterable || !nullableString.Sortable {
		t.Fatalf("nullable string metadata was not built: %#v", nullableString)
	}

	refField := RefField("AuthorID", "author_id", "Author", "size:36", true, true, true)
	if refField.Reference == nil || refField.Reference.Resource != "Author" || refField.Reference.ValueField != "id" {
		t.Fatalf("reference metadata was not built: %#v", refField.Reference)
	}
	refField = WithReferenceLookup(refField, ReferenceLookupDefinition{Mode: "autocomplete", SelectThreshold: 50})
	if refField.Reference.Lookup == nil || refField.Reference.Lookup.Mode != "autocomplete" || refField.Reference.Lookup.SelectThreshold != 50 {
		t.Fatalf("reference lookup metadata was not built: %#v", refField.Reference.Lookup)
	}

	intField := IntField("Priority", "priority", "not null;default:0", true, true, true, true)
	if len(intField.Validation) != 1 || intField.Validation[0].Type != "min" || intField.Validation[0].Value != 0 {
		t.Fatalf("int validation was not built: %#v", intField.Validation)
	}

	longField := LongField("Views", "views", "not null;default:0", true, true, true, true)
	if longField.DataType != LONG || longField.GoType != "int64" || len(longField.Validation) != 1 {
		t.Fatalf("long metadata was not built: %#v", longField)
	}

	nullableInt := IntegerField("RetryAfterSeconds", "retry_after_seconds", "index", true, false, false, true, true, true, 0)
	if nullableInt.GoType != "*int" || !nullableInt.Nullable || nullableInt.Requestable || !nullableInt.Responseable || !nullableInt.Filterable || !nullableInt.Sortable {
		t.Fatalf("explicit integer metadata was not built: %#v", nullableInt)
	}

	boolean := BooleanField("Active", "active", "not null;default:true;index", true, true, true, true)
	if boolean.DataType != BOOLEAN || !boolean.Requestable || !boolean.Responseable || !boolean.Filterable || !boolean.Sortable {
		t.Fatalf("boolean metadata was not built: %#v", boolean)
	}

	decimal := DecimalField("Capital", "capital", "type:numeric(30,10)", false, true, true, true, true, true)
	if decimal.GoType != "float64" || !decimal.Required || len(decimal.Validation) != 1 || decimal.Validation[0].Type != "min" {
		t.Fatalf("decimal metadata was not built: %#v", decimal)
	}
	exact := ExactDecimalField("Amount", "amount", "type:numeric(24,8)", false, true, true, true, true, true, true)
	if exact.GoType != "decimal.Decimal" || !exact.Required || len(exact.Validation) != 1 {
		t.Fatalf("exact decimal metadata was not built: %#v", exact)
	}

	signed := SignedDecimalField("PnL", "pnl", "type:numeric(30,10)", true, false, false, true, true, true)
	if signed.GoType != "*float64" || !signed.Nullable || len(signed.Validation) != 0 {
		t.Fatalf("signed decimal metadata was not built: %#v", signed)
	}

	percent := PercentField("AllocationPct", "allocation_pct", "type:numeric(10,6)", false, true, true, true, true, true)
	if len(percent.Validation) != 2 || percent.Validation[1].Type != "max" || percent.Validation[1].Value != 1 {
		t.Fatalf("percent metadata was not built: %#v", percent.Validation)
	}

	date := DateField("DateFrom", "date_from", "not null;index", false, true, true, true, true, true)
	if date.DataType != DATE || date.GoType != "time.Time" || !date.Required || !date.Creatable || !date.Patchable {
		t.Fatalf("date metadata was not built: %#v", date)
	}
	timeOfDay := TimeField("StartsAt", "starts_at", "not null", false, true, true, true, true, true)
	if timeOfDay.DataType != TIME || timeOfDay.GoType != "string" || timeOfDay.GORMOptions != "type:time;not null" || !timeOfDay.Required {
		t.Fatalf("time metadata was not built: %#v", timeOfDay)
	}

	stringList := StringListJSONField("Permissions", "permissions", "type:jsonb;not null", true, true, false)
	if stringList.DataType != JSON || stringList.GoType != "[]string" || !stringList.Requestable || !stringList.Responseable || stringList.Filterable {
		t.Fatalf("string-list JSON metadata was not built: %#v", stringList)
	}

	vector := VectorField("Embedding", "embedding", 1536, "cosine")
	if vector.DataType != VECTOR || vector.GoType != "*pgvector.Vector" || vector.Vector == nil || vector.Vector.Dimensions != 1536 || vector.Requestable || vector.Responseable {
		t.Fatalf("vector metadata was not built: %#v", vector)
	}
	variable := VariableVectorField("Embedding", "embedding", []int{768, 1536}, "cosine")
	if variable.Vector == nil || variable.Vector.Index != "hnsw_partial" || len(variable.Vector.AllowedDimensions) != 2 {
		t.Fatalf("variable vector metadata was not built: %#v", variable)
	}
}

func TestExplicitFieldBuildersPreserveVisibilityContracts(t *testing.T) {
	refField := ReferenceField("AccountID", "account_id", "Account", "name", "size:36;index", false, false, true, true, false)
	if !strings.Contains(refField.GORMOptions, "default:null") {
		t.Fatalf("optional UUID reference gorm options = %q, want default:null", refField.GORMOptions)
	}
	if refField.Reference == nil || refField.Reference.LabelField != "name" {
		t.Fatalf("reference label metadata was not built: %#v", refField.Reference)
	}
	if !refField.Nullable || refField.Requestable || !refField.Responseable || !refField.Filterable || refField.Required {
		t.Fatalf("reference visibility was not preserved: %#v", refField)
	}

	requiredRef := ReferenceField("OrderID", "order_id", "Order", "id", "size:36;not null", true, true, true, true, false)
	if requiredRef.Nullable || !requiredRef.Required || !requiredRef.Creatable || !requiredRef.Patchable {
		t.Fatalf("required reference visibility was not preserved: %#v", requiredRef)
	}

	stringRef := StringReferenceField("LegacyAccountID", "legacy_account_id", "LegacyAccount", "id", "size:36;index", false, true, true, true, false)
	if stringRef.DataType != STRING || strings.Contains(stringRef.GORMOptions, "type:uuid") || !strings.Contains(stringRef.GORMOptions, "default:null") {
		t.Fatalf("string reference gorm options = %q, want opaque string with nullable default", stringRef.GORMOptions)
	}

	domain := DomainNameField("PasskeyRelyingPartyID", "passkey_relying_party_id", "size:253;not null", true, true, true, true, true)
	if domain.DataType != STRING || strings.Contains(domain.GORMOptions, "type:uuid") || len(domain.Validation) != 1 || domain.Validation[0].Type != "hostname" {
		t.Fatalf("domain-name metadata was not preserved: %#v", domain)
	}

	when := DateTimeField("DeliveredAt", "delivered_at", "index", true, false, true, true, true, true)
	if when.GoType != "*time.Time" || !when.Nullable || when.Requestable || !when.Responseable || !when.Filterable || !when.Sortable || !when.Selectable {
		t.Fatalf("datetime metadata was not preserved: %#v", when)
	}

	actor := AuditActorField("CreatedBy", "created_by")
	if actor.Responseable || actor.Selectable || actor.Requestable {
		t.Fatalf("audit actor should stay internal: %#v", actor)
	}
	if actor.DataType != UUID || actor.GORMOptions != "type:uuid;not null" {
		t.Fatalf("audit actor persistence contract mismatch: %#v", actor)
	}

	secret := SensitiveStringField("Destination", "destination", "size:500;not null", true)
	if !secret.Sensitive || !secret.Requestable || secret.Responseable || secret.Filterable || secret.Sortable || secret.Selectable || !secret.Required {
		t.Fatalf("sensitive string visibility was not preserved: %#v", secret)
	}

	internalSecret := InternalSensitiveStringField("SecretHash", "secret_hash", "type:text")
	if !internalSecret.Sensitive || internalSecret.Requestable || internalSecret.Creatable || internalSecret.Updatable || internalSecret.Patchable || internalSecret.Responseable || internalSecret.Filterable || internalSecret.Sortable || internalSecret.Selectable {
		t.Fatalf("internal sensitive string must remain repository-only: %#v", internalSecret)
	}

	nullableSecret := SensitiveNullableStringField("ReviewedBy", "reviewed_by", "size:120", false)
	if !nullableSecret.Sensitive || !nullableSecret.Nullable || nullableSecret.Required || !nullableSecret.Requestable || nullableSecret.Responseable || nullableSecret.Selectable {
		t.Fatalf("nullable sensitive string visibility was not preserved: %#v", nullableSecret)
	}
}

func TestGovernedFieldBuilders(t *testing.T) {
	field := StringField("TimezoneID", "timezone_id", "size:64;index", false, true, true, true, true)
	field = WithSystemCatalog(field, ControlAutocomplete, "timezones")
	field = WithRuleEligibility(field, true, "eq", "in")
	if field.Presentation == nil || field.Presentation.Options == nil || field.Presentation.Options.Catalog != "timezones" {
		t.Fatalf("system catalog presentation was not built: %#v", field.Presentation)
	}
	if field.Rule == nil || !field.Rule.Eligible || !field.Rule.Indexed || len(field.Rule.Operators) != 2 {
		t.Fatalf("rule metadata was not built: %#v", field.Rule)
	}
}

func TestWithResourceOptionsBuildsIndependentCrossModuleSource(t *testing.T) {
	field := ReferenceField("LegalEntityID", "legal_entity_id", "LegalEntity", "name", "not null;index", true, true, true, true, true)
	field = WithResourceOptions(field, ControlAutocomplete, OptionSourceDefinition{
		ModuleKey:           " auth ",
		Endpoint:            " /v1/legal-entities ",
		ValueField:          " id ",
		LabelField:          " name ",
		SearchFields:        []string{"name", "code"},
		Permission:          " auth.legal_entity.read ",
		QuickCreateDisabled: true,
	})
	if field.Reference == nil || field.Reference.Resource != "LegalEntity" {
		t.Fatalf("persistence reference was not preserved: %#v", field.Reference)
	}
	if field.Presentation == nil || field.Presentation.Options == nil {
		t.Fatalf("resource option source was not built: %#v", field.Presentation)
	}
	source := field.Presentation.Options
	if source.Kind != OptionSourceResource || source.ModuleKey != "auth" || source.Endpoint != "/v1/legal-entities" || source.Permission != "auth.legal_entity.read" {
		t.Fatalf("resource option source mismatch: %#v", source)
	}
	if !source.QuickCreateDisabled || len(source.SearchFields) != 2 {
		t.Fatalf("resource option behavior mismatch: %#v", source)
	}
}

func TestWithRuleParameterSourcePreservesPresentation(t *testing.T) {
	field := WithPresentation(JSONField("Rules", "rules", "type:jsonb", true, true, false), FieldPresentationDefinition{Control: ControlRuleBuilder})
	field = WithRuleParameterSource(field, "hr", "/v1/employee-rule-parameters", "hr.employee.read")
	if field.Presentation == nil || field.Presentation.Control != ControlRuleBuilder || field.Presentation.RuleParameters == nil {
		t.Fatalf("rule parameter source was not built: %#v", field.Presentation)
	}
	if field.Presentation.RuleParameters.ModuleKey != "hr" || field.Presentation.RuleParameters.Permission != "hr.employee.read" {
		t.Fatalf("rule parameter source mismatch: %#v", field.Presentation.RuleParameters)
	}
}

func TestAccrualPolicyFieldUsesStructuredBuilder(t *testing.T) {
	field := AccrualPolicyField("AccrualPolicy", "accrual_policy", "type:jsonb", true, true)
	if field.DataType != JSON || field.Presentation == nil || field.Presentation.Control != ControlAccrualPolicyBuilder {
		t.Fatalf("accrual policy field mismatch: %#v", field)
	}
}

func TestBaseGlobalResourceUsesStandardNonTenantShape(t *testing.T) {
	resource := BaseGlobalResource("Bank", "banks", map[string]FieldDefinition{"name": StringField("Name", "name", "not null", true, true, true, true, true)})
	if resource.Tenant != nil || resource.SoftDelete == nil || resource.Fields["id"].JSONName != "id" || resource.Fields["created_at"].JSONName != "created_at" {
		t.Fatalf("unexpected global resource shape: %#v", resource)
	}
}

func TestCreateOnlyField(t *testing.T) {
	field := CreateOnlyField(StringField("Code", "code", "not null", true, true, true, true, true))
	if !field.Creatable || !field.Requestable || field.Updatable || field.Patchable {
		t.Fatalf("unexpected create-only capabilities: %+v", field)
	}
}

func TestSystemUUIDFieldIsServerOwnedNativeUUID(t *testing.T) {
	field := SystemUUIDField("ActorUserID", "actor_user_id", "not null;index", false, true, true, true)
	if field.DataType != UUID || field.Requestable || field.Creatable || field.Updatable || field.Patchable || field.Nullable {
		t.Fatalf("unexpected system UUID capabilities: %+v", field)
	}
	if !strings.Contains(field.GORMOptions, "type:uuid") || !strings.Contains(field.GORMOptions, "not null") {
		t.Fatalf("system UUID must use native uuid storage: %q", field.GORMOptions)
	}
}
