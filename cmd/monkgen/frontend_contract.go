package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/irovee/starter-base/basemetadata"
)

type frontendResourceContract struct {
	Key                string                               `json:"key"`
	Name               string                               `json:"name"`
	Title              string                               `json:"title"`
	Route              string                               `json:"route"`
	Endpoint           string                               `json:"endpoint"`
	PermissionResource string                               `json:"permissionResource"`
	ReadOnly           bool                                 `json:"readOnly"`
	DeleteDisabled     bool                                 `json:"deleteDisabled"`
	EAVEnabled         bool                                 `json:"eavEnabled"`
	Group              string                               `json:"group"`
	Order              int                                  `json:"order"`
	SoftDelete         bool                                 `json:"softDelete"`
	Pagination         string                               `json:"paginationMode"`
	Fields             []frontendFieldContract              `json:"fields"`
	Settings           *basemetadata.FrontendSettingsDefinition `json:"-"`
}

type frontendFieldContract struct {
	Key          string                                `json:"key"`
	Label        string                                `json:"label"`
	Type         string                                `json:"type"`
	Required     bool                                  `json:"required,omitempty"`
	Creatable    bool                                  `json:"creatable,omitempty"`
	Patchable    bool                                  `json:"patchable,omitempty"`
	Filterable   bool                                  `json:"filterable,omitempty"`
	Sortable     bool                                  `json:"sortable,omitempty"`
	Options      []string                              `json:"options,omitempty"`
	Reference    *frontendReferenceContract            `json:"reference,omitempty"`
	Presentation *basemetadata.FieldPresentationDefinition `json:"presentation,omitempty"`
	Rule         *basemetadata.RuleFieldDefinition         `json:"rule,omitempty"`
}

type frontendReferenceContract struct {
	Resource        string   `json:"resource"`
	ResourceKey     string   `json:"resourceKey,omitempty"`
	ValueField      string   `json:"valueField"`
	LabelField      string   `json:"labelField"`
	ModuleKey       string   `json:"moduleKey"`
	Endpoint        string   `json:"endpoint,omitempty"`
	Route           string   `json:"route,omitempty"`
	Permission      string   `json:"permission,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	SelectThreshold int      `json:"selectThreshold,omitempty"`
	SearchFields    []string `json:"searchFields,omitempty"`
	QuickCreate     bool     `json:"quickCreate,omitempty"`
}

func runFrontendContract(args []string) error {
	fs := flag.NewFlagSet("frontend-contract", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "backend module directory")
	uiModuleDir := fs.String("ui-module-dir", "", "frontend module directory")
	moduleKeyOverride := fs.String("module-key", "", "frontend module key (defaults to backend directory name)")
	resourcePackages := fs.String("resource-packages", "", "comma-separated resource package allowlist")
	check := fs.Bool("check", false, "fail when the generated catalog is stale")
	if err := fs.Parse(args); err != nil {
		return err
	}
	modulePath, err := readModulePath(*moduleDir)
	if err != nil {
		return err
	}
	packages, err := discoverResourceDefinitionPackages(*moduleDir)
	if err != nil {
		return err
	}
	resources, err := exportResourceDefinitions(*moduleDir, modulePath, packages)
	if err != nil {
		return err
	}
	moduleKey := strings.TrimSpace(*moduleKeyOverride)
	if moduleKey == "" {
		moduleKey = filepath.Base(filepath.Clean(*moduleDir))
	}
	// Permission strings use the canonical product namespace, which may
	// differ from the frontend module key when packaging differs from the
	// product key (e.g. erpvendor dir vs vendor namespace). Template keys,
	// screen keys, i18n keys, and proxy service keys stay directory-based
	// as stable UI identity (see base-goal.md §10).
	permissionNamespace := canonicalPermissionNamespace(*moduleDir)
	packageAllowlist := map[string]struct{}{}
	for _, packageName := range strings.Split(*resourcePackages, ",") {
		if packageName = strings.TrimSpace(packageName); packageName != "" {
			packageAllowlist[packageName] = struct{}{}
		}
	}
	if *uiModuleDir == "" {
		*uiModuleDir = filepath.Join("ui", "modules", moduleKey)
	}
	contracts := make([]frontendResourceContract, 0, len(resources))
	resourcesByName := make(map[string]basemetadata.ResourceDefinition, len(resources))
	resourceKeysByName := make(map[string]string, len(resources))
	for _, exported := range resources {
		if len(packageAllowlist) > 0 {
			if _, allowed := packageAllowlist[exported.PackageName]; !allowed {
				continue
			}
		}
		resourcesByName[exported.Resource.Name] = exported.Resource
		resourceKeysByName[exported.Resource.Name] = exported.PackageName
	}
	seenRoutes := map[string]string{}
	for _, exported := range resources {
		if len(packageAllowlist) > 0 {
			if _, allowed := packageAllowlist[exported.PackageName]; !allowed {
				continue
			}
		}
		resource := exported.Resource
		ownership := resource.Frontend.Ownership
		if ownership == "" {
			ownership = basemetadata.FrontendStandard
		}
		if ownership != basemetadata.FrontendStandard {
			continue
		}
		route := strings.TrimSpace(resource.Frontend.Route)
		if route == "" {
			route = "/" + strings.ReplaceAll(resource.TableName, "_", "-")
		}
		if previous, exists := seenRoutes[route]; exists {
			return fmt.Errorf("frontend route %q is claimed by %s and %s", route, previous, resource.Name)
		}
		seenRoutes[route] = resource.Name
		fields := make([]frontendFieldContract, 0, len(resource.Fields))
		fieldKeys := make([]string, 0, len(resource.Fields))
		for key := range resource.Fields {
			fieldKeys = append(fieldKeys, key)
		}
		sort.Strings(fieldKeys)
		for _, key := range fieldKeys {
			field := resource.Fields[key]
			if field.Sensitive || (!field.Responseable && !field.Requestable) || key == "tenant_id" || key == "deleted_at" {
				continue
			}
			item := frontendFieldContract{Key: field.JSONName, Label: humanTitle(field.Name), Type: frontendFieldType(field), Required: field.Required, Creatable: field.Creatable, Patchable: field.Patchable, Filterable: field.Filterable, Sortable: field.Sortable, Presentation: field.Presentation, Rule: field.Rule}
			if field.Enum != nil {
				for _, option := range field.Enum.Values {
					item.Options = append(item.Options, option.Value)
				}
			}
			if field.Reference != nil {
				lookup := field.Reference.Lookup
				target, targetFound := resourcesByName[field.Reference.Resource]
				reference := &frontendReferenceContract{Resource: field.Reference.Resource, ValueField: field.Reference.ValueField, LabelField: field.Reference.LabelField, ModuleKey: moduleKey}
				item.Label = humanTitle(field.Reference.Resource)
				if targetFound {
					reference.ResourceKey = resourceKeysByName[field.Reference.Resource]
					reference.Endpoint = basemetadata.ResourceAPICollectionPath(target)
					reference.Route = strings.TrimSpace(target.Frontend.Route)
					if reference.Route == "" {
						reference.Route = "/" + strings.ReplaceAll(target.TableName, "_", "-")
					}
					reference.Permission = permissionNamespace + "." + frontendPermissionResource(target) + ".read"
					reference.QuickCreate = !basemetadata.IsPublicReadOnly(target) && target.Frontend.Visible && target.Frontend.Ownership == basemetadata.FrontendStandard
				}
				if lookup != nil {
					if strings.TrimSpace(lookup.ModuleKey) != "" {
						reference.ModuleKey = strings.TrimSpace(lookup.ModuleKey)
					}
					if strings.TrimSpace(lookup.Endpoint) != "" {
						reference.Endpoint = strings.TrimSpace(lookup.Endpoint)
					}
					if strings.TrimSpace(lookup.Route) != "" {
						reference.Route = strings.TrimSpace(lookup.Route)
					}
					reference.Mode = strings.TrimSpace(lookup.Mode)
					reference.SelectThreshold = lookup.SelectThreshold
					reference.SearchFields = append([]string(nil), lookup.SearchFields...)
					if lookup.QuickCreateDisabled {
						reference.QuickCreate = false
					}
				}
				if targetFound {
					if err := validateFrontendReferenceSearchFields(resource.Name, field.JSONName, target, reference.SearchFields); err != nil {
						return err
					}
				}
				item.Reference = reference
			}
			fields = append(fields, item)
		}
		title := strings.TrimSpace(resource.Frontend.Title)
		if title == "" {
			title = humanTitle(resource.Name)
		}
		pagination := frontendPaginationMode(resource.Pagination)
		endpoint := basemetadata.ResourceAPICollectionPath(resource)
		permissionResource := frontendPermissionResource(resource)
		contracts = append(contracts, frontendResourceContract{Key: exported.PackageName, Name: resource.Name, Title: title, Route: route, Endpoint: endpoint, PermissionResource: permissionResource, ReadOnly: basemetadata.IsPublicReadOnly(resource), DeleteDisabled: resource.DeleteDisabled, EAVEnabled: resource.EAV != nil && resource.EAV.Enabled, Group: resource.Frontend.Group, Order: resource.Frontend.Order, SoftDelete: resource.SoftDelete != nil && resource.SoftDelete.Enabled, Pagination: pagination, Fields: fields, Settings: resource.Frontend.Settings})
	}
	sort.Slice(contracts, func(i, j int) bool {
		if contracts[i].Order != contracts[j].Order {
			return contracts[i].Order < contracts[j].Order
		}
		return contracts[i].Title < contracts[j].Title
	})
	contents, err := renderFrontendResourcePages(moduleKey, permissionNamespace, contracts)
	if err != nil {
		return err
	}
	templateContents := renderFrontendResourceTemplates(moduleKey, contracts)
	bindingContents := renderFrontendResourceBindings(moduleKey, permissionNamespace, contracts)
	out := filepath.Join(*uiModuleDir, "resources.gen.tsx")
	templatesOut := filepath.Join(*uiModuleDir, "resource-templates.gen.tsx")
	bindingsOut := filepath.Join(*uiModuleDir, "resource-contract.gen.ts")
	legacyOut := filepath.Join(*uiModuleDir, "resource-catalog.gen.ts")
	if *check {
		current, readErr := os.ReadFile(out)
		if readErr != nil || string(current) != contents {
			return fmt.Errorf("frontend resource pages are stale: %s", out)
		}
		currentTemplates, templatesReadErr := os.ReadFile(templatesOut)
		if templatesReadErr != nil || string(currentTemplates) != templateContents {
			return fmt.Errorf("frontend resource templates are stale: %s", templatesOut)
		}
		currentBindings, bindingsReadErr := os.ReadFile(bindingsOut)
		if bindingsReadErr != nil || string(currentBindings) != bindingContents {
			return fmt.Errorf("frontend resource bindings are stale: %s", bindingsOut)
		}
		if _, legacyErr := os.Stat(legacyOut); legacyErr == nil {
			return fmt.Errorf("legacy frontend resource catalog must be removed: %s", legacyOut)
		}
		if err := validateFrontendModuleRegistration(*uiModuleDir, contracts); err != nil {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(*uiModuleDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, []byte(contents), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(templatesOut, []byte(templateContents), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(bindingsOut, []byte(bindingContents), 0o644); err != nil {
		return err
	}
	if err := os.Remove(legacyOut); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func frontendPermissionResource(resource basemetadata.ResourceDefinition) string {
	name := strings.TrimSpace(resource.Frontend.PermissionResource)
	if name == "" {
		name = strings.TrimSpace(resource.Name)
	}
	if name == "" {
		name = strings.TrimSpace(resource.TableName)
	}
	return normalizePermissionResourceName(name)
}

// normalizePermissionResourceName converts Go-style resource names and common
// separators to the canonical lowercase snake-case permission segment. It is a
// local port of the permissions owner contract so the generator does not
// import the dual-homed permissions package.
func normalizePermissionResourceName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	runes := []rune(value)
	var out strings.Builder
	underscore := false
	for i, current := range runes {
		if current == '_' || current == '-' || current == ' ' || current == '.' {
			if out.Len() > 0 {
				underscore = true
			}
			continue
		}

		if i > 0 && current >= 'A' && current <= 'Z' {
			previous := runes[i-1]
			nextIsLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			previousIsLower := previous >= 'a' && previous <= 'z'
			previousIsDigit := previous >= '0' && previous <= '9'
			if previousIsLower || previousIsDigit || nextIsLower {
				underscore = true
			}
		}
		if underscore && out.Len() > 0 {
			out.WriteByte('_')
		}
		underscore = false
		out.WriteRune(current)
	}

	return strings.Trim(strings.ToLower(out.String()), "_")
}

func frontendPaginationMode(pagination *basemetadata.PaginationDefinition) string {
	if pagination == nil || pagination.Mode == "" {
		return "offset"
	}
	if pagination.Mode == "auto" {
		return "cursor"
	}
	return pagination.Mode
}

func frontendResourceField(resource basemetadata.ResourceDefinition, jsonName string) (basemetadata.FieldDefinition, bool) {
	for _, field := range resource.Fields {
		if field.JSONName == jsonName {
			return field, true
		}
	}
	return basemetadata.FieldDefinition{}, false
}

func validateFrontendReferenceSearchFields(resourceName, fieldName string, target basemetadata.ResourceDefinition, searchFields []string) error {
	for _, searchField := range searchFields {
		targetField, found := frontendResourceField(target, searchField)
		if !found {
			return fmt.Errorf("resource %s field %s references %s with unknown lookup search field %q", resourceName, fieldName, target.Name, searchField)
		}
		fieldType := frontendFieldType(targetField)
		if !targetField.Filterable || (fieldType != "text" && fieldType != "email" && fieldType != "select") {
			return fmt.Errorf("resource %s field %s references %s with non-searchable lookup field %q", resourceName, fieldName, target.Name, searchField)
		}
	}
	return nil
}

func renderFrontendResourcePages(moduleKey, permissionNamespace string, contracts []frontendResourceContract) (string, error) {
	var out strings.Builder
	out.WriteString(frontendResourcePagePreamble)
	out.WriteString("\nconst moduleKey = ")
	moduleJSON, _ := json.Marshal(moduleKey)
	out.Write(moduleJSON)
	out.WriteString(";\n")
	out.WriteString("const permissionNamespace = ")
	namespaceJSON, _ := json.Marshal(permissionNamespace)
	out.Write(namespaceJSON)
	out.WriteString(";\n\n")
	for _, contract := range contracts {
		payload, err := json.MarshalIndent(contract, "", "  ")
		if err != nil {
			return "", err
		}
		component := frontendComponentName(contract.Name)
		variable := lowerFirst(component) + "Resource"
		out.WriteString("const ")
		out.WriteString(variable)
		out.WriteString(" = ")
		out.Write(payload)
		out.WriteString(" as const satisfies ResourceSpec;\n\n")
		out.WriteString("export function ")
		out.WriteString(component)
		out.WriteString("Page() {\n  return <ResourceScreen moduleKey={moduleKey} resource={")
		out.WriteString(variable)
		out.WriteString("} />;\n}\n\n")
	}
	out.WriteString("export const generatedResourcePages: Record<string, React.ComponentType> = {\n")
	for _, contract := range contracts {
		out.WriteString("  ")
		routeJSON, _ := json.Marshal(strings.TrimPrefix(contract.Route, "/"))
		out.Write(routeJSON)
		out.WriteString(": ")
		out.WriteString(frontendComponentName(contract.Name))
		out.WriteString("Page,\n")
	}
	out.WriteString("};\n")
	return out.String(), nil
}

func renderFrontendResourceTemplates(moduleKey string, contracts []frontendResourceContract) string {
	var out strings.Builder
	out.WriteString(`// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1

import { lazyTemplate, type FrontendModule } from "@/packages/module-runtime/src";
`)
	out.WriteString("\nexport const generatedResourceTemplates: FrontendModule[\"templates\"] = {\n")
	for _, contract := range contracts {
		templateJSON, _ := json.Marshal(moduleKey + "Resource:" + strings.TrimPrefix(contract.Route, "/"))
		out.WriteString("  ")
		out.Write(templateJSON)
		out.WriteString(": lazyTemplate(() => import(\"./resources.gen\"), \"")
		out.WriteString(frontendComponentName(contract.Name))
		out.WriteString("Page\"),\n")
	}
	out.WriteString("};\n")
	return out.String()
}

func renderFrontendResourceBindings(moduleKey, permissionNamespace string, contracts []frontendResourceContract) string {
	var out strings.Builder
	out.WriteString(`// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1

import type { ApiBindingDef, FrontendModule, ModuleSettingsItem, PermissionDef, RouteDef } from "@/packages/module-runtime/src";
import type { NavItem } from "@/packages/site-runtime/src";
`)
	out.WriteString("\nexport const generatedResourceRoutes: RouteDef[] = [\n")
	for _, contract := range contracts {
		routeJSON, _ := json.Marshal(contract.Route)
		titleJSON, _ := json.Marshal(contract.Title)
		templateJSON, _ := json.Marshal(moduleKey + "Resource:" + strings.TrimPrefix(contract.Route, "/"))
		permissionJSON, _ := json.Marshal(permissionNamespace + "." + contract.PermissionResource + ".read")
		out.WriteString("  { path: ")
		out.Write(routeJSON)
		out.WriteString(", template: ")
		out.Write(templateJSON)
		out.WriteString(", title: ")
		out.Write(titleJSON)
		out.WriteString(", authRequired: true, layout: \"sidebar\", permission: ")
		out.Write(permissionJSON)
		out.WriteString(" },\n")
	}
	out.WriteString("];\n")
	out.WriteString("\nexport const generatedResourceSettings: ModuleSettingsItem[] = [\n")
	for _, contract := range contracts {
		if contract.Settings == nil {
			continue
		}
		category := strings.TrimSpace(contract.Settings.Category)
		if category == "" {
			category = "Module settings"
		}
		description := strings.TrimSpace(contract.Settings.Description)
		if description == "" {
			description = "Configure " + strings.ToLower(contract.Title) + "."
		}
		settingsOrder := contract.Settings.Order
		if settingsOrder == 0 {
			settingsOrder = contract.Order
		}
		idJSON, _ := json.Marshal(contract.Key)
		categoryJSON, _ := json.Marshal(category)
		titleJSON, _ := json.Marshal(contract.Title)
		descriptionJSON, _ := json.Marshal(description)
		routeJSON, _ := json.Marshal(contract.Route)
		permissionJSON, _ := json.Marshal(permissionNamespace + "." + contract.PermissionResource + ".read")
		keywordsJSON, _ := json.Marshal(contract.Settings.Keywords)
		out.WriteString("  { id: ")
		out.Write(idJSON)
		out.WriteString(", category: ")
		out.Write(categoryJSON)
		out.WriteString(", label: ")
		out.Write(titleJSON)
		out.WriteString(", description: ")
		out.Write(descriptionJSON)
		out.WriteString(", route: ")
		out.Write(routeJSON)
		out.WriteString(", permission: ")
		out.Write(permissionJSON)
		out.WriteString(", order: ")
		out.WriteString(strconv.Itoa(settingsOrder))
		out.WriteString(", keywords: ")
		out.Write(keywordsJSON)
		out.WriteString(" },\n")
	}
	out.WriteString("];\n")
	out.WriteString("\nexport const generatedResourceNav: NavItem[] = [\n")
	for _, contract := range contracts {
		titleJSON, _ := json.Marshal(contract.Title)
		routeJSON, _ := json.Marshal(contract.Route)
		permissionJSON, _ := json.Marshal(permissionNamespace + "." + contract.PermissionResource + ".read")
		out.WriteString("  { label: ")
		out.Write(titleJSON)
		out.WriteString(", href: ")
		out.Write(routeJSON)
		out.WriteString(", permission: ")
		out.Write(permissionJSON)
		out.WriteString(" },\n")
	}
	out.WriteString("];\n")
	out.WriteString("\nexport const generatedResourcePermissions: PermissionDef[] = [\n")
	seenPermissions := map[string]struct{}{}
	for _, contract := range contracts {
		permission := permissionNamespace + "." + contract.PermissionResource
		permissionKeys := []string{permission + ".read"}
		if !contract.ReadOnly {
			permissionKeys = append(permissionKeys, permission+".write")
			if contract.SoftDelete {
				permissionKeys = append(permissionKeys, permission+".delete")
			}
		}
		for _, permissionKey := range permissionKeys {
			if _, exists := seenPermissions[permissionKey]; exists {
				continue
			}
			seenPermissions[permissionKey] = struct{}{}
			permissionJSON, _ := json.Marshal(permissionKey)
			out.WriteString("  { key: ")
			out.Write(permissionJSON)
			out.WriteString(" },\n")
		}
	}
	out.WriteString("];\n")
	out.WriteString("\nexport const generatedResourceApi: ApiBindingDef[] = [\n")
	for _, contract := range contracts {
		idPrefix := contract.Key
		readPermission := permissionNamespace + "." + contract.PermissionResource + ".read"
		writePermission := permissionNamespace + "." + contract.PermissionResource + ".write"
		deletePermission := permissionNamespace + "." + contract.PermissionResource + ".delete"
		writeFrontendAPIBinding(&out, idPrefix+".list", "GET", contract.Endpoint, readPermission)
		writeFrontendAPIBinding(&out, idPrefix+".read", "GET", contract.Endpoint+"/{id}", readPermission)
		if !contract.ReadOnly {
			writeFrontendAPIBinding(&out, idPrefix+".create", "POST", contract.Endpoint, writePermission)
			writeFrontendAPIBinding(&out, idPrefix+".patch", "PATCH", contract.Endpoint+"/{id}", writePermission)
			if contract.SoftDelete {
				writeFrontendAPIBinding(&out, idPrefix+".archive", "POST", contract.Endpoint+"/{id}/archive", deletePermission)
				writeFrontendAPIBinding(&out, idPrefix+".restore", "POST", contract.Endpoint+"/{id}/restore", writePermission)
			}
		}
	}
	out.WriteString("];\n")
	out.WriteString("\nexport function mergeResourceRoutes(customRoutes: RouteDef[] = []): RouteDef[] {\n")
	out.WriteString("  const generatedPaths = new Set(generatedResourceRoutes.map((route) => route.path));\n")
	out.WriteString("  return [...generatedResourceRoutes, ...customRoutes.filter((route) => !generatedPaths.has(route.path))];\n")
	out.WriteString("}\n")
	out.WriteString("\nexport function mergeResourceNav(customNav: NavItem[] = []): NavItem[] {\n")
	out.WriteString("  const generatedPaths = new Set(generatedResourceNav.map((item) => \"href\" in item ? item.href : \"\"));\n")
	out.WriteString("  return [...customNav.filter((item) => !(\"href\" in item) || !generatedPaths.has(item.href)), ...generatedResourceNav];\n")
	out.WriteString("}\n")
	out.WriteString("\nexport function mergeResourcePermissions(customPermissions: PermissionDef[] = []): PermissionDef[] {\n")
	out.WriteString("  const generatedKeys = new Set(generatedResourcePermissions.map((permission) => permission.key));\n")
	out.WriteString("  return [...customPermissions.filter((permission) => !generatedKeys.has(permission.key)), ...generatedResourcePermissions];\n")
	out.WriteString("}\n")
	out.WriteString("\nexport function mergeResourceApi(customApi: ApiBindingDef[] = []): ApiBindingDef[] {\n")
	out.WriteString("  const generatedIds = new Set(generatedResourceApi.map((binding) => binding.id));\n")
	out.WriteString("  return [...customApi.filter((binding) => !generatedIds.has(binding.id)), ...generatedResourceApi];\n")
	out.WriteString("}\n")
	out.WriteString("\ntype ResourceModuleInput = Pick<FrontendModule, \"key\" | \"title\"> & Partial<Omit<FrontendModule, \"key\" | \"title\">>;\n")
	out.WriteString("\nexport function mergeResourceModule(module: ResourceModuleInput, generatedTemplates: FrontendModule[\"templates\"]): FrontendModule {\n")
	out.WriteString("  return {\n")
	out.WriteString("    ...module,\n")
	out.WriteString("    routes: mergeResourceRoutes(module.routes),\n")
	out.WriteString("    nav: mergeResourceNav(module.nav),\n")
	out.WriteString("    permissions: mergeResourcePermissions(module.permissions),\n")
	out.WriteString("    api: mergeResourceApi(module.api),\n")
	out.WriteString("    settings: [...(module.settings || []), ...generatedResourceSettings.filter((item) => !(module.settings || []).some((custom) => custom.id === item.id))],\n")
	out.WriteString("    templates: { ...generatedTemplates, ...module.templates },\n")
	out.WriteString("  };\n")
	out.WriteString("}\n")
	return out.String()
}

func writeFrontendAPIBinding(out *strings.Builder, id, method, path, permission string) {
	idJSON, _ := json.Marshal(id)
	pathJSON, _ := json.Marshal(path)
	permissionJSON, _ := json.Marshal(permission)
	out.WriteString("  { id: ")
	out.Write(idJSON)
	out.WriteString(", method: \"")
	out.WriteString(method)
	out.WriteString("\", path: ")
	out.Write(pathJSON)
	out.WriteString(", permission: ")
	out.Write(permissionJSON)
	out.WriteString(" },\n")
}

func validateFrontendModuleRegistration(uiModuleDir string, contracts []frontendResourceContract) error {
	moduleFile := filepath.Join(uiModuleDir, "module.tsx")
	contents, err := os.ReadFile(moduleFile)
	if err != nil {
		return fmt.Errorf("read frontend module registration: %w", err)
	}
	source := string(contents)
	if len(contracts) > 0 && !strings.Contains(source, "resource-templates.gen") {
		return fmt.Errorf("frontend module must import the generated server template bridge: %s", moduleFile)
	}
	if len(contracts) > 0 && !strings.Contains(source, "resource-contract.gen") {
		return fmt.Errorf("frontend module must import the generated route and API contract: %s", moduleFile)
	}
	for _, line := range strings.Split(source, "\n") {
		if strings.Contains(line, "generatedResourceTemplates") &&
			strings.Contains(line, " from ") &&
			(strings.Contains(line, `"./resources.gen"`) || strings.Contains(line, `/resources.gen"`)) {
			return fmt.Errorf("frontend module must not import templates from the generated client page module: %s", moduleFile)
		}
	}
	if strings.Contains(source, "mergeResourceModule") {
		return nil
	}
	if strings.Contains(source, "mergeResourceRoutes") &&
		strings.Contains(source, "mergeResourceNav") &&
		strings.Contains(source, "generatedResourceTemplates") &&
		strings.Contains(source, "mergeResourcePermissions") &&
		strings.Contains(source, "mergeResourceApi") {
		return nil
	}
	for _, contract := range contracts {
		component := frontendComponentName(contract.Name) + "Page"
		if !strings.Contains(source, component) {
			return fmt.Errorf("frontend module %s does not register %s", moduleFile, component)
		}
		if !strings.Contains(source, fmt.Sprintf("%q", contract.Route)) {
			return fmt.Errorf("frontend module %s does not register route %q", moduleFile, contract.Route)
		}
	}
	return nil
}

func frontendComponentName(value string) string {
	var out strings.Builder
	upper := true
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upper = true
			continue
		}
		if out.Len() == 0 && unicode.IsDigit(r) {
			out.WriteString("Resource")
		}
		if upper {
			r = unicode.ToUpper(r)
			upper = false
		}
		out.WriteRune(r)
	}
	if out.Len() == 0 {
		return "Resource"
	}
	return out.String()
}

func lowerFirst(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return value
	}
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

const frontendResourcePagePreamble = `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
"use client";

import React from "react";
import { Archive, Pencil, RotateCcw } from "lucide-react";
import { apiRequest, createModuleApiClient, getApiBaseUrl } from "@/packages/api-client/src";
import { hasPermission } from "@/packages/auth-runtime/src";
import { useTranslation } from "@/packages/i18n-runtime/src";
import { ResourceForm, ResourcePage, buildResourceListQuery, createEAVFormRuntime, defineResource, resourceFormDefaults, resourceSubmissionPayload, type EAVFormAPIDefinition, type ListEnvelope, type ResourceFilterDefinition, type ResourceFormDefinition, type ResourceFormSubmission, type ResourceRuleParameterCatalog, type ResourceRuleParameterDefinition } from "@/packages/data-ui/resource";

type ResourceReferenceSpec = {
  readonly resource: string;
  readonly resourceKey?: string;
  readonly valueField: string;
  readonly labelField: string;
  readonly moduleKey: string;
  readonly endpoint?: string;
  readonly route?: string;
  readonly permission?: string;
  readonly mode?: "auto" | "select" | "autocomplete";
  readonly selectThreshold?: number;
  readonly searchFields?: readonly string[];
  readonly quickCreate?: boolean;
  readonly filters?: Readonly<Record<string, unknown>>;
};

type ResourceOptionSourceSpec = {
  readonly kind: "static" | "system_catalog" | "resource";
  readonly catalog?: string;
  readonly moduleKey?: string;
  readonly endpoint?: string;
  readonly route?: string;
  readonly valueField?: string;
  readonly labelField?: string;
  readonly searchFields?: readonly string[];
  readonly mode?: "auto" | "select" | "autocomplete";
  readonly selectThreshold?: number;
  readonly quickCreateDisabled?: boolean;
  readonly permission?: string;
  readonly filters?: Readonly<Record<string, unknown>>;
};

type ResourceRuleParameterSourceSpec = {
  readonly moduleKey: string;
  readonly endpoint: string;
  readonly permission: string;
};

type ResourceFieldSpec = {
  readonly key: string;
  readonly label: string;
  readonly type: "text" | "email" | "number" | "boolean" | "date" | "datetime" | "json" | "select" | "relation" | "combobox" | "multiselect" | "time" | "holiday-editor" | "rule-builder" | "accrual-policy-builder" | "textarea";
  readonly required?: boolean;
  readonly creatable?: boolean;
  readonly patchable?: boolean;
  readonly filterable?: boolean;
  readonly sortable?: boolean;
  readonly options?: readonly string[];
  readonly reference?: ResourceReferenceSpec;
  readonly presentation?: {
    readonly control?: string;
    readonly options?: ResourceOptionSourceSpec;
    readonly visibleWhen?: { readonly field: string; readonly equals: unknown };
    readonly ruleParameters?: ResourceRuleParameterSourceSpec;
  };
  readonly rule?: { readonly eligible: boolean; readonly indexed: boolean; readonly operators?: readonly string[] };
};

type ResourceSpec = {
  readonly key: string;
  readonly name: string;
  readonly title: string;
  readonly route: string;
  readonly endpoint: string;
  readonly permissionResource: string;
  readonly readOnly: boolean;
  readonly deleteDisabled: boolean;
  readonly eavEnabled: boolean;
  readonly group?: string;
  readonly order?: number;
  readonly softDelete: boolean;
  readonly paginationMode: "cursor" | "offset";
  readonly fields: readonly ResourceFieldSpec[];
};

type ResourceRow = Record<string, unknown> & { id?: string; deleted_at?: string | null };

function permissionResource(name: string) {
  return name.replace(/([a-z0-9])([A-Z])/g, "$1_$2").replace(/-/g, "_").toLowerCase();
}

function referencePermission(reference: ResourceReferenceSpec, action: "read" | "write") {
  if (!reference.permission) return undefined;
  if (reference.permission.includes(".")) {
    return action === "read" ? reference.permission : reference.permission.replace(/\.read$/, ".write");
  }
  return reference.moduleKey + "." + permissionResource(reference.permission) + "." + action;
}

function referenceOptionSource(reference: ResourceReferenceSpec | undefined): ResourceOptionSourceSpec | undefined {
  if (!reference?.endpoint) return undefined;
  return {
    kind: "resource",
    moduleKey: reference.moduleKey,
    endpoint: reference.endpoint,
    route: reference.route,
    valueField: reference.valueField,
    labelField: reference.labelField,
    searchFields: reference.searchFields,
    mode: reference.mode,
    selectThreshold: reference.selectThreshold,
    quickCreateDisabled: !reference.quickCreate,
    permission: referencePermission(reference, "read"),
  };
}

function requireListEnvelope(payload: unknown): ListEnvelope<ResourceRow> {
  if (!payload || typeof payload !== "object" || !Array.isArray((payload as { items?: unknown }).items)) {
    throw new Error("List response does not match the documented resource contract.");
  }
  return payload as ListEnvelope<ResourceRow>;
}

function lookupOption(row: ResourceRow, reference: ResourceReferenceSpec) {
  const value = String(row[reference.valueField] ?? "");
  const label = String(row[reference.labelField] ?? value);
  return value ? { value, label } : undefined;
}

function relationLookup(reference: ResourceReferenceSpec | undefined) {
  if (!reference?.endpoint) return undefined;
  const threshold = reference.selectThreshold || 50;
  const lookupClient = createModuleApiClient({ baseUrl: getApiBaseUrl(reference.moduleKey), moduleKey: reference.moduleKey });
  const readPermission = referencePermission(reference, "read");
  const createPermission = referencePermission(reference, "write");
  const requestOptions = (signal: AbortSignal) => readPermission ? { signal, permissions: readPermission } : { signal };
  const createHref = reference.quickCreate && reference.route && reference.resourceKey
    ? "/modules/" + reference.moduleKey + reference.route + "?rp_resource=" + encodeURIComponent(reference.moduleKey + "." + reference.resourceKey) + "&rp_mode=create"
    : undefined;
  return {
    mode: (reference.mode || "auto") as "auto" | "select" | "autocomplete",
    selectThreshold: threshold,
    canCreate: Boolean(createHref && (!createPermission || hasPermission(createPermission))),
    createHref,
    loadOptions: async (query: string, signal: AbortSignal) => {
      const params = new URLSearchParams({ limit: String(threshold + 1) });
      const fields = (reference.searchFields || []).filter(Boolean);
      const expressions = Object.entries(reference.filters || {}).map(([field, value]) => "eq(" + field + "," + JSON.stringify(value) + ")");
      if (query.trim() && fields.length) {
        const searchExpressions = fields.map(field => "like(" + field + "," + JSON.stringify(query.trim()) + ")");
        expressions.push(searchExpressions.length === 1 ? searchExpressions[0] : "or(" + searchExpressions.join(",") + ")");
      }
      if (expressions.length) params.set("q", expressions.length === 1 ? expressions[0] : "and(" + expressions.join(",") + ")");
      const payload = requireListEnvelope(await lookupClient.get<unknown>(reference.endpoint + "?" + params, requestOptions(signal)));
      const options = payload.items.map(row => lookupOption(row, reference)).filter((option): option is { label: string; value: string } => Boolean(option));
      const page = payload.page || {};
      const hasMore = Boolean(page.has_more ?? page.hasMore ?? payload.has_more ?? payload.hasMore ?? page.next_cursor ?? page.nextCursor ?? payload.next_cursor ?? payload.nextCursor) || options.length > threshold;
      return { options: options.slice(0, threshold), hasMore };
    },
    resolveOption: async (value: string, signal: AbortSignal) => {
      const row = await lookupClient.get<ResourceRow>(reference.endpoint + "/" + encodeURIComponent(value), requestOptions(signal));
      return lookupOption(row, reference);
    },
  };
}

function optionSourceLookup(source: ResourceOptionSourceSpec | undefined) {
  if (!source || source.kind !== "resource" || !source.moduleKey || !source.endpoint || !source.valueField || !source.labelField) return undefined;
  return relationLookup({
    resource: "",
    valueField: source.valueField,
    labelField: source.labelField,
    moduleKey: source.moduleKey,
    endpoint: source.endpoint,
    route: source.route,
    mode: source.mode,
    selectThreshold: source.selectThreshold,
    searchFields: source.searchFields,
    quickCreate: !source.quickCreateDisabled,
    permission: source.permission,
    filters: source.filters,
  });
}

function fieldLookup(field: ResourceFieldSpec) {
  return optionSourceLookup(field.presentation?.options) || relationLookup(field.reference);
}

function requireRuleParameterEnvelope(payload: unknown): ResourceRuleParameterCatalog {
  if (!payload || typeof payload !== "object") {
    throw new Error("Rule parameter response does not match the documented contract.");
  }
  const envelope = payload as Record<string, unknown>;
  if (!Array.isArray(envelope.parameters) || (envelope.completeness !== "complete" && envelope.completeness !== "degraded")) {
    throw new Error("Rule parameter response does not match the documented contract.");
  }
  const warningInput = envelope.warnings === undefined ? [] : envelope.warnings;
  if (!Array.isArray(warningInput)) throw new Error("Rule parameter warnings must be an array.");
  const warnings = warningInput.map((item) => {
    if (!item || typeof item !== "object") throw new Error("Rule parameter warning must be an object.");
    const warning = item as Record<string, unknown>;
    const code = typeof warning.code === "string" ? warning.code.trim() : "";
    const message = typeof warning.message === "string" ? warning.message.trim() : "";
    if (!code || !message) throw new Error("Rule parameter warning is incomplete.");
    return { code, message };
  });
  const allowedTypes = new Set(["text", "select", "multiselect", "date", "datetime", "number", "boolean", "relation"]);
  const allowedOperators = new Set(["eq", "ne", "lt", "lte", "gt", "gte", "contains", "not_contains", "contains_any", "contains_all", "starts_with", "ends_with", "in", "not_in", "between", "is_null", "not_null", "is_empty", "is_not_empty"]);
  const parameters = envelope.parameters.map((item) => {
    if (!item || typeof item !== "object") throw new Error("Rule parameter must be an object.");
    const input = item as Record<string, unknown>;
    const field = typeof input.field === "string" ? input.field.trim() : "";
    const label = typeof input.label === "string" ? input.label.trim() : "";
    const type = typeof input.type === "string" ? input.type : "";
    const cardinality = input.cardinality === undefined ? "one" : input.cardinality;
    const operators = Array.isArray(input.operators) ? input.operators.map(operator => {
      if (typeof operator !== "string" || !allowedOperators.has(operator)) throw new Error("Rule parameter operator is invalid.");
      return operator as ResourceRuleParameterDefinition["operators"][number];
    }) : [];
    if (!field || !label || !allowedTypes.has(type) || (cardinality !== "one" && cardinality !== "many") || operators.length === 0) throw new Error("Rule parameter is incomplete.");
    const options = Array.isArray(input.options) ? input.options.map(option => {
      if (!option || typeof option !== "object" || typeof (option as Record<string, unknown>).label !== "string" || typeof (option as Record<string, unknown>).value !== "string") throw new Error("Rule parameter option is invalid.");
      return { label: (option as { label: string }).label, value: (option as { value: string }).value };
    }) : undefined;
    let lookup;
    if (input.option_source !== undefined) {
      if (!input.option_source || typeof input.option_source !== "object") throw new Error("Rule parameter option source is invalid.");
      const source = input.option_source as Record<string, unknown>;
      if (source.kind !== "resource" || typeof source.moduleKey !== "string" || typeof source.endpoint !== "string" || typeof source.valueField !== "string" || typeof source.labelField !== "string" || typeof source.permission !== "string") throw new Error("Rule parameter resource source is incomplete.");
      lookup = optionSourceLookup(source as ResourceOptionSourceSpec);
    }
    return { field, label, type: type as ResourceRuleParameterDefinition["type"], cardinality: cardinality as "one" | "many", operators, options, lookup, source: "eav" as const };
  });
  return { parameters, completeness: envelope.completeness, warnings };
}

function ruleParameterSourceKey(source: ResourceRuleParameterSourceSpec | undefined) {
  return source ? [source.moduleKey, source.endpoint, source.permission].join("|") : undefined;
}

function ruleParameterLoader(source: ResourceRuleParameterSourceSpec | undefined) {
  if (!source) return undefined;
  const parameterClient = createModuleApiClient({ baseUrl: getApiBaseUrl(source.moduleKey), moduleKey: source.moduleKey });
  return async (signal: AbortSignal) => requireRuleParameterEnvelope(await parameterClient.get<unknown>(source.endpoint, { signal, permissions: source.permission }));
}

function filterDefinitions(resource: ResourceSpec): ResourceFilterDefinition[] {
  return resource.fields.filter((field) => field.filterable).slice(0, 8).map((field) => ({
    id: field.key,
    field: field.key,
    label: field.label,
    type: field.type === "select" ? "select" : field.type === "boolean" ? "boolean" : field.type === "number" ? "number-range" : field.type === "date" ? "date-range" : field.type === "datetime" ? "datetime-range" : (field.type === "relation" || field.type === "combobox") ? "relation" : "text",
    options: field.options?.map((value) => ({ label: value, value })),
    lookup: (field.type === "relation" || field.type === "combobox") ? fieldLookup(field) : undefined,
  }));
}

function searchableFields(resource: ResourceSpec) {
  return resource.fields
    .filter((field) => field.filterable && (field.type === "text" || field.type === "email" || field.type === "select"))
    .map((field) => field.key);
}

function formDefinition(resource: ResourceSpec, mode: "create" | "patch", row?: ResourceRow): ResourceFormDefinition {
  const fields = resource.fields.filter((field) => mode === "create" ? field.creatable : field.patchable);
  const ruleParameters: ResourceRuleParameterDefinition[] = resource.fields.filter(field => field.rule?.eligible).map(field => ({
    field: field.key,
    label: field.label,
    type: (field.type === "relation" ? "relation" : field.type === "select" ? "select" : field.type === "boolean" ? "boolean" : field.type === "number" ? "number" : field.type === "date" ? "date" : field.type === "datetime" ? "datetime" : "text") as ResourceRuleParameterDefinition["type"],
    operators: [...(field.rule?.operators || ["eq"])] as ResourceRuleParameterDefinition["operators"],
    options: field.options?.map(value => ({ label: value, value })),
    lookup: (field.type === "relation" || field.type === "combobox") ? fieldLookup(field) : undefined,
    source: "static" as const,
  }));
  return {
    id: ` + "`" + `${resource.key}-${mode}${row?.id ? ` + "`" + `-${row.id}` + "`" + ` : ""}` + "`" + `,
    mode,
    submitLabel: mode === "create" ? ` + "`" + `Create ${resource.title.toLowerCase()}` + "`" + ` : "Save changes",
    defaultValues: row,
    fields: fields.map((field) => ({
      id: field.key,
      field: field.key,
      label: field.label,
      type: field.type === "boolean" ? "checkbox" : field.type,
      required: field.required,
      options: field.options?.map((value) => ({ label: value, value })),
      lookup: fieldLookup(field),
      optionSource: field.presentation?.options || referenceOptionSource(field.reference),
      visibleWhen: field.presentation?.visibleWhen,
      ruleParameters: (field.type === "rule-builder" || field.type === "accrual-policy-builder") ? ruleParameters : undefined,
      ruleParameterSourceKey: (field.type === "rule-builder" || field.type === "accrual-policy-builder") ? ruleParameterSourceKey(field.presentation?.ruleParameters) : undefined,
      loadRuleParameters: (field.type === "rule-builder" || field.type === "accrual-policy-builder") ? ruleParameterLoader(field.presentation?.ruleParameters) : undefined,
    })),
  };
}

function ResourceScreen({ moduleKey, resource }: { moduleKey: string; resource: ResourceSpec }) {
  const { t } = useTranslation();
  const text = React.useCallback((suffix: string, fallback: string) => t(moduleKey + "." + resource.key + "." + suffix, { defaultValue: fallback }), [moduleKey, resource.key, t]);
  const [editing, setEditing] = React.useState<ResourceRow>();
  const [reloadKey, setReloadKey] = React.useState(0);
  const [activeForm, setActiveForm] = React.useState<ResourceFormDefinition>();
  const client = React.useMemo(() => createModuleApiClient({ baseUrl: getApiBaseUrl(moduleKey), moduleKey }), [moduleKey]);
  const masterdataClient = React.useMemo(() => createModuleApiClient({ baseUrl: getApiBaseUrl("masterdata"), moduleKey: "masterdata", request: apiRequest }), []);
  const permission = permissionResource(resource.permissionResource);
  const filters = filterDefinitions(resource).map((field) => ({ ...field, label: text("field." + field.field, field.label), options: field.options?.map((option) => ({ ...option, label: text("field." + field.field + ".option." + option.value, option.label) })) }));
  const searchFields = searchableFields(resource);
  const paginationMode = resource.paginationMode === "cursor" ? "keyset" : "offset";
  const staticCreateForm = React.useMemo(() => { const form = formDefinition(resource, "create"); return { ...form, submitLabel: text("action.create", form.submitLabel || "Create"), fields: form.fields.map((field) => ({ ...field, label: text("field." + field.field, field.label), options: field.options?.map((option) => ({ ...option, label: text("field." + field.field + ".option." + option.value, option.label) })) })) }; }, [resource, text]);
  const formRuntime = React.useMemo(() => resource.eavEnabled ? createEAVFormRuntime({
    moduleKey,
    resourceKey: resource.key,
    title: resource.title,
    staticForm: staticCreateForm,
    canEdit: hasPermission("masterdata.custom_form.update"),
    canPublish: hasPermission("masterdata.custom_form.publish"),
    onPublished: setActiveForm,
    transport: {
      get: (path) => masterdataClient.get<EAVFormAPIDefinition>(path, { permissions: "masterdata.custom_form.read" }),
      put: (path, body) => masterdataClient.put<EAVFormAPIDefinition>(path, body, { permissions: "masterdata.custom_form.update" }),
      post: (path, body) => masterdataClient.post<EAVFormAPIDefinition>(path, body, { permissions: "masterdata.custom_form.publish" }),
    },
    resolveOptionSource: optionSourceLookup,
  }) : undefined, [masterdataClient, moduleKey, resource, staticCreateForm]);

  React.useEffect(() => {
    if (!formRuntime) {
      setActiveForm(undefined);
      return;
    }
    let current = true;
    formRuntime.loadActive().then((definition) => { if (current) setActiveForm(definition); });
    return () => { current = false; };
  }, [formRuntime]);

  const createForm = activeForm || staticCreateForm;

  async function lifecycle(row: ResourceRow, operation: "archive" | "restore") {
    if (!row.id) return;
    if (operation === "archive" && !window.confirm(` + "`" + `Archive this ${resource.title.toLowerCase()}?` + "`" + `)) return;
    await client.post(` + "`" + `${resource.endpoint}/${encodeURIComponent(row.id)}/${operation}` + "`" + `, undefined, {
      permissions: ` + "`" + `${permissionNamespace}.${permission}.${operation === "archive" ? "delete" : "write"}` + "`" + `,
    });
    setReloadKey((value) => value + 1);
  }

  const definition = defineResource<ResourceRow>({
    key: ` + "`" + `${moduleKey}.${resource.key}` + "`" + `,
    title: text("title", resource.title),
    description: text("description", ` + "`" + `Manage ${resource.title.toLowerCase()} records.` + "`" + `),
    entity: resource.title.toLowerCase(),
    endpoint: resource.endpoint,
    api: { list: resource.endpoint, get: ` + "`" + `${resource.endpoint}/{id}` + "`" + `, create: resource.endpoint, patch: ` + "`" + `${resource.endpoint}/{id}` + "`" + ` },
    permissions: { list: ` + "`" + `${permissionNamespace}.${permission}.read` + "`" + `, read: ` + "`" + `${permissionNamespace}.${permission}.read` + "`" + `, create: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + `, update: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + `, delete: ` + "`" + `${permissionNamespace}.${permission}.delete` + "`" + ` },
    columns: resource.fields.filter((field) => field.type !== "json").slice(0, 7).map((field) => ({ key: field.key, header: text("field." + field.key, field.label) })),
    filters,
    forms: resource.readOnly ? undefined : { create: createForm },
    formDesigner: formRuntime?.designer,
    actions: resource.readOnly ? [] : [
      { id: "edit", label: "Edit", icon: <Pencil className="h-4 w-4" />, placement: "row", permission: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + `, onClick: setEditing },
      ...(resource.softDelete ? [
        { id: "archive", label: "Archive", icon: <Archive className="h-4 w-4" />, placement: "row" as const, permission: ` + "`" + `${permissionNamespace}.${permission}.delete` + "`" + `, disabledWhen: (row: ResourceRow) => Boolean(row.deleted_at), onClick: (row: ResourceRow) => lifecycle(row, "archive") },
        { id: "restore", label: "Restore", icon: <RotateCcw className="h-4 w-4" />, placement: "row" as const, permission: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + `, disabledWhen: (row: ResourceRow) => !row.deleted_at, onClick: (row: ResourceRow) => lifecycle(row, "restore") },
      ] : []),
    ],
    data: {
      list: async ({ q, search, filters: filterValues, limit, cursor, offset }) => {
        const pagination = paginationMode === "keyset"
          ? { mode: "keyset" as const, limit, cursor }
          : { mode: "offset" as const, limit, offset: offset || 0 };
        const params = buildResourceListQuery(
          { filters, search: { enabled: searchFields.length > 0, searchableFields: searchFields } },
          { q, search, filters: filterValues, pagination },
        );
        return requireListEnvelope(await client.get<unknown>(` + "`" + `${resource.endpoint}?${params}` + "`" + `));
      },
      ...(resource.readOnly ? {} : { create: (submission: ResourceFormSubmission) => client.post<ResourceRow>(resource.endpoint, resourceSubmissionPayload(submission, createForm), { permissions: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + ` }) }),
    },
    pagination: { mode: paginationMode, defaultLimit: 25, pageSizeOptions: [10, 25, 50, 100] },
    display: { defaultView: "table", allowedViews: ["table", "list", "cards"], cardTitleKey: resource.fields.find((field) => field.key === "name") ? "name" : resource.fields[0]?.key },
    search: { enabled: searchFields.length > 0, searchableFields: searchFields, placeholder: text("search.placeholder", ` + "`" + `Search ${resource.title.toLowerCase()}` + "`" + `) },
    emptyState: { title: ` + "`" + `No ${resource.title.toLowerCase()} found` + "`" + `, description: ` + "`" + `Create the first ${resource.title.toLowerCase()} record.` + "`" + `, actionLabel: ` + "`" + `Add ${resource.title}` + "`" + ` },
    loadingState: { message: text("loading", ` + "`" + `Loading ${resource.title.toLowerCase()}...` + "`" + `) },
  });

  async function submitEdit(submission: ResourceFormSubmission) {
    if (!editing?.id) return;
    const editForm = { ...createForm, mode: "patch" as const };
    const payload = resourceSubmissionPayload(submission, editForm);
    await client.patch(` + "`" + `${resource.endpoint}/${encodeURIComponent(editing.id)}?patch_fields=${encodeURIComponent(Object.keys(payload).join(","))}` + "`" + `, payload, {
      permissions: ` + "`" + `${permissionNamespace}.${permission}.write` + "`" + `,
    });
    setEditing(undefined);
    setReloadKey((value) => value + 1);
  }

  if (editing) {
    const editForm = { ...createForm, id: ` + "`" + `${createForm.id}-${editing.id}` + "`" + `, mode: "patch" as const, defaultValues: resourceFormDefaults(editing) };
    return <><ResourcePage resource={definition} reloadKey={reloadKey} canAccessAction={(required) => hasPermission(required)} pageClassName="w-full max-w-none" /><div className="fixed inset-0 z-[90]"><button type="button" className="absolute inset-0 bg-black/55" aria-label="Close edit form" onClick={() => setEditing(undefined)} /><aside role="dialog" aria-modal="true" aria-label={` + "`" + `Edit ${resource.title}` + "`" + `} className="absolute inset-y-0 right-0 w-full max-w-2xl overflow-y-auto border-l border-[color:var(--border)] bg-[color:var(--surface-raised)] p-5 shadow-2xl sm:p-6"><ResourceForm definition={editForm} title={` + "`" + `Edit ${resource.title}` + "`" + `} onCancel={() => setEditing(undefined)} onSubmit={submitEdit} /></aside></div></>;
  }
  return <ResourcePage resource={definition} reloadKey={reloadKey} canAccessAction={(required) => hasPermission(required)} pageClassName="w-full max-w-none" />;
}
`

func frontendFieldType(field basemetadata.FieldDefinition) string {
	if field.Presentation != nil {
		switch field.Presentation.Control {
		case basemetadata.ControlTextarea:
			return "textarea"
		case basemetadata.ControlSelect:
			return "select"
		case basemetadata.ControlAutocomplete:
			return "combobox"
		case basemetadata.ControlMultiSelect:
			return "multiselect"
		case basemetadata.ControlTimeOfDay:
			return "time"
		case basemetadata.ControlHolidayEditor:
			return "holiday-editor"
		case basemetadata.ControlRuleBuilder:
			return "rule-builder"
		case basemetadata.ControlAccrualPolicyBuilder:
			return "accrual-policy-builder"
		}
	}
	switch field.DataType {
	case basemetadata.BOOLEAN:
		return "boolean"
	case basemetadata.INTEGER, basemetadata.LONG, basemetadata.DECIMAL:
		return "number"
	case basemetadata.DATE:
		return "date"
	case basemetadata.DATETIME:
		return "datetime"
	case basemetadata.JSON:
		return "json"
	case basemetadata.ENUM:
		return "select"
	case basemetadata.REFERENCE:
		return "relation"
	default:
		if strings.Contains(strings.ToLower(field.JSONName), "email") {
			return "email"
		}
		return "text"
	}
}

func humanTitle(value string) string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "_", " "), "-", " ")
	var out []rune
	for i, r := range []rune(value) {
		if i > 0 && unicode.IsUpper(r) && !unicode.IsSpace(out[len(out)-1]) {
			out = append(out, ' ')
		}
		out = append(out, r)
	}
	return strings.Title(strings.ToLower(strings.Join(strings.Fields(string(out)), " ")))
}
