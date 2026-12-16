package basemetadata

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/irovee/starter-base/auditcontract"
)

// ValidateResourceDefinition verifies the structural metadata contract used by
// generators, HTTP resources, repositories, and clients.
func ValidateResourceDefinition(r ResourceDefinition) error {
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("resource definition name is required")
	}
	if strings.TrimSpace(r.TableName) == "" {
		return fmt.Errorf("resource definition table name is required")
	}
	if strings.TrimSpace(r.PrimaryKey) == "" {
		return fmt.Errorf("resource definition primary key is required")
	}
	if r.Audit != nil {
		definition := *r.Audit
		if strings.TrimSpace(definition.Resource) == "" {
			definition.Resource = r.Name
		}
		if err := auditcontract.ValidateDefinition(definition); err != nil {
			return fmt.Errorf("resource definition audit: %w", err)
		}
	}
	if err := validateEAVDefinition(r.EAV); err != nil {
		return err
	}
	if err := validateAPICollectionPath(r); err != nil {
		return err
	}
	if len(r.Fields) == 0 {
		return fmt.Errorf("resource definition fields are required")
	}
	if _, ok := r.Fields[r.PrimaryKey]; !ok {
		return fmt.Errorf("resource definition primary key field is missing")
	}
	if err := validatePrimaryKeyDefinition(r); err != nil {
		return err
	}
	patchable := false
	jsonNames := map[string]string{}
	dbColumns := map[string]string{}
	for key, field := range r.Fields {
		if err := validateResourceField(key, field, jsonNames, dbColumns); err != nil {
			return err
		}
		if field.Patchable {
			patchable = true
		}
	}
	if !r.ReadOnly && !r.AppendOnly && !patchable {
		return fmt.Errorf("resource definition requires at least one patchable field")
	}
	if r.AppendOnly {
		for key, field := range r.Fields {
			if field.Updatable || field.Patchable {
				return fmt.Errorf("append-only resource field %s cannot expose update capabilities", key)
			}
		}
	}
	if r.Evidence != nil {
		if !r.AppendOnly || r.SoftDelete != nil || !r.DeleteDisabled {
			return fmt.Errorf("evidence resource must be append-only with deletion and soft deletion disabled")
		}
		for _, key := range []string{r.Evidence.SourceEventField, r.Evidence.ContentHashField, r.Evidence.SupersedesField, "retention_reference", "legal_hold_reference"} {
			if _, exists := r.Fields[key]; !exists {
				return fmt.Errorf("evidence resource field %s is required", key)
			}
		}
		source := r.Fields[r.Evidence.SourceEventField]
		if source.DataType != r.Evidence.SourceEventType || (source.DataType != UUID && source.DataType != STRING) {
			return fmt.Errorf("evidence source event field must use its declared UUID or STRING type")
		}
		if !source.Required || !source.Creatable || source.Nullable {
			return fmt.Errorf("evidence source event field must be required and creatable")
		}
		if source.DataType == STRING && !regexp.MustCompile(`(?:^|;)size:[1-9][0-9]*(?:;|$)`).MatchString(source.GORMOptions) {
			return fmt.Errorf("external evidence source event field must declare a positive size")
		}
	}
	if r.AsyncOperation != nil {
		if !r.CommandControlled {
			return fmt.Errorf("async operation resource must be command controlled")
		}
		for _, key := range []string{r.AsyncOperation.StatusField, r.AsyncOperation.VersionField, "operation_type", "idempotency_key", "correlation_id", "requested_at"} {
			if _, exists := r.Fields[key]; !exists {
				return fmt.Errorf("async operation resource field %s is required", key)
			}
		}
		status := r.Fields[r.AsyncOperation.StatusField]
		if status.Enum == nil || len(status.Enum.Values) == 0 {
			return fmt.Errorf("async operation status field must declare an enum")
		}
		allowedCategories := map[string]bool{"requested": true, "running": true, "succeeded": true, "failed": true, "cancelled": true}
		for _, value := range status.Enum.Values {
			category, exists := r.AsyncOperation.StateMapping[value.Value]
			if !exists || !allowedCategories[category] {
				return fmt.Errorf("async operation status %s requires a valid Base lifecycle mapping", value.Value)
			}
		}
		if len(r.AsyncOperation.StateMapping) != len(status.Enum.Values) {
			return fmt.Errorf("async operation lifecycle mapping must exactly cover status enum values")
		}
	}
	if r.ReadOnly {
		for key, field := range r.Fields {
			if field.Requestable || field.Creatable || field.Updatable || field.Patchable || field.Required {
				return fmt.Errorf("read-only resource field %s cannot expose request or write capabilities", key)
			}
		}
	}
	for name, rel := range r.Relationships {
		if fieldKey, ok := jsonNames[name]; ok {
			return fmt.Errorf("resource relationship %s conflicts with field json name on %s", name, fieldKey)
		}
		if _, ok := r.Fields[name]; ok {
			return fmt.Errorf("resource relationship %s conflicts with field key", name)
		}
		if err := validateRelationship(name, rel); err != nil {
			return err
		}
	}
	for path, allowed := range r.AllowedPaths {
		if err := validateAllowedPath(r, path, allowed); err != nil {
			return err
		}
	}
	if r.Tenant != nil {
		if err := validateTenantDefinition(r, *r.Tenant); err != nil {
			return err
		}
	}
	if r.SoftDelete != nil {
		if err := validateSoftDeleteDefinition(r, *r.SoftDelete); err != nil {
			return err
		}
	}
	if r.Pagination != nil {
		if err := validatePaginationDefinition(r, *r.Pagination); err != nil {
			return err
		}
	}
	if err := validateQueryWorkloads(r); err != nil {
		return err
	}
	if r.Access != nil {
		if err := validateAccessDefinition(r, *r.Access); err != nil {
			return err
		}
	}
	return nil
}

var workloadNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

func validateQueryWorkloads(resource ResourceDefinition) error {
	seen := map[string]bool{}
	for _, workload := range resource.QueryWorkloads {
		name := strings.TrimSpace(workload.Name)
		if !workloadNamePattern.MatchString(name) {
			return fmt.Errorf("resource query workload name %q is invalid", workload.Name)
		}
		if seen[name] {
			return fmt.Errorf("resource query workload %q is duplicated", name)
		}
		seen[name] = true
		if strings.TrimSpace(workload.Purpose) == "" {
			return fmt.Errorf("resource query workload %q purpose is required", name)
		}
		for _, field := range append(append([]string{}, workload.EqualityFields...), workload.RangeFields...) {
			if _, ok := resource.Fields[field]; !ok {
				return fmt.Errorf("resource query workload %q references unknown field %q", name, field)
			}
		}
		for _, order := range workload.Order {
			if _, ok := resource.Fields[order.Field]; !ok {
				return fmt.Errorf("resource query workload %q orders by unknown field %q", name, order.Field)
			}
			if order.Direction != ASC && order.Direction != DESC {
				return fmt.Errorf("resource query workload %q has invalid order direction %q", name, order.Direction)
			}
		}
		if workload.UsesPrimaryKey && workload.Index != nil {
			return fmt.Errorf("resource query workload %q cannot use both primary key and a separate index", name)
		}
		if !workload.UsesPrimaryKey && workload.Index == nil {
			return fmt.Errorf("resource query workload %q requires a primary-key or index access path", name)
		}
		if workload.UsesPrimaryKey && (len(workload.Order) == 0 || workload.Order[0].Field != resource.PrimaryKey) {
			return fmt.Errorf("resource query workload %q primary-key access must order by %q first", name, resource.PrimaryKey)
		}
		if index := workload.Index; index != nil {
			if strings.TrimSpace(index.Name) == "" || len(index.Columns) == 0 {
				return fmt.Errorf("resource query workload %q index requires name and columns", name)
			}
			for _, column := range index.Columns {
				if _, ok := resource.Fields[column.Field]; !ok {
					return fmt.Errorf("resource query workload %q index references unknown field %q", name, column.Field)
				}
				if column.Direction != "" && column.Direction != ASC && column.Direction != DESC {
					return fmt.Errorf("resource query workload %q index has invalid direction %q", name, column.Direction)
				}
			}
		}
	}
	return nil
}

var eavSQLTypePattern = regexp.MustCompile(`^VARCHAR\(([1-9][0-9]{0,3})\)$`)

func validateEAVDefinition(definition *EAVDefinition) error {
	if definition == nil {
		return nil
	}
	for _, candidate := range []struct {
		name  string
		value string
	}{
		{name: "identifier", value: definition.IdentifierSQLType},
		{name: "actor", value: definition.ActorSQLType},
	} {
		normalized := strings.ToUpper(strings.TrimSpace(candidate.value))
		if normalized == "" || normalized == "UUID" {
			continue
		}
		matches := eavSQLTypePattern.FindStringSubmatch(normalized)
		if len(matches) != 2 {
			return fmt.Errorf("resource definition EAV %s SQL type %q must be UUID or VARCHAR(1..1024)", candidate.name, candidate.value)
		}
		size, err := strconv.Atoi(matches[1])
		if err != nil || size > 1024 {
			return fmt.Errorf("resource definition EAV %s SQL type %q must be UUID or VARCHAR(1..1024)", candidate.name, candidate.value)
		}
	}
	return nil
}

func validateAPICollectionPath(r ResourceDefinition) error {
	collectionPath := ResourceAPICollectionPath(r)
	if !strings.HasPrefix(collectionPath, "/v1/") {
		return fmt.Errorf("resource API collection path must start with /v1/")
	}
	if strings.HasSuffix(collectionPath, "/") {
		return fmt.Errorf("resource API collection path must not end with /")
	}
	if strings.ContainsAny(collectionPath, "?#{}") || strings.Contains(collectionPath, "//") {
		return fmt.Errorf("resource API collection path must be a static collection path")
	}
	if endpoint := strings.TrimSpace(r.Frontend.Endpoint); endpoint != "" && endpoint != collectionPath {
		return fmt.Errorf("frontend endpoint %s must match resource API collection path %s", endpoint, collectionPath)
	}
	return nil
}

func validateAccessDefinition(r ResourceDefinition, access AccessDefinition) error {
	if r.Tenant == nil || !r.Tenant.Enabled {
		return fmt.Errorf("resource access requires scope isolation")
	}
	requireField := func(name, purpose string) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("resource access %s is required", purpose)
		}
		if _, ok := r.Fields[name]; !ok {
			return fmt.Errorf("resource access %s field %s is missing", purpose, name)
		}
		return nil
	}
	scope := access.Scope
	switch scope.Mode {
	case ScopeTenant:
		if scope.IDField != "" || scope.TypeField != "" {
			return fmt.Errorf("tenant access scope cannot declare scope fields")
		}
	case ScopeFixed:
		if strings.TrimSpace(scope.Type) == "" {
			return fmt.Errorf("fixed access scope type is required")
		}
		if err := requireField(scope.IDField, "scope id"); err != nil {
			return err
		}
	case ScopePolymorphic:
		if err := requireField(scope.TypeField, "scope type"); err != nil {
			return err
		}
		if err := requireField(scope.IDField, "scope id"); err != nil {
			return err
		}
	case ScopeInherited:
		if strings.TrimSpace(scope.ParentResource) == "" {
			return fmt.Errorf("inherited access parent resource is required")
		}
		if err := requireField(scope.ParentField, "parent"); err != nil {
			return err
		}
	case ScopeDerived:
		if strings.TrimSpace(scope.Resolver) == "" {
			return fmt.Errorf("derived access resolver is required")
		}
	default:
		return fmt.Errorf("resource access scope mode is invalid")
	}
	if access.Owner != nil {
		if err := requireField(access.Owner.IDField, "owner id"); err != nil {
			return err
		}
		if strings.TrimSpace(access.Owner.Type) == "" {
			if err := requireField(access.Owner.TypeField, "owner type"); err != nil {
				return err
			}
		}
	}
	if access.Sharing.Enabled {
		if len(access.Sharing.Permissions) == 0 {
			return fmt.Errorf("shareable resource requires sharing permissions")
		}
		allowed := map[string]bool{"read": true, "use": true, "update": true, "share": true}
		seen := map[string]bool{}
		for _, permission := range access.Sharing.Permissions {
			permission = strings.TrimSpace(permission)
			if !allowed[permission] || seen[permission] {
				return fmt.Errorf("resource access sharing permission %q is invalid", permission)
			}
			seen[permission] = true
		}
		if access.Sharing.PolicyField != "" {
			if err := requireField(access.Sharing.PolicyField, "sharing policy"); err != nil {
				return err
			}
		}
	}
	switch access.Sensitivity {
	case AccessStandard, AccessFinancial, AccessRestricted:
	default:
		return fmt.Errorf("resource access sensitivity is invalid")
	}
	return nil
}

func validateResourceField(key string, field FieldDefinition, jsonNames map[string]string, dbColumns map[string]string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("resource definition contains empty field key")
	}
	if strings.TrimSpace(field.Name) == "" {
		return fmt.Errorf("resource field %s name is required", key)
	}
	if strings.TrimSpace(field.JSONName) == "" {
		return fmt.Errorf("resource field %s json name is required", key)
	}
	if strings.TrimSpace(field.DBColumn) == "" {
		return fmt.Errorf("resource field %s db column is required", key)
	}
	if !validFieldType(field.DataType) {
		return fmt.Errorf("resource field %s has invalid data type", key)
	}
	if existing, ok := jsonNames[field.JSONName]; ok && existing != key {
		return fmt.Errorf("resource field %s duplicates json name %s", key, field.JSONName)
	}
	jsonNames[field.JSONName] = key
	if existing, ok := dbColumns[field.DBColumn]; ok && existing != key {
		return fmt.Errorf("resource field %s duplicates db column %s", key, field.DBColumn)
	}
	dbColumns[field.DBColumn] = key
	if field.Required && field.Nullable {
		return fmt.Errorf("resource field %s cannot be required and nullable", key)
	}
	if (field.Creatable || field.Updatable || field.Patchable) && !field.Requestable {
		return fmt.Errorf("resource field %s cannot be writable without requestable", key)
	}
	if field.Required && !field.Creatable && !field.Updatable && !field.Patchable {
		return fmt.Errorf("resource field %s cannot be required without a write operation", key)
	}
	if field.Default && field.Required {
		return fmt.Errorf("resource field %s cannot be required and defaulted", key)
	}
	if field.Sensitive && field.Responseable {
		return fmt.Errorf("resource field %s cannot be sensitive and responseable", key)
	}
	if field.Selectable && !field.Responseable {
		return fmt.Errorf("resource field %s cannot be selectable without responseable", key)
	}
	if field.Filterable && field.Sensitive {
		return fmt.Errorf("resource field %s cannot be filterable when sensitive", key)
	}
	if field.Sortable && field.Sensitive {
		return fmt.Errorf("resource field %s cannot be sortable when sensitive", key)
	}
	if field.Sortable && !field.Selectable {
		return fmt.Errorf("resource field %s cannot be sortable without selectable", key)
	}
	if field.Filterable && field.DataType == JSON {
		return fmt.Errorf("resource field %s cannot be filterable as raw JSON", key)
	}
	if field.DataType == ENUM {
		if err := validateEnumDefinition(key, field.Enum); err != nil {
			return err
		}
	} else if field.Enum != nil {
		return fmt.Errorf("resource field %s cannot define enum for non-enum data type", key)
	}
	if field.DataType == REFERENCE {
		if err := validateReferenceDefinition(key, field.Reference); err != nil {
			return err
		}
	}
	if field.DataType == VECTOR {
		if field.Vector == nil || (field.Vector.Dimensions <= 0 && len(field.Vector.AllowedDimensions) == 0) {
			return fmt.Errorf("resource field %s vector dimensions or allowed dimensions must be positive", key)
		}
		seenDimensions := map[int]struct{}{}
		for _, dimension := range field.Vector.AllowedDimensions {
			if dimension <= 0 {
				return fmt.Errorf("resource field %s vector allowed dimensions must be positive", key)
			}
			if _, exists := seenDimensions[dimension]; exists {
				return fmt.Errorf("resource field %s vector allowed dimensions must be unique", key)
			}
			seenDimensions[dimension] = struct{}{}
		}
		if field.Vector.Distance != "cosine" && field.Vector.Distance != "l2" && field.Vector.Distance != "inner_product" {
			return fmt.Errorf("resource field %s vector distance is invalid", key)
		}
		if field.Vector.Index != "hnsw" && field.Vector.Index != "hnsw_partial" {
			return fmt.Errorf("resource field %s vector index must be hnsw or hnsw_partial", key)
		}
		if field.Requestable || field.Responseable || field.Filterable || field.Sortable {
			return fmt.Errorf("resource field %s vector values must remain internal", key)
		}
	} else if field.Vector != nil {
		return fmt.Errorf("resource field %s cannot define vector options for non-vector data type", key)
	}
	if err := validateFieldPresentation(key, field.Presentation); err != nil {
		return err
	}
	if err := validateRuleField(key, field); err != nil {
		return err
	}
	if err := validateGoTypeCompatibility(key, field); err != nil {
		return err
	}
	return nil
}

func validateFieldPresentation(field string, presentation *FieldPresentationDefinition) error {
	if presentation == nil {
		return nil
	}
	switch presentation.Control {
	case "", ControlText, ControlTextarea, ControlSelect, ControlAutocomplete, ControlMultiSelect, ControlTimeOfDay, ControlHolidayEditor, ControlRuleBuilder, ControlAccrualPolicyBuilder:
	default:
		return fmt.Errorf("resource field %s presentation control is invalid", field)
	}
	if presentation.VisibleWhen != nil && strings.TrimSpace(presentation.VisibleWhen.Field) == "" {
		return fmt.Errorf("resource field %s presentation visibility field is required", field)
	}
	if source := presentation.RuleParameters; source != nil {
		if presentation.Control != ControlRuleBuilder && presentation.Control != ControlAccrualPolicyBuilder {
			return fmt.Errorf("resource field %s rule parameter source requires rule builder control", field)
		}
		if strings.TrimSpace(source.ModuleKey) == "" {
			return fmt.Errorf("resource field %s rule parameter module key is required", field)
		}
		if strings.TrimSpace(source.Endpoint) == "" || !strings.HasPrefix(strings.TrimSpace(source.Endpoint), "/") {
			return fmt.Errorf("resource field %s rule parameter endpoint must be absolute", field)
		}
		if strings.TrimSpace(source.Permission) == "" {
			return fmt.Errorf("resource field %s rule parameter permission is required", field)
		}
	}
	if presentation.Options == nil {
		return nil
	}
	options := presentation.Options
	switch options.Kind {
	case OptionSourceStatic:
	case OptionSourceSystemCatalog:
		if strings.TrimSpace(options.Catalog) == "" {
			return fmt.Errorf("resource field %s system option catalog is required", field)
		}
	case OptionSourceResource:
		if strings.TrimSpace(options.Endpoint) == "" || !strings.HasPrefix(strings.TrimSpace(options.Endpoint), "/") {
			return fmt.Errorf("resource field %s resource option endpoint must be absolute", field)
		}
		if strings.TrimSpace(options.ValueField) == "" || strings.TrimSpace(options.LabelField) == "" {
			return fmt.Errorf("resource field %s resource option value and label fields are required", field)
		}
		if strings.TrimSpace(options.ModuleKey) == "" {
			return fmt.Errorf("resource field %s resource option module key is required", field)
		}
	default:
		return fmt.Errorf("resource field %s option source kind is invalid", field)
	}
	if options.SelectThreshold < 0 {
		return fmt.Errorf("resource field %s option select threshold cannot be negative", field)
	}
	return nil
}

func validateRuleField(key string, field FieldDefinition) error {
	if field.Rule == nil || !field.Rule.Eligible {
		return nil
	}
	if !field.Filterable {
		return fmt.Errorf("resource field %s cannot be rule eligible without filterable", key)
	}
	if !field.Selectable {
		return fmt.Errorf("resource field %s cannot be rule eligible without selectable", key)
	}
	if field.Sensitive {
		return fmt.Errorf("resource field %s cannot be rule eligible when sensitive", key)
	}
	if !field.Rule.Indexed {
		return fmt.Errorf("resource field %s cannot be rule eligible without an index declaration", key)
	}
	if len(field.Rule.Operators) == 0 {
		return fmt.Errorf("resource field %s rule operators are required", key)
	}
	allowed := map[string]struct{}{"eq": {}, "ne": {}, "lt": {}, "lte": {}, "gt": {}, "gte": {}, "contains": {}, "not_contains": {}, "contains_any": {}, "contains_all": {}, "starts_with": {}, "ends_with": {}, "in": {}, "not_in": {}, "between": {}, "is_null": {}, "not_null": {}, "is_empty": {}, "is_not_empty": {}}
	seen := map[string]struct{}{}
	for _, operator := range field.Rule.Operators {
		normalized := strings.ToLower(strings.TrimSpace(operator))
		if _, ok := allowed[normalized]; !ok {
			return fmt.Errorf("resource field %s has invalid rule operator %s", key, operator)
		}
		if _, ok := seen[normalized]; ok {
			return fmt.Errorf("resource field %s duplicates rule operator %s", key, operator)
		}
		seen[normalized] = struct{}{}
	}
	return nil
}

func validatePrimaryKeyDefinition(r ResourceDefinition) error {
	field := r.Fields[r.PrimaryKey]
	if field.Nullable {
		return fmt.Errorf("resource primary key field cannot be nullable")
	}
	if field.Sensitive {
		return fmt.Errorf("resource primary key field cannot be sensitive")
	}
	if !field.Responseable || !field.Selectable {
		return fmt.Errorf("resource primary key field must be responseable and selectable")
	}
	if unqualifiedColumnName(field.DBColumn) != r.PrimaryKey {
		return fmt.Errorf("resource primary key %s does not match db column %s", r.PrimaryKey, field.DBColumn)
	}
	return nil
}

func unqualifiedColumnName(column string) string {
	column = strings.TrimSpace(column)
	if idx := strings.LastIndex(column, "."); idx >= 0 {
		return strings.TrimSpace(column[idx+1:])
	}
	return column
}

func validFieldType(t FieldType) bool {
	switch t {
	case STRING, UUID, INTEGER, LONG, DECIMAL, BOOLEAN, DATE, TIME, DATETIME, ENUM, REFERENCE, JSON, VECTOR:
		return true
	default:
		return false
	}
}

func validateEnumDefinition(field string, enum *EnumDefinition) error {
	if enum == nil {
		return fmt.Errorf("resource field %s enum definition is required", field)
	}
	if strings.TrimSpace(enum.Name) == "" {
		return fmt.Errorf("resource field %s enum name is required", field)
	}
	if len(enum.Values) == 0 {
		return fmt.Errorf("resource field %s enum values are required", field)
	}
	seen := map[string]struct{}{}
	for _, value := range enum.Values {
		if strings.TrimSpace(value.Value) == "" {
			return fmt.Errorf("resource field %s enum contains empty value", field)
		}
		if _, ok := seen[value.Value]; ok {
			return fmt.Errorf("resource field %s enum duplicates value %s", field, value.Value)
		}
		seen[value.Value] = struct{}{}
	}
	return nil
}

func validateReferenceDefinition(field string, ref *ReferenceDefinition) error {
	if ref == nil {
		return fmt.Errorf("resource field %s reference definition is required", field)
	}
	if strings.TrimSpace(ref.Resource) == "" {
		return fmt.Errorf("resource field %s reference resource is required", field)
	}
	if strings.TrimSpace(ref.ValueField) == "" {
		return fmt.Errorf("resource field %s reference value field is required", field)
	}
	if ref.Lookup != nil {
		mode := strings.TrimSpace(ref.Lookup.Mode)
		if mode != "" && mode != "auto" && mode != "select" && mode != "autocomplete" {
			return fmt.Errorf("resource field %s reference lookup mode is invalid", field)
		}
		if ref.Lookup.SelectThreshold < 0 {
			return fmt.Errorf("resource field %s reference lookup threshold cannot be negative", field)
		}
		if strings.TrimSpace(ref.Lookup.Endpoint) != "" && !strings.HasPrefix(strings.TrimSpace(ref.Lookup.Endpoint), "/") {
			return fmt.Errorf("resource field %s reference lookup endpoint must be absolute", field)
		}
		if strings.TrimSpace(ref.Lookup.Route) != "" && !strings.HasPrefix(strings.TrimSpace(ref.Lookup.Route), "/") {
			return fmt.Errorf("resource field %s reference lookup route must be absolute", field)
		}
	}
	return nil
}

func validateGoTypeCompatibility(field string, def FieldDefinition) error {
	goType := strings.TrimPrefix(strings.TrimSpace(def.GoType), "*")
	if goType == "" {
		return nil
	}
	switch def.DataType {
	case STRING, ENUM:
		if goType != "string" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case REFERENCE:
		if goType != "string" && goType != "tenant.ID" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case UUID:
		if goType != "string" && goType != "tenant.ID" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case INTEGER:
		if goType != "int" && goType != "int32" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case LONG:
		if goType != "int64" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case DECIMAL:
		if goType != "float64" && goType != "decimal.Decimal" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case BOOLEAN:
		if goType != "bool" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case DATE, DATETIME:
		if goType != "time.Time" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case TIME:
		if goType != "string" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case JSON:
		if goType != "map[string]any" && goType != "map[string]interface{}" && goType != "json.RawMessage" && goType != "[]string" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	case VECTOR:
		if goType != "pgvector.Vector" {
			return fmt.Errorf("resource field %s go type is incompatible with data type", field)
		}
	}
	return nil
}

func validateRelationship(name string, rel RelationshipDefinition) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("resource relationship contains empty key")
	}
	if strings.TrimSpace(rel.Name) == "" {
		return fmt.Errorf("resource relationship %s name is required", name)
	}
	if rel.Name != name {
		return fmt.Errorf("resource relationship %s name does not match key", name)
	}
	if strings.TrimSpace(rel.TargetResource) == "" {
		return fmt.Errorf("resource relationship %s target resource is required", name)
	}
	if !validRelationType(rel.RelationType) {
		return fmt.Errorf("resource relationship %s relation type is invalid", name)
	}
	if !validJoinType(rel.JoinType) {
		return fmt.Errorf("resource relationship %s join type is invalid", name)
	}
	if !rel.Selectable && !rel.Filterable && !rel.Sortable {
		return fmt.Errorf("resource relationship %s has no enabled capability", name)
	}
	if strings.TrimSpace(rel.JoinConfig.SourceColumn) == "" {
		return fmt.Errorf("resource relationship %s source column is required", name)
	}
	if strings.TrimSpace(rel.JoinConfig.TargetColumn) == "" {
		return fmt.Errorf("resource relationship %s target column is required", name)
	}
	if err := validateJoinColumn(rel.JoinConfig.SourceColumn); err != nil {
		return fmt.Errorf("resource relationship %s source column is invalid: %w", name, err)
	}
	if err := validateJoinColumn(rel.JoinConfig.TargetColumn); err != nil {
		return fmt.Errorf("resource relationship %s target column is invalid: %w", name, err)
	}
	if rel.RelationType == MANY_TO_MANY {
		if strings.TrimSpace(rel.JoinConfig.JoinTable) == "" {
			return fmt.Errorf("resource relationship %s join table is required", name)
		}
		if strings.TrimSpace(rel.JoinConfig.JoinTableSourceColumn) == "" {
			return fmt.Errorf("resource relationship %s join table source column is required", name)
		}
		if strings.TrimSpace(rel.JoinConfig.JoinTableTargetColumn) == "" {
			return fmt.Errorf("resource relationship %s join table target column is required", name)
		}
		if err := validateJoinColumn(rel.JoinConfig.JoinTableSourceColumn); err != nil {
			return fmt.Errorf("resource relationship %s join table source column is invalid: %w", name, err)
		}
		if err := validateJoinColumn(rel.JoinConfig.JoinTableTargetColumn); err != nil {
			return fmt.Errorf("resource relationship %s join table target column is invalid: %w", name, err)
		}
	}
	return nil
}

func validateJoinColumn(column string) error {
	column = strings.TrimSpace(column)
	if column == "" {
		return fmt.Errorf("empty column")
	}
	if strings.ContainsAny(column, " \t\n\r;()") {
		return fmt.Errorf("column contains unsafe characters")
	}
	if strings.Count(column, ".") > 1 {
		return fmt.Errorf("column has too many qualifiers")
	}
	for _, part := range strings.Split(column, ".") {
		if strings.TrimSpace(part) == "" {
			return fmt.Errorf("column contains empty qualifier")
		}
	}
	return nil
}

func validRelationType(t RelationType) bool {
	switch t {
	case ONE_TO_ONE, MANY_TO_ONE, ONE_TO_MANY, MANY_TO_MANY:
		return true
	default:
		return false
	}
}

func validJoinType(t JoinType) bool {
	switch t {
	case INNER, LEFT:
		return true
	default:
		return false
	}
}

func validateAllowedPath(r ResourceDefinition, path string, allowed PathDefinition) error {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(allowed.Path) == "" {
		return fmt.Errorf("resource allowed path contains empty path")
	}
	if path != allowed.Path {
		return fmt.Errorf("resource allowed path %s does not match path value", path)
	}
	if !allowed.Selectable && !allowed.Filterable && !allowed.Sortable {
		return fmt.Errorf("resource allowed path %s has no enabled capability", path)
	}
	relationName := path
	if idx := strings.Index(path, "."); idx > 0 {
		relationName = path[:idx]
	}
	rel, ok := r.Relationships[relationName]
	if !ok {
		return fmt.Errorf("resource allowed path %s has no relationship", path)
	}
	if allowed.Selectable && !rel.Selectable {
		return fmt.Errorf("resource allowed path %s selectable without selectable relationship", path)
	}
	if allowed.Filterable && !rel.Filterable {
		return fmt.Errorf("resource allowed path %s filterable without filterable relationship", path)
	}
	if allowed.Sortable && !rel.Sortable {
		return fmt.Errorf("resource allowed path %s sortable without sortable relationship", path)
	}
	return nil
}

func validateTenantDefinition(r ResourceDefinition, tenant TenantDefinition) error {
	if !tenant.Enabled {
		return nil
	}
	if strings.TrimSpace(tenant.Column) == "" {
		return fmt.Errorf("resource tenant column is required")
	}
	if strings.TrimSpace(tenant.Header) == "" {
		return fmt.Errorf("resource tenant header is required")
	}
	if tenant.FieldName != "" {
		found := false
		for _, field := range r.Fields {
			if field.Name == tenant.FieldName || field.DBColumn == tenant.Column {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("resource tenant field is missing")
		}
	}
	return nil
}

// ValidateTenantIsolation verifies the metadata invariants needed for
// production scope isolation. It is intentionally separate from
// ValidateResourceDefinition so public/global resources can remain valid while
// scoped resources are held to a stricter contract.
//
// The check is scope-generic: column presence, header, required/unless-global
// policy, field binding, nullability, and UUID/REFERENCE typing. Canonical
// tenant typing (tenant.ID GoType) and tenant authority are enforced by the
// enterprise tenant decorators.
func ValidateTenantIsolation(r ResourceDefinition) error {
	tenantField, hasTenantColumn := fieldByDBColumn(r, "tenant_id")
	if r.Tenant == nil || !r.Tenant.Enabled {
		if hasTenantColumn {
			return fmt.Errorf("resource %s defines tenant column %s but tenant scoping is disabled", r.Name, tenantField.DBColumn)
		}
		return nil
	}

	tenant := *r.Tenant
	if strings.TrimSpace(tenant.Column) == "" {
		return fmt.Errorf("resource %s tenant column is required", r.Name)
	}
	if strings.TrimSpace(tenant.Header) == "" {
		return fmt.Errorf("resource %s tenant header is required", r.Name)
	}
	if !tenant.Required && !tenant.AllowGlobal {
		return fmt.Errorf("resource %s tenant scoping must be required unless global context is explicitly allowed", r.Name)
	}

	field, ok := fieldByDBColumn(r, tenant.Column)
	if !ok {
		return fmt.Errorf("resource %s tenant column %s has no field definition", r.Name, tenant.Column)
	}
	if tenant.FieldName != "" && field.Name != tenant.FieldName {
		return fmt.Errorf("resource %s tenant field %s does not match tenant field name %s", r.Name, field.Name, tenant.FieldName)
	}
	if field.Nullable && !tenant.AllowGlobal {
		return fmt.Errorf("resource %s tenant field %s cannot be nullable", r.Name, field.JSONName)
	}
	if field.DataType != UUID && field.DataType != REFERENCE {
		return fmt.Errorf("resource %s scope field %s must be UUID or REFERENCE", r.Name, field.JSONName)
	}
	if !tenant.Required && !field.Nullable {
		return fmt.Errorf("resource %s optional scope field %s must be nullable", r.Name, field.JSONName)
	}
	return nil
}

func validateSoftDeleteDefinition(r ResourceDefinition, softDelete SoftDeleteDefinition) error {
	if !softDelete.Enabled {
		return nil
	}
	if strings.TrimSpace(softDelete.Column) == "" {
		return fmt.Errorf("resource soft delete column is required")
	}
	if softDelete.Mode == "" {
		return fmt.Errorf("resource soft delete mode is required")
	}
	if softDelete.Mode != "timestamp" && softDelete.Mode != "bool" {
		return fmt.Errorf("resource soft delete mode is invalid")
	}
	if strings.TrimSpace(softDelete.IncludeParam) == "" {
		return fmt.Errorf("resource soft delete include param is required")
	}
	if !hasDBColumn(r, softDelete.Column) {
		return fmt.Errorf("resource soft delete field is missing")
	}
	return nil
}

func validatePaginationDefinition(r ResourceDefinition, pagination PaginationDefinition) error {
	if pagination.Mode == "" {
		return nil
	}
	if pagination.Mode != "offset" && pagination.Mode != "cursor" && pagination.Mode != "auto" {
		return fmt.Errorf("resource pagination mode is invalid")
	}
	if pagination.Mode == "cursor" || pagination.Mode == "auto" {
		if strings.TrimSpace(pagination.CursorCol) == "" {
			return fmt.Errorf("resource pagination cursor column is required")
		}
		if !hasDBColumn(r, pagination.CursorCol) {
			return fmt.Errorf("resource pagination cursor field is missing")
		}
	}
	return nil
}

func hasDBColumn(r ResourceDefinition, column string) bool {
	_, ok := fieldByDBColumn(r, column)
	return ok
}

func fieldByDBColumn(r ResourceDefinition, column string) (FieldDefinition, bool) {
	column = strings.TrimSpace(column)
	for _, field := range r.Fields {
		if field.DBColumn == column {
			return field, true
		}
	}
	return FieldDefinition{}, false
}

// ValidateSelectableField verifies that a public field can be selected in API
// projections.
func (r ResourceDefinition) ValidateSelectableField(name string) error {
	field, ok := r.Fields[name]
	if !ok {
		return fmt.Errorf("unknown field: %s", name)
	}
	if field.Sensitive || !field.Selectable || !field.Responseable {
		return fmt.Errorf("field is not selectable: %s", name)
	}
	return nil
}

// ValidateFilterableField verifies that a public field can be used in filters.
func (r ResourceDefinition) ValidateFilterableField(name string) error {
	field, ok := r.Fields[name]
	if !ok {
		return fmt.Errorf("unknown field: %s", name)
	}
	if field.Sensitive || !field.Filterable {
		return fmt.Errorf("field is not filterable: %s", name)
	}
	return nil
}

// ValidateSortableField verifies that a public field can be used for ordering.
func (r ResourceDefinition) ValidateSortableField(name string) error {
	field, ok := r.Fields[name]
	if !ok {
		return fmt.Errorf("unknown field: %s", name)
	}
	if field.Sensitive || !field.Sortable {
		return fmt.Errorf("field is not sortable: %s", name)
	}
	return nil
}

// ValidatePath verifies that a nested relation path is explicitly allowed.
func (r ResourceDefinition) ValidatePath(path string) error {
	if _, ok := r.AllowedPath(path); !ok {
		return fmt.Errorf("path is not allowed: %s", path)
	}
	return nil
}
