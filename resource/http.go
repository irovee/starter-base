package resource

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irovee/starter-base/metadata"
)

// APIExtension carries module-specific API customizations layered onto the
// stock generated pilot template. The zero value preserves stock output
// byte-for-byte. Snippets are Go source with their base indentation removed;
// the generator owns route registration order and applies indentation.
type APIExtension struct {
	// StdExtraImports are full import spec lines appended to the stdlib group,
	// e.g. `"strings"` or `"fmt"`.
	StdExtraImports []string
	// ExtraImportsBefore/After are full import spec lines placed around the
	// primary store (or ossapi) import in the third-party group.
	ExtraImportsBefore []string
	ExtraImportsAfter  []string
	// HandlerBlock replaces the generated Handler doc/type/constructors block
	// before the Routes doc comment.
	HandlerBlock string
	// RoutesCommentExtra appends comment lines after the generated Routes doc
	// line. Auth uses this to point future resource additions at
	// generatedListRoutePermissions.
	RoutesCommentExtra []string
	// BeforeRouteMounts is emitted inside Routes after swagger registration
	// and before generated list routes. Auth EE uses it to mount wave-2/3
	// routes and prepare its wave-5 overlay before scoped list registration.
	BeforeRouteMounts string
	// RouteReplacements overrides individual generated list route lines by
	// exact path. An empty replacement omits the line (used when a custom
	// mount owns the path and delegates to the generated list handler).
	RouteReplacements map[string]string
	// AfterRoutes is emitted after generated list routes, typically to invoke
	// module route mount hooks. A blank line precedes the block.
	AfterRoutes string
	// RouteReturnBlock replaces the stock `return mux` statement. Middleware
	// composition (for example Auth CORSMiddleware/permission wrapper) belongs
	// here so generated-list permission enforcement remains the outermost
	// wrapper.
	RouteReturnBlock string
	// ExtraTopLevelCode is appended after Routes() and before the JSON helper.
	ExtraTopLevelCode string
}

// ModuleExtension carries module-specific additions to module.gen.go wiring.
// The zero value preserves stock output byte-for-byte.
type ModuleExtension struct {
	// StdExtraImports are full import spec lines appended to the stdlib group.
	StdExtraImports []string
	// NewAfterDDL replaces the stock store/API construction block inside New
	// after schema + DDL execution. Auth uses it to resolve runtime ceremony/
	// wave-5 configuration before constructing api.NewWithConfig.
	NewAfterDDL string
}

// writeIndentedBlock writes a snippet with indent prefixed to every non-empty
// line. The snippet must not carry its outer base indentation.
func writeIndentedBlock(b *strings.Builder, block, indent string) {
	block = strings.TrimRight(block, "\n")
	if block == "" {
		return
	}
	for _, line := range strings.Split(block, "\n") {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(indent)
		b.WriteString(line)
		b.WriteString("\n")
	}
}

func writeImportLines(b *strings.Builder, specs []string) {
	for _, spec := range specs {
		fmt.Fprintf(b, "\t%s\n", spec)
	}
}

// GenerateAPI emits api.gen.go for a whole module: Handler shell +
// one list route per resource under /v1/<plurals>. Routes follow the
// harness contract: harness strips /{module}, handler serves /v1/....
func GenerateAPI(module string, defs []metadata.ResourceDefinition) (string, error) {
	return GenerateAPIWithStore(module, defs, "github.com/irovee/irovee/modules/"+module+"/store")
}

// GenerateAPIWithStore emits the same api.gen.go but importing the store
// from storePath. EE-only modules host their store in the EE tree, so
// their api binds the EE store path instead of the OSS one.
func GenerateAPIWithStore(module string, defs []metadata.ResourceDefinition, storePath string) (string, error) {
	return GenerateAPIWithStoreExtension(module, defs, storePath, APIExtension{})
}

// GenerateAPIWithStoreExtension emits api.gen.go with module-specific hook
// points. Generated list routes remain generator-owned; module mounts and
// middleware wrapping are composed at stable hooks so regeneration preserves
// them. Non-extended modules produce byte-identical stock output.
func GenerateAPIWithStoreExtension(module string, defs []metadata.ResourceDefinition, storePath string, ext APIExtension) (string, error) {
	for _, d := range defs {
		if err := metadata.Validate(d); err != nil {
			return "", err
		}
	}
	sorted := append([]metadata.ResourceDefinition(nil), defs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	knownPaths := make(map[string]bool, len(sorted))
	for _, d := range sorted {
		knownPaths["/v1/"+kebab(plural(d.Name))] = true
	}
	for path := range ext.RouteReplacements {
		if !knownPaths[path] {
			return "", fmt.Errorf("generate api %s: route replacement %q does not match a generated list path", module, path)
		}
	}
	var b strings.Builder
	b.WriteString("// Code generated by starter-base. DO NOT EDIT.\n")
	fmt.Fprintf(&b, "// Generator: starter-base oss.v1 api for %s\n", module)
	b.WriteString("package api\n\nimport (\n\t\"encoding/json\"\n\t\"net/http\"\n\t\"strconv\"\n")
	writeImportLines(&b, ext.StdExtraImports)
	b.WriteString("\n")
	writeImportLines(&b, ext.ExtraImportsBefore)
	fmt.Fprintf(&b, "\t%q\n", storePath)
	writeImportLines(&b, ext.ExtraImportsAfter)
	b.WriteString(")\n\n")
	if ext.HandlerBlock != "" {
		b.WriteString(strings.TrimRight(ext.HandlerBlock, "\n"))
		b.WriteString("\n\n")
	} else {
		b.WriteString("// Handler serves the pilot read endpoints.\ntype Handler struct {\n\tstore *store.Store\n}\n\n")
		b.WriteString("// New returns the module HTTP handler.\nfunc New(s *store.Store) *Handler { return &Handler{store: s} }\n\n")
	}
	b.WriteString("// Routes returns the /v1/... sub-router mounted by the harness.\n")
	for _, line := range ext.RoutesCommentExtra {
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("func (h *Handler) Routes() http.Handler {\n\tmux := http.NewServeMux()\n\tmux.Handle(\"/v1/swagger/doc.json\", h.SwaggerHandler())\n")
	if ext.BeforeRouteMounts != "" {
		writeIndentedBlock(&b, ext.BeforeRouteMounts, "\t")
	}
	for _, d := range sorted {
		pl := kebab(plural(d.Name))
		path := "/v1/" + pl
		if replacement, ok := ext.RouteReplacements[path]; ok {
			if replacement != "" {
				writeIndentedBlock(&b, replacement, "\t")
			}
			continue
		}
		fmt.Fprintf(&b, "\tmux.HandleFunc(\"%s\", h.list%s)\n", path, plural(d.Name))
	}
	if ext.AfterRoutes != "" {
		b.WriteString("\n")
		writeIndentedBlock(&b, ext.AfterRoutes, "\t")
	}
	if ext.RouteReturnBlock != "" {
		writeIndentedBlock(&b, ext.RouteReturnBlock, "\t")
	} else {
		b.WriteString("\treturn mux\n")
	}
	b.WriteString("}\n\n")
	if ext.ExtraTopLevelCode != "" {
		b.WriteString(strings.TrimRight(ext.ExtraTopLevelCode, "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString("func writeJSON(w http.ResponseWriter, v any) {\n\tw.Header().Set(\"content-type\", \"application/json\")\n\t_ = json.NewEncoder(w).Encode(v)\n}\n\n")
	b.WriteString("func limitOf(r *http.Request) int {\n\tif raw := r.URL.Query().Get(\"limit\"); raw != \"\" {\n\t\tif n, err := strconv.Atoi(raw); err == nil {\n\t\t\treturn n\n\t\t}\n\t}\n\treturn 20\n}\n")
	for _, d := range sorted {
		pl := plural(d.Name)
		fmt.Fprintf(&b, "\nfunc (h *Handler) list%s(w http.ResponseWriter, r *http.Request) {\n", pl)
		b.WriteString("\tif r.Method != http.MethodGet {\n\t\tw.WriteHeader(http.StatusMethodNotAllowed)\n\t\treturn\n\t}\n")
		if isPaginated(d) {
			fmt.Fprintf(&b, "\titems, err := h.store.List%s(r.Context(), limitOf(r))\n", pl)
		} else {
			fmt.Fprintf(&b, "\titems, err := h.store.List%s(r.Context())\n", pl)
		}
		b.WriteString("\tif err != nil {\n\t\tw.WriteHeader(http.StatusInternalServerError)\n\t\treturn\n\t}\n")
		b.WriteString("\twriteJSON(w, map[string]any{\"items\": items})\n}\n")
	}
	return b.String(), nil
}

// GenerateModule emits module.gen.go: harness registration wiring the
// store + API for one module. The hand-written module.go stays as the
// composition root only if it adds behavior; otherwise the generated
// wiring replaces it.
func GenerateModule(module string, defs []metadata.ResourceDefinition) (string, error) {
	return GenerateModuleWithExtension(module, defs, ModuleExtension{})
}

// GenerateModuleWithExtension emits module.gen.go with optional module-
// specific imports and post-DDL construction so regeneration preserves
// runtime wiring hooks (for example Auth ceremony/wave-5 configuration).
func GenerateModuleWithExtension(module string, defs []metadata.ResourceDefinition, ext ModuleExtension) (string, error) {
	for _, d := range defs {
		if err := metadata.Validate(d); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	b.WriteString("// Code generated by starter-base. DO NOT EDIT.\n")
	fmt.Fprintf(&b, "// Generator: starter-base oss.v1 module wiring for %s\n", module)
	fmt.Fprintf(&b, "package %s\n\nimport (\n\t\"context\"\n", module)
	writeImportLines(&b, ext.StdExtraImports)
	fmt.Fprintf(&b, "\n\t\"github.com/jackc/pgx/v5/pgxpool\"\n\n\t\"github.com/irovee/irovee/app/harness\"\n\t\"github.com/irovee/irovee/modules/%s/api\"\n\t\"github.com/irovee/irovee/modules/%s/store\"\n)\n\n", module, module)
	fmt.Fprintf(&b, "// Module is the harness registration for %s.\ntype Module struct {\n\tstore *store.Store\n\tapi   *api.Handler\n}\n\n", module)
	fmt.Fprintf(&b, "// New builds the module against the shared pool and registers schema.\n// Migrations run idempotently; safe on every boot.\nfunc New(ctx context.Context, pool *pgxpool.Pool, ddl string) (*Module, error) {\n\tif _, err := pool.Exec(ctx, \"CREATE SCHEMA IF NOT EXISTS %s\"); err != nil {\n\t\treturn nil, err\n\t}\n", module)
	b.WriteString("\tif _, err := pool.Exec(ctx, ddl); err != nil {\n\t\treturn nil, err\n\t}\n")
	if ext.NewAfterDDL != "" {
		writeIndentedBlock(&b, ext.NewAfterDDL, "\t")
	} else {
		b.WriteString("\ts := store.New(pool)\n\treturn &Module{store: s, api: api.New(s)}, nil\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("// HarnessModule adapts to the harness registry.\nfunc (m *Module) HarnessModule() harness.Module {\n\treturn harness.Module{\n")
	fmt.Fprintf(&b, "\t\tName:   %q,\n\t\tRoutes: m.api.Routes(),\n", module)
	b.WriteString("\t\tHealth: func(ctx context.Context) error {\n\t\t\t_, err := m.store.List")
	// health probes the first resource alphabetically, matching the
	// List signature: paginated resources take (ctx, 1), catalogs
	// take (ctx). The probe must compile against the generated store.
	sorted := append([]metadata.ResourceDefinition(nil), defs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	probeArgs := "(ctx)"
	if isPaginated(sorted[0]) {
		probeArgs = "(ctx, 1)"
	}
	b.WriteString(plural(sorted[0].Name) + probeArgs + "\n\t\t\treturn err\n\t\t},\n\t}\n}\n\n")
	b.WriteString("// StoreForTest exposes the store to EE decorator tests in the same\n// process. Production code uses HarnessModule; EE wraps the store.\nfunc (m *Module) StoreForTest() *store.Store { return m.store }\n")
	return b.String(), nil
}
