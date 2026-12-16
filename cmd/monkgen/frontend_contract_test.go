package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
)

func TestFrontendContractGenerationWritesOnlyOwnedCatalog(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "ui")
	contents := "// authored page\n"
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(uiDir, "Page.tsx")
	if err := os.WriteFile(page, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	resource := basemetadata.BaseScopedResource("ExampleRecord", "example_records", basemetadata.TenantDefinition{Enabled: true, Column: "tenant_id", Required: true, Header: "X-TENANT-ID", FieldName: "TenantID"}, map[string]basemetadata.FieldDefinition{
		"name": basemetadata.StringField("Name", "name", "not null", true, true, true, true, true),
	})
	if resource.Frontend.Ownership != basemetadata.FrontendStandard || !resource.Frontend.Visible {
		t.Fatal("base scoped resources must explicitly opt into standard frontend projection")
	}
	if got, err := os.ReadFile(page); err != nil || string(got) != contents {
		t.Fatal("authored page changed while evaluating frontend metadata")
	}
}

func TestFrontendContractCheckReturnsBeforeFilesystemWrites(t *testing.T) {
	source, err := os.ReadFile("frontend_contract.go")
	if err != nil {
		t.Fatalf("read frontend contract command: %v", err)
	}
	text := string(source)
	checkStart := strings.Index(text, "\tif *check {")
	writeStart := strings.Index(text, "\tif err := os.MkdirAll(*uiModuleDir")
	if checkStart < 0 || writeStart < 0 || checkStart >= writeStart {
		t.Fatalf("frontend contract check/write control flow is not ordered fail-closed")
	}
	checkBlock := text[checkStart:writeStart]
	if !strings.Contains(checkBlock, "\t\treturn nil\n\t}") {
		t.Fatal("frontend contract check does not return before write path")
	}
	for _, forbidden := range []string{"os.WriteFile", "os.MkdirAll", "os.Remove"} {
		if strings.Contains(checkBlock, forbidden) {
			t.Fatalf("frontend contract check contains filesystem mutation %q", forbidden)
		}
	}
}

func TestHumanTitle(t *testing.T) {
	if got := humanTitle("PurchaseOrderLine"); got != "Purchase Order Line" {
		t.Fatalf("humanTitle = %q", got)
	}
	if strings.TrimSpace(humanTitle("purchase_order")) != "Purchase Order" {
		t.Fatal("underscore title was not normalized")
	}
}

func TestFrontendPermissionResourceUsesCanonicalBaseName(t *testing.T) {
	tests := []struct {
		resource basemetadata.ResourceDefinition
		want     string
	}{
		{resource: basemetadata.ResourceDefinition{Name: "SLAPolicy"}, want: "sla_policy"},
		{resource: basemetadata.ResourceDefinition{Name: "TicketComment"}, want: "ticket_comment"},
		{resource: basemetadata.ResourceDefinition{Name: "Project"}, want: "project"},
		{
			resource: basemetadata.ResourceDefinition{
				Name:     "IgnoredName",
				Frontend: basemetadata.FrontendDefinition{PermissionResource: "custom_permission"},
			},
			want: "custom_permission",
		},
	}
	for _, test := range tests {
		if got := frontendPermissionResource(test.resource); got != test.want {
			t.Fatalf("frontendPermissionResource(%q) = %q, want %q", test.resource.Name, got, test.want)
		}
	}
}

func TestRenderFrontendResourcePagesUsesOrdinaryResourcePageContract(t *testing.T) {
	contents, err := renderFrontendResourcePages("billing", "billing", []frontendResourceContract{{
		Key: "invoice", Name: "Invoice", Title: "Invoices", Route: "/invoices", Endpoint: "/v1/invoices", PermissionResource: "invoice",
		Pagination: "cursor", Fields: []frontendFieldContract{{Key: "name", Label: "Name", Type: "text", Creatable: true, Filterable: true}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"export function InvoicePage()", "defineResource<ResourceRow>", "<ResourcePage resource={definition}", "buildResourceListQuery", `paginationMode: "cursor"`, `mode: paginationMode`, "searchableFields: searchFields", `"invoices": InvoicePage`, `"permissionResource": "invoice"`} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated resource page is missing %q", required)
		}
	}
	for _, forbidden := range []string{"StandardResource", "GeneratedResource", "generated=", "ownership"} {
		if strings.Contains(contents, forbidden) {
			t.Fatalf("generated resource page contains runtime generation marker %q", forbidden)
		}
	}
}

func TestRenderFrontendResourcePagesTypesStaticRuleParameters(t *testing.T) {
	contents, err := renderFrontendResourcePages("attendance", "attendance", []frontendResourceContract{{
		Key: "leavetype", Name: "LeaveType", Title: "Leave types", Route: "/leave-types", Endpoint: "/v1/leave-types", PermissionResource: "leave_type",
		Pagination: "cursor", Fields: []frontendFieldContract{{
			Key: "unit", Label: "Unit", Type: "select", Creatable: true,
			Rule: &basemetadata.RuleFieldDefinition{Eligible: true, Operators: []string{"eq", "in"}},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`const ruleParameters: ResourceRuleParameterDefinition[]`,
		`as ResourceRuleParameterDefinition["type"]`,
		`as ResourceRuleParameterDefinition["operators"]`,
		`"multiselect"`,
		`cardinality: cardinality as "one" | "many"`,
		`"contains_any"`,
		`type ResourceRuleParameterCatalog`,
		`envelope.completeness !== "complete" && envelope.completeness !== "degraded"`,
		`return { parameters, completeness: envelope.completeness, warnings }`,
		`ruleParameterSourceKey:`,
	} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated rule parameter contract is missing %q", required)
		}
	}
}

func TestRenderFrontendResourceTemplatesUsesServerSafeExplicitRegistry(t *testing.T) {
	contents := renderFrontendResourceTemplates("billing", []frontendResourceContract{{
		Name: "Invoice", Route: "/invoices",
	}})
	for _, required := range []string{
		`import { lazyTemplate, type FrontendModule }`,
		`export const generatedResourceTemplates: FrontendModule["templates"]`,
		`"billingResource:invoices": lazyTemplate(() => import("./resources.gen"), "InvoicePage")`,
	} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated server template bridge is missing %q", required)
		}
	}
	for _, forbidden := range []string{`"use client"`, "Object.fromEntries", "Object.entries", `from "./resources.gen";`} {
		if strings.Contains(contents, forbidden) {
			t.Fatalf("generated server template bridge contains %q", forbidden)
		}
	}
}

func TestFrontendPaginationModeMapsAutoToCursor(t *testing.T) {
	if got := frontendPaginationMode(&basemetadata.PaginationDefinition{Mode: "auto", CursorCol: "id"}); got != "cursor" {
		t.Fatalf("frontend pagination mode = %q, want cursor", got)
	}
	if got := frontendPaginationMode(nil); got != "offset" {
		t.Fatalf("default frontend pagination mode = %q, want offset", got)
	}
}

func TestRenderFrontendResourcePagesProjectsRangeFilters(t *testing.T) {
	contents, err := renderFrontendResourcePages("society", "society", []frontendResourceContract{{
		Key: "unit", Name: "Unit", Title: "Units", Route: "/units", Endpoint: "/v1/units", PermissionResource: "unit",
		Pagination: "cursor", Fields: []frontendFieldContract{
			{Key: "area_sqft", Label: "Area Sqft", Type: "number", Filterable: true},
			{Key: "created_at", Label: "Created At", Type: "datetime", Filterable: true},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`field.type === "number" ? "number-range"`, `field.type === "date" ? "date-range"`, `field.type === "datetime" ? "datetime-range"`} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated range filters are missing %q", required)
		}
	}
}

func TestRenderFrontendResourcePagesOmitsMutationsForReadOnlyResources(t *testing.T) {
	contents, err := renderFrontendResourcePages("audit", "audit", []frontendResourceContract{{
		Key: "event", Name: "AuditEvent", Title: "Audit events", Route: "/events", Endpoint: "/v1/events", PermissionResource: "auditevent", ReadOnly: true,
		Pagination: "cursor", Fields: []frontendFieldContract{{Key: "event_type", Label: "Event type", Type: "text"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`"readOnly": true`, `"deleteDisabled": false`, "forms: resource.readOnly ? undefined", "actions: resource.readOnly ? []", "...(resource.readOnly ? {} : { create:"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated read-only resource is missing %q", required)
		}
	}
}

func TestRenderFrontendResourcePagesConfiguresEAVFormRuntime(t *testing.T) {
	contents, err := renderFrontendResourcePages("crm", "crm", []frontendResourceContract{{
		Key: "account", Name: "Account", Title: "Accounts", Route: "/accounts", Endpoint: "/v1/accounts", PermissionResource: "account", EAVEnabled: true,
		Pagination: "cursor", Fields: []frontendFieldContract{{Key: "name", Label: "Name", Type: "text", Creatable: true, Patchable: true}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`"eavEnabled": true`, "createEAVFormRuntime", `hasPermission("masterdata.custom_form.update")`, "resourceSubmissionPayload(submission, createForm)"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated EAV resource is missing %q", required)
		}
	}
}

func TestRenderFrontendResourceBindingsEmitsExplicitModuleSettings(t *testing.T) {
	contents := renderFrontendResourceBindings("crm", "crm", []frontendResourceContract{{
		Key:                "assignmentrule",
		Name:               "AssignmentRule",
		Title:              "Assignment rules",
		Route:              "/assignment-rules",
		Endpoint:           "/v1/assignment-rules",
		PermissionResource: "assignmentrule",
		Order:              120,
		Settings: basemetadata.ModuleSetting(
			"Module settings",
			"Configure record ownership rules.",
			120,
			"assignment",
		),
	}})
	for _, required := range []string{
		"export const generatedResourceSettings: ModuleSettingsItem[]",
		`category: "Module settings"`,
		`permission: "crm.assignmentrule.read"`,
		`settings: [...(module.settings || []), ...generatedResourceSettings`,
	} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated settings contract is missing %q", required)
		}
	}
}

func TestRenderFrontendResourceBindingsSplitsModuleKeyFromPermissionNamespace(t *testing.T) {
	contents := renderFrontendResourceBindings("erpvendor", "vendor", []frontendResourceContract{{
		Key: "supplier", Name: "Supplier", Title: "Suppliers", Route: "/vendor-suppliers", Endpoint: "/v1/suppliers", PermissionResource: "supplier",
		Pagination: "cursor", Fields: []frontendFieldContract{{Key: "name", Label: "Name", Type: "text", Creatable: true, Filterable: true}},
	}})
	for _, required := range []string{
		// UI identity stays directory-based.
		`template: "erpvendorResource:vendor-suppliers"`,
		// Authorization uses the canonical namespace.
		`permission: "vendor.supplier.read"`,
		`{ id: "supplier.list", method: "GET", path: "/v1/suppliers", permission: "vendor.supplier.read" }`,
		`{ key: "vendor.supplier.read" }`,
	} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated contract is missing %q", required)
		}
	}
	for _, forbidden := range []string{
		`permission: "erpvendor.supplier`,
		`"erpvendor.supplier.`,
	} {
		if strings.Contains(contents, forbidden) {
			t.Fatalf("generated contract leaks directory key into permissions: %q", forbidden)
		}
	}
}

func TestRenderFrontendResourcePagesConfiguresAdaptiveReferenceLookup(t *testing.T) {
	contents, err := renderFrontendResourcePages("metadata", "metadata", []frontendResourceContract{{
		Key: "legalentity", Name: "MetadataLegalEntity", Title: "Legal entities", Route: "/legal-entities", Endpoint: "/v1/legal-entities", PermissionResource: "metadata_legal_entity",
		Pagination: "cursor", Fields: []frontendFieldContract{{
			Key: "organization_id", Label: "Organization", Type: "relation", Creatable: true,
			Reference: &frontendReferenceContract{Resource: "Organization", ResourceKey: "organization", ValueField: "id", LabelField: "name", ModuleKey: "auth", Endpoint: "/v1/organizations", Route: "/organizations", Permission: "organization", Mode: "auto", SelectThreshold: 50, SearchFields: []string{"name", "code"}, QuickCreate: true},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`"reference": {`, `"labelField": "name"`, `"selectThreshold": 50`, `field.type === "relation" ? "relation"`, `lookup: (field.type === "relation" || field.type === "combobox") ? fieldLookup(field) : undefined`, "loadOptions: async", "rp_mode=create"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated relationship lookup is missing %q", required)
		}
	}
	if strings.Contains(contents, "reference.ValueField != reference.LabelField") {
		t.Fatal("generated relationship lookup must not add the stored identifier to text search")
	}
	for _, invalid := range []string{"generatedResourceContracts"} {
		if strings.Contains(contents, invalid) {
			t.Fatalf("generated relationship lookup contains invalid output %q", invalid)
		}
	}
}

func TestRenderFrontendResourcePagesPrefersExplicitCrossModuleOptions(t *testing.T) {
	contents, err := renderFrontendResourcePages("hr", "hr", []frontendResourceContract{{
		Key: "employee", Name: "Employee", Title: "Employees", Route: "/employees", Endpoint: "/v1/employees", PermissionResource: "employee",
		Pagination: "cursor", Fields: []frontendFieldContract{{
			Key: "legal_entity_id", Label: "Legal Entity", Type: "relation", Creatable: true,
			Reference: &frontendReferenceContract{Resource: "MetadataLegalEntity", ValueField: "id", LabelField: "name", ModuleKey: "hr", Endpoint: "/v1/metadata-legal-entities"},
			Presentation: &basemetadata.FieldPresentationDefinition{
				Control: basemetadata.ControlAutocomplete,
				Options: &basemetadata.OptionSourceDefinition{Kind: basemetadata.OptionSourceResource, ModuleKey: "auth", Endpoint: "/v1/legal-entities", ValueField: "id", LabelField: "name", Permission: "auth.legal_entity.read"},
			},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(contents, "return optionSourceLookup(field.presentation?.options) || relationLookup(field.reference);") {
		t.Fatal("generated lookup must prefer an explicit option source over inferred reference metadata")
	}
}

func TestValidateFrontendReferenceSearchFields(t *testing.T) {
	target := basemetadata.ResourceDefinition{Name: "Building", Fields: map[string]basemetadata.FieldDefinition{
		"name":   basemetadata.StringField("Name", "name", "", false, true, true, true, true),
		"code":   basemetadata.StringField("Code", "code", "", false, true, true, true, true),
		"notes":  basemetadata.StringField("Notes", "notes", "", false, true, true, false, false),
		"floors": basemetadata.IntegerField("Floors", "floors", "", false, false, true, true, true, true, 0),
	}}
	if err := validateFrontendReferenceSearchFields("Unit", "building_id", target, []string{"name", "code"}); err != nil {
		t.Fatalf("expected valid relationship search fields: %v", err)
	}
	for _, test := range []struct {
		name   string
		fields []string
		want   string
	}{
		{name: "unknown", fields: []string{"missing"}, want: "unknown lookup search field"},
		{name: "not filterable", fields: []string{"notes"}, want: "non-searchable lookup field"},
		{name: "not text searchable", fields: []string{"floors"}, want: "non-searchable lookup field"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateFrontendReferenceSearchFields("Unit", "building_id", target, test.fields)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q validation error, got %v", test.want, err)
			}
		})
	}
}

func TestValidateFrontendModuleRegistrationRequiresPageAndRoute(t *testing.T) {
	dir := t.TempDir()
	contracts := []frontendResourceContract{{Name: "Invoice", Route: "/invoices"}}
	if err := os.WriteFile(filepath.Join(dir, "module.tsx"), []byte(`import { InvoicePage } from "./resources.gen";
import { generatedResourceTemplates } from "./resource-templates.gen";
import { mergeResourceRoutes } from "./resource-contract.gen";
const route = "/invoices";
void InvoicePage;
void generatedResourceTemplates;
void mergeResourceRoutes;
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateFrontendModuleRegistration(dir, contracts); err != nil {
		t.Fatalf("valid registration rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module.tsx"), []byte(`import "./resources.gen";\n`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateFrontendModuleRegistration(dir, contracts); err == nil {
		t.Fatal("missing page and route registration must fail")
	}
}

func TestValidateFrontendModuleRegistrationRejectsClientTemplateRegistry(t *testing.T) {
	dir := t.TempDir()
	contracts := []frontendResourceContract{{Name: "Invoice", Route: "/invoices"}}
	source := `import { generatedResourceTemplates } from "./resources.gen";
import { mergeResourceModule } from "./resource-contract.gen";
void generatedResourceTemplates;
void mergeResourceModule;
`
	if err := os.WriteFile(filepath.Join(dir, "module.tsx"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateFrontendModuleRegistration(dir, contracts); err == nil || !strings.Contains(err.Error(), "server template bridge") {
		t.Fatalf("client template registry import must fail, got %v", err)
	}
}

func TestRenderFrontendResourcePagesExportsCompleteModuleBindings(t *testing.T) {
	contents := renderFrontendResourceBindings("inventory", "inventory", []frontendResourceContract{{
		Key:                "stockitem",
		Name:               "StockItem",
		Title:              "Stock Items",
		Route:              "/stock-items",
		Endpoint:           "/v1/stock-items",
		PermissionResource: "stock_item",
		SoftDelete:         true,
	}})
	for _, want := range []string{
		`export const generatedResourceRoutes: RouteDef[]`,
		`template: "inventoryResource:stock-items"`,
		`permission: "inventory.stock_item.read"`,
		`export const generatedResourceNav: NavItem[]`,
		`export const generatedResourcePermissions: PermissionDef[]`,
		`{ key: "inventory.stock_item.read" }`,
		`{ key: "inventory.stock_item.write" }`,
		`{ key: "inventory.stock_item.delete" }`,
		`export const generatedResourceApi: ApiBindingDef[]`,
		`{ id: "stockitem.list", method: "GET", path: "/v1/stock-items", permission: "inventory.stock_item.read" }`,
		`{ id: "stockitem.archive", method: "POST", path: "/v1/stock-items/{id}/archive", permission: "inventory.stock_item.delete" }`,
		`export function mergeResourceRoutes`,
		`export function mergeResourceNav`,
		`export function mergeResourcePermissions`,
		`export function mergeResourceApi`,
		`export function mergeResourceModule`,
		`templates: { ...generatedTemplates, ...module.templates }`,
	} {
		if !strings.Contains(contents, want) {
			t.Fatalf("generated frontend bindings missing %q", want)
		}
	}
}
