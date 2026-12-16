package swaggerparams

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// EntityConfig defines the Swagger doc generation for one REST resource.
//
// Specification-as-code:
//   - Generated Swagger parameters must reflect metadata-derived fields,
//     includes, query limits, and response envelope types.
//   - Do not add undocumented query parameters here; route docs must stay
//     aligned with query.ParseQuery.
type EntityConfig struct {
	EntityName       string
	Tag              string
	Route            string
	ItemResponseType string
	ListResponseType string
	ResponseImport   string
	CreateType       string
	UpdateType       string
	IDParam          string
	FilterFields     []string
	SelectFields     []string
	IncludeAliases   []string
	QueryMaxCost     int
	OutputPath       string
	PackageName      string
	Overrides        EndpointOverrides
}

// SimpleEndpointConfig defines non-CRUD endpoints for Swagger generation.
type SimpleEndpointConfig struct {
	Name           string
	Tag            string
	Route          string
	Method         string
	Summary        string
	Description    string
	ResponseType   string
	ResponseCode   int
	ResponseImport string
	OutputPath     string
	PackageName    string
}

// RouteParam describes a Swagger parameter.
type RouteParam struct {
	TypeImport       string // Exact import path for a body type outside ResponseImport.
	Name             string
	In               string
	Type             string
	Required         bool
	Description      string
	Enum             []string
	CollectionFormat string
}

// RouteDoc describes a single endpoint for Swagger generation.
type RouteDoc struct {
	Tag               string
	Summary           string
	Description       string
	ResponseType      string
	ErrorResponseType string
	ResponseImport    string
	ResponseCode      int
	Consumes          []string
	Params            []RouteParam
	Security          []string
}

// RouteConfig defines a single endpoint doc entry.
type RouteConfig struct {
	Name        string
	Method      string
	Path        string
	PackageName string
	OutputPath  string
	Doc         RouteDoc
}

// EndpointOverrides lets callers customize summaries/descriptions per endpoint.
type EndpointOverrides struct {
	CreateSummary string
	GetSummary    string
	ListSummary   string
	UpdateSummary string
	DeleteSummary string
	CreateDesc    string
	GetDesc       string
	ListDesc      string
	UpdateDesc    string
	DeleteDesc    string
}

// Generate writes swagger doc stubs for each entity config.
//
// Side effects:
//   - Creates parent directories when needed.
//   - Rewrites generated Swagger stub files deterministically.
//
// AI-MAINTENANCE-NOTE:
// Generated stubs should be regenerated from configs, not hand-edited.
func Generate(configs []EntityConfig) error {
	for _, cfg := range configs {
		if err := writeAllDocs(cfg); err != nil {
			return fmt.Errorf("%s: %w", cfg.EntityName, err)
		}
	}
	return nil
}

// GenerateExtras writes Swagger docs for non-CRUD endpoints.
func GenerateExtras(configs []SimpleEndpointConfig) error {
	for _, cfg := range configs {
		if err := writeSimpleDoc(cfg); err != nil {
			return fmt.Errorf("%s: %w", cfg.Name, err)
		}
	}
	return nil
}

// GenerateRoutes writes Swagger docs for route configs.
//
// FRAMEWORK-EXTENSION-POINT:
// Modules with custom routes can use RouteConfig so runtime route declarations
// and Swagger stubs remain connected.
func GenerateRoutes(routes []RouteConfig) error {
	grouped := make(map[string][]RouteConfig)
	for _, route := range routes {
		if route.OutputPath == "" {
			return fmt.Errorf("missing OutputPath for %s", route.Name)
		}
		grouped[route.OutputPath] = append(grouped[route.OutputPath], route)
	}

	for path, items := range grouped {
		if err := writeRouteDocs(path, items); err != nil {
			return err
		}
	}
	return nil
}

func writeAllDocs(cfg EntityConfig) error {
	if err := os.MkdirAll(filepath.Dir(cfg.OutputPath), 0o755); err != nil {
		return err
	}

	var buf bytes.Buffer
	writeSwaggerParamsHeader(&buf, cfg.PackageName)
	importSet := map[string]struct{}{"github.com/irovee/starter-base/response": {}}
	if cfg.ResponseImport != "" {
		importSet[cfg.ResponseImport] = struct{}{}
	}
	imports := make([]string, 0, len(importSet))
	for imp := range importSet {
		imports = append(imports, imp)
	}
	sortStrings(imports)
	if len(imports) > 0 {
		buf.WriteString("import (\n")
		for _, imp := range imports {
			buf.WriteString("\t\"" + imp + "\"\n")
		}
		buf.WriteString(")\n\n")
	}
	buf.WriteString("var _ = response.ErrorBody{}\n")
	buf.WriteString("\n")
	if cfg.ResponseImport != "" {
		writeTypeAlias(&buf, cfg.ItemResponseType)
		writeTypeAlias(&buf, cfg.ListResponseType)
		writeTypeAlias(&buf, cfg.CreateType)
		writeTypeAlias(&buf, cfg.UpdateType)
		buf.WriteString("\n")
	}

	writeCreateDoc(&buf, cfg)
	writeGetDoc(&buf, cfg)
	writeListDoc(&buf, cfg, cfg.FilterFields)
	writeUpdateDoc(&buf, cfg)
	writeDeleteDoc(&buf, cfg)

	return os.WriteFile(cfg.OutputPath, buf.Bytes(), 0o644)
}

func writeSimpleDoc(cfg SimpleEndpointConfig) error {
	if err := os.MkdirAll(filepath.Dir(cfg.OutputPath), 0o755); err != nil {
		return err
	}

	method := strings.ToLower(cfg.Method)
	if method == "" {
		method = "get"
	}
	code := cfg.ResponseCode
	if code == 0 {
		code = 200
	}

	var buf bytes.Buffer
	writeSwaggerParamsHeader(&buf, cfg.PackageName)
	if cfg.ResponseImport != "" {
		buf.WriteString("import (\n")
		buf.WriteString("\t\"" + cfg.ResponseImport + "\"\n")
		buf.WriteString(")\n\n")
	}
	if cfg.ResponseImport != "" && cfg.ResponseType != "" {
		buf.WriteString("var _ = " + cfg.ResponseType + "{}\n\n")
	}

	fnName := cfg.Name + "SwaggerDoc"
	buf.WriteString("// " + fnName + " documents the endpoint.\n")
	buf.WriteString("// @Summary " + cfg.Summary + "\n")
	if cfg.Description != "" {
		buf.WriteString("// @Description " + cfg.Description + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	writeProduceAndSuccess(&buf, code, cfg.ResponseType)
	buf.WriteString("// @Router " + cfg.Route + " [" + method + "]\n")
	buf.WriteString("func " + fnName + "() {}\n")

	return os.WriteFile(cfg.OutputPath, buf.Bytes(), 0o644)
}

func writeRouteDocs(outputPath string, routes []RouteConfig) error {
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return err
	}

	packageName := routes[0].PackageName
	imports := make(map[string]struct{})
	typeRefs := make(map[string]struct{})

	for _, route := range routes {
		if route.PackageName != packageName {
			return fmt.Errorf("mixed package names in %s", outputPath)
		}
		imports["github.com/irovee/starter-base/response"] = struct{}{}
		typeRefs["response.ErrorBody"] = struct{}{}
		if route.Doc.ResponseImport != "" {
			imports[route.Doc.ResponseImport] = struct{}{}
		}
		if route.Doc.ResponseType != "" && route.Doc.ResponseType != "file" {
			typeRefs[route.Doc.ResponseType] = struct{}{}
		}
		for _, param := range route.Doc.Params {
			if param.In == "body" && param.Type != "" {
				if param.TypeImport != "" {
					imports[param.TypeImport] = struct{}{}
				}
				typeRefs[param.Type] = struct{}{}
			}
		}
	}

	preferredAliases := make(map[string]string)
	for _, route := range routes {
		for _, param := range route.Doc.Params {
			if param.In != "body" || param.TypeImport == "" {
				continue
			}
			ident, _ := splitQualified(strings.TrimLeft(param.Type, "*[]"))
			if ident == "" {
				return fmt.Errorf("body type %q with TypeImport must be qualified", param.Type)
			}
			if existing := preferredAliases[param.TypeImport]; existing != "" && existing != ident {
				return fmt.Errorf("conflicting parameter aliases for %s", param.TypeImport)
			}
			preferredAliases[param.TypeImport] = ident
		}
	}
	for _, route := range routes {
		if route.Doc.ResponseImport == "" || route.Doc.ResponseType == "" || route.Doc.ResponseType == "file" {
			continue
		}
		core := strings.TrimLeft(route.Doc.ResponseType, "*[]")
		pkgIdent, _ := splitQualified(core)
		if pkgIdent == "" {
			continue
		}
		if existing := preferredAliases[route.Doc.ResponseImport]; existing != "" && existing != pkgIdent {
			return fmt.Errorf("conflicting package aliases %q and %q for %s", existing, pkgIdent, route.Doc.ResponseImport)
		}
		preferredAliases[route.Doc.ResponseImport] = pkgIdent
	}

	importAliases := make(map[string]string, len(imports)*2)
	importAliasByPath := make(map[string]string, len(imports))
	importByIdent := make(map[string]string, len(imports))
	for imp := range imports {
		ident := filepath.Base(imp)
		alias := preferredAliases[imp]
		if alias == "" {
			alias = importAlias(imp)
		}
		importAliasByPath[imp] = alias
		if _, exists := importByIdent[ident]; !exists {
			importAliases[ident] = alias
			importByIdent[ident] = imp
		}
		if preferredAliases[imp] != "" {
			importAliases[alias] = alias
			importByIdent[alias] = imp
		}
	}

	aliases := map[string]string{}
	structBodies := map[string]string{}
	structOwners := map[string]string{}
	structImports := map[string]map[string]struct{}{}
	for {
		aliasTargets := collectAliasTargets(typeRefs)
		aliases = make(map[string]string, len(aliasTargets))
		for _, target := range aliasTargets {
			pkgIdent, typeName := splitQualified(target)
			if pkgIdent == "" || typeName == "" {
				continue
			}
			pkgAlias := importAliases[pkgIdent]
			if pkgAlias == "" {
				pkgAlias = pkgIdent
			}
			aliases[target] = pkgAlias + "." + typeName
		}
		structBodies, structOwners, structImports = resolveStructBodies(outputPath, aliases, importByIdent)
		if !augmentTypeRefsFromStructs(typeRefs, structBodies, structOwners) {
			break
		}
	}
	usedImports := make(map[string]struct{})
	usesDecimal := false
	for _, body := range structBodies {
		if strings.Contains(body, "decimal.") {
			usesDecimal = true
			break
		}
	}
	if len(aliases) > 0 {
		for ref := range aliases {
			pkgIdent, typeName := splitQualified(ref)
			if pkgIdent == "" || typeName == "" {
				continue
			}
			if structBodies[typeName] != "" {
				continue
			}
			if imp := importByIdent[pkgIdent]; imp != "" {
				usedImports[imp] = struct{}{}
			}
		}
		for _, deps := range structImports {
			for imp := range deps {
				usedImports[imp] = struct{}{}
			}
		}
	} else if len(typeRefs) > 0 {
		for ref := range typeRefs {
			core := ref
			for strings.HasPrefix(core, "[]") {
				core = strings.TrimPrefix(core, "[]")
			}
			for strings.HasPrefix(core, "*") {
				core = strings.TrimPrefix(core, "*")
			}
			pkgIdent, _ := splitQualified(core)
			if pkgIdent == "" {
				continue
			}
			if imp := importByIdent[pkgIdent]; imp != "" {
				usedImports[imp] = struct{}{}
			}
		}
	}
	if usesDecimal {
		usedImports["github.com/shopspring/decimal"] = struct{}{}
	}

	// Rewrite route doc types to local alias names where applicable.
	for i := range routes {
		routes[i].Doc.ResponseType = rewriteDocType(routes[i].Doc.ResponseType, aliases)
		routes[i].Doc.ErrorResponseType = rewriteDocType("response.ErrorBody", aliases)
		for j := range routes[i].Doc.Params {
			routes[i].Doc.Params[j].Type = rewriteDocType(routes[i].Doc.Params[j].Type, aliases)
		}
	}

	var buf bytes.Buffer
	writeSwaggerParamsHeader(&buf, packageName)
	if len(usedImports) > 0 {
		orderedImports := make([]string, 0, len(usedImports))
		for imp := range usedImports {
			orderedImports = append(orderedImports, imp)
		}
		sortStrings(orderedImports)
		buf.WriteString("import (\n")
		for _, imp := range orderedImports {
			alias := importAliasByPath[imp]
			if alias != "" && alias != filepath.Base(imp) {
				buf.WriteString("\t" + alias + " \"" + imp + "\"\n")
				continue
			}
			buf.WriteString("\t\"" + imp + "\"\n")
		}
		buf.WriteString(")\n\n")
	}
	if len(aliases) > 0 {
		aliasNames := make([]string, 0, len(aliases))
		for ref := range aliases {
			_, typeName := splitQualified(ref)
			if typeName == "" {
				continue
			}
			aliasNames = append(aliasNames, typeName)
		}
		// Deterministic order.
		sortStrings(aliasNames)
		for _, name := range aliasNames {
			qualified := ""
			for ref, target := range aliases {
				_, typeName := splitQualified(ref)
				if typeName == name {
					qualified = target
					break
				}
			}
			if qualified == "" {
				continue
			}
			buf.WriteString("// @name " + name + "\n")
			if body := structBodies[name]; body != "" {
				buf.WriteString("type " + name + " struct {\n")
				buf.WriteString(body)
				buf.WriteString("}\n\n")
				continue
			}
			buf.WriteString("type " + name + " " + qualified + "\n\n")
		}
	} else if len(typeRefs) > 0 {
		for ref := range typeRefs {
			buf.WriteString("var _ = " + ref + "{}\n")
		}
		buf.WriteString("\n")
	}

	for _, route := range routes {
		writeRouteDoc(&buf, route)
	}

	return os.WriteFile(outputPath, []byte(strings.TrimRight(buf.String(), "\n")+"\n"), 0o644)
}

func writeRouteDoc(buf *bytes.Buffer, route RouteConfig) {
	route.Doc.Params = mergeRouteParams(route.Path, route.Doc.Params)
	method := strings.ToLower(route.Method)
	if method == "" {
		method = "get"
	}
	code := route.Doc.ResponseCode
	if code == 0 {
		code = 200
	}

	fnName := route.Name + "SwaggerDoc"
	buf.WriteString("// " + fnName + " documents the endpoint.\n")
	buf.WriteString("// @Summary " + route.Doc.Summary + "\n")
	if route.Doc.Description != "" {
		buf.WriteString("// @Description " + route.Doc.Description + "\n")
	}
	if route.Doc.Tag != "" {
		buf.WriteString("// @Tags " + route.Doc.Tag + "\n")
	}
	for _, security := range route.Doc.Security {
		if strings.TrimSpace(security) == "" {
			continue
		}
		buf.WriteString("// @Security " + security + "\n")
	}
	if len(route.Doc.Consumes) > 0 {
		buf.WriteString("// @Accept " + strings.Join(route.Doc.Consumes, ",") + "\n")
	}
	writeProduce(buf, route.Doc.ResponseType)
	for _, param := range route.Doc.Params {
		required := "false"
		if param.Required {
			required = "true"
		}
		desc := param.Description
		if desc == "" {
			desc = param.Name
		}
		line := "// @Param " + param.Name + " " + param.In + " " + param.Type + " " + required + " \"" + desc + "\""
		if len(param.Enum) > 0 {
			line += " enums(" + strings.Join(param.Enum, ",") + ")"
		}
		if param.CollectionFormat != "" {
			line += " collectionFormat(" + param.CollectionFormat + ")"
		}
		buf.WriteString(line + "\n")
	}
	writeSuccess(buf, code, route.Doc.ResponseType)
	writeFailureDocs(buf, route.Doc.ErrorResponseType, routeFailureStatuses(route.Method, code)...)
	buf.WriteString("// @Router " + route.Path + " [" + method + "]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeProduceAndSuccess(buf *bytes.Buffer, code int, responseType string) {
	writeProduce(buf, responseType)
	writeSuccess(buf, code, responseType)
}

func writeProduce(buf *bytes.Buffer, responseType string) {
	if responseType == "file" {
		buf.WriteString("// @Produce octet-stream\n")
		return
	}
	buf.WriteString("// @Produce json\n")
}

func writeSuccess(buf *bytes.Buffer, code int, responseType string) {
	switch responseType {
	case "":
		buf.WriteString("// @Success " + fmt.Sprint(code) + "\n")
	case "file":
		buf.WriteString("// @Success " + fmt.Sprint(code) + " {file} file\n")
	default:
		buf.WriteString("// @Success " + fmt.Sprint(code) + " {object} " + responseType + "\n")
	}
}

func mergeRouteParams(path string, params []RouteParam) []RouteParam {
	extracted := extractPathParams(path)
	if len(extracted) == 0 {
		return params
	}

	existing := make(map[string]RouteParam, len(params))
	for _, param := range params {
		if param.In == "path" {
			existing[param.Name] = param
		}
	}

	out := make([]RouteParam, 0, len(params)+len(extracted))
	used := make(map[string]struct{}, len(extracted))
	for _, name := range extracted {
		param, ok := existing[name]
		if !ok {
			param = RouteParam{
				Name:        name,
				In:          "path",
				Type:        "string",
				Required:    true,
				Description: name,
			}
		} else {
			param.In = "path"
			param.Required = true
			if param.Type == "" {
				param.Type = "string"
			}
			if param.Description == "" {
				param.Description = name
			}
		}
		out = append(out, param)
		used[name] = struct{}{}
	}

	for _, param := range params {
		if param.In == "path" {
			if _, ok := used[param.Name]; ok {
				continue
			}
		}
		out = append(out, param)
	}
	return out
}

func extractPathParams(path string) []string {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	parts := strings.Split(path, "/")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{})
	for _, part := range parts {
		if part == "" {
			continue
		}
		name := ""
		switch {
		case strings.HasPrefix(part, ":") && len(part) > 1:
			name = strings.TrimPrefix(part, ":")
		case strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && len(part) > 2:
			name = strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")
		}
		if name == "" {
			continue
		}
		name = strings.TrimSuffix(name, "?")
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func writeTypeAlias(buf *bytes.Buffer, typeName string) {
	if typeName == "" {
		return
	}
	buf.WriteString("var _ = " + typeName + "{}\n")
}

func importAlias(path string) string {
	base := filepath.Base(path)
	base = strings.ReplaceAll(base, "-", "_")
	base = strings.ReplaceAll(base, ".", "_")
	return base
}

func splitQualified(ref string) (pkgIdent, typeName string) {
	parts := strings.Split(ref, ".")
	if len(parts) < 2 {
		return "", ""
	}
	pkgIdent = parts[len(parts)-2]
	typeName = parts[len(parts)-1]
	return pkgIdent, typeName
}

func collectAliasTargets(typeRefs map[string]struct{}) []string {
	out := make([]string, 0, len(typeRefs))
	for ref := range typeRefs {
		core := ref
		for strings.HasPrefix(core, "[]") {
			core = strings.TrimPrefix(core, "[]")
		}
		for strings.HasPrefix(core, "*") {
			core = strings.TrimPrefix(core, "*")
		}
		if strings.Count(core, ".") == 1 {
			out = append(out, core)
		}
	}
	return out
}

func rewriteDocType(ref string, aliases map[string]string) string {
	if ref == "" {
		return ref
	}
	prefix := ""
	core := ref
	for strings.HasPrefix(core, "[]") {
		prefix += "[]"
		core = strings.TrimPrefix(core, "[]")
	}
	for strings.HasPrefix(core, "*") {
		prefix += "*"
		core = strings.TrimPrefix(core, "*")
	}
	if _, ok := aliases[core]; !ok {
		return ref
	}
	_, typeName := splitQualified(core)
	if typeName == "" {
		return ref
	}
	return prefix + typeName
}

func sortStrings(items []string) {
	if len(items) < 2 {
		return
	}
	// Simple insertion sort to avoid pulling in extra dependencies.
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && items[j] < items[j-1] {
			items[j], items[j-1] = items[j-1], items[j]
			j--
		}
	}
}

func resolveStructBodies(outputPath string, aliases map[string]string, importByIdent map[string]string) (map[string]string, map[string]string, map[string]map[string]struct{}) {
	moduleRoot, modulePath, ok := findModule(outputPath)
	if !ok {
		return nil, nil, nil
	}
	out := make(map[string]string)
	owners := make(map[string]string)
	depsByType := make(map[string]map[string]struct{})
	for ref := range aliases {
		pkgIdent, typeName := splitQualified(ref)
		if pkgIdent == "" || typeName == "" {
			continue
		}
		importPath := importByIdent[pkgIdent]
		if importPath == "" || !strings.HasPrefix(importPath, modulePath) {
			continue
		}
		dir := moduleRoot + strings.TrimPrefix(importPath, modulePath)
		body, depImports := extractStructBody(dir, typeName)
		if body != "" {
			out[typeName] = body
			owners[typeName] = pkgIdent
			depsByType[typeName] = depImports
		}
	}
	return out, owners, depsByType
}

func findModule(fromPath string) (root string, modulePath string, ok bool) {
	dir := filepath.Dir(fromPath)
	for {
		mod := filepath.Join(dir, "go.mod")
		data, err := os.ReadFile(mod)
		if err == nil {
			lines := strings.Split(string(data), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					return dir, strings.TrimSpace(strings.TrimPrefix(line, "module ")), true
				}
			}
			return "", "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

func extractStructBody(dir string, typeName string) (string, map[string]struct{}) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info os.FileInfo) bool {
		name := info.Name()
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	}, parser.ParseComments)
	if err != nil {
		return "", nil
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.TYPE {
					continue
				}
				for _, spec := range gen.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name.Name != typeName {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						return "", nil
					}
					return renderStructBody(fset, st), collectStructImportPaths(file, st)
				}
			}
		}
	}
	return "", nil
}

func renderStructBody(fset *token.FileSet, st *ast.StructType) string {
	var b strings.Builder
	for _, field := range st.Fields.List {
		typeStr := exprString(fset, field.Type)
		tagStr := ""
		if field.Tag != nil {
			tagStr = " " + field.Tag.Value
		}
		if len(field.Names) == 0 {
			b.WriteString("\t" + typeStr + tagStr + "\n")
			continue
		}
		for _, name := range field.Names {
			b.WriteString("\t" + name.Name + " " + typeStr + tagStr + "\n")
		}
	}
	return b.String()
}

func collectStructImportPaths(file *ast.File, st *ast.StructType) map[string]struct{} {
	if file == nil || st == nil {
		return nil
	}
	importsByIdent := make(map[string]string)
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		ident := filepath.Base(path)
		if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "." && imp.Name.Name != "_" {
			ident = imp.Name.Name
		}
		importsByIdent[ident] = path
	}
	if len(importsByIdent) == 0 {
		return nil
	}
	idents := make(map[string]struct{})
	for _, field := range st.Fields.List {
		collectExprPackageIdents(field.Type, idents)
	}
	if len(idents) == 0 {
		return nil
	}
	out := make(map[string]struct{})
	for ident := range idents {
		if path := importsByIdent[ident]; path != "" {
			out[path] = struct{}{}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func collectExprPackageIdents(expr ast.Expr, out map[string]struct{}) {
	if expr == nil || out == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.SelectorExpr:
		if ident, ok := node.X.(*ast.Ident); ok {
			out[ident.Name] = struct{}{}
		} else {
			collectExprPackageIdents(node.X, out)
		}
	case *ast.StarExpr:
		collectExprPackageIdents(node.X, out)
	case *ast.ArrayType:
		collectExprPackageIdents(node.Elt, out)
	case *ast.MapType:
		collectExprPackageIdents(node.Key, out)
		collectExprPackageIdents(node.Value, out)
	case *ast.IndexExpr:
		collectExprPackageIdents(node.X, out)
		collectExprPackageIdents(node.Index, out)
	case *ast.IndexListExpr:
		collectExprPackageIdents(node.X, out)
		for _, idx := range node.Indices {
			collectExprPackageIdents(idx, out)
		}
	case *ast.Ellipsis:
		collectExprPackageIdents(node.Elt, out)
	case *ast.ParenExpr:
		collectExprPackageIdents(node.X, out)
	case *ast.ChanType:
		collectExprPackageIdents(node.Value, out)
	case *ast.FuncType:
		if node.Params != nil {
			for _, field := range node.Params.List {
				collectExprPackageIdents(field.Type, out)
			}
		}
		if node.Results != nil {
			for _, field := range node.Results.List {
				collectExprPackageIdents(field.Type, out)
			}
		}
	case *ast.StructType:
		for _, field := range node.Fields.List {
			collectExprPackageIdents(field.Type, out)
		}
	case *ast.InterfaceType:
		for _, field := range node.Methods.List {
			collectExprPackageIdents(field.Type, out)
		}
	}
}

func exprString(fset *token.FileSet, expr ast.Expr) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, expr)
	return buf.String()
}

func augmentTypeRefsFromStructs(typeRefs map[string]struct{}, structBodies map[string]string, owners map[string]string) bool {
	changed := false
	for typeName, body := range structBodies {
		pkgIdent := owners[typeName]
		if pkgIdent == "" || body == "" {
			continue
		}
		for _, dep := range collectStructDeps(body) {
			if dep == "" || dep == typeName {
				continue
			}
			if !isExported(dep) {
				continue
			}
			ref := pkgIdent + "." + dep
			if _, ok := typeRefs[ref]; ok {
				continue
			}
			typeRefs[ref] = struct{}{}
			changed = true
		}
	}
	return changed
}

func collectStructDeps(body string) []string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	seen := make(map[string]struct{})
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		typeStr := ""
		if len(fields) == 1 {
			typeStr = fields[0]
		} else {
			typeStr = fields[1]
		}
		for _, ident := range typeIdentifiers(typeStr) {
			if _, ok := seen[ident]; ok {
				continue
			}
			seen[ident] = struct{}{}
			out = append(out, ident)
		}
	}
	return out
}

func typeIdentifiers(typeStr string) []string {
	typeStr = strings.TrimSpace(typeStr)
	if typeStr == "" {
		return nil
	}
	for strings.HasPrefix(typeStr, "[]") {
		typeStr = strings.TrimPrefix(typeStr, "[]")
	}
	for strings.HasPrefix(typeStr, "*") {
		typeStr = strings.TrimPrefix(typeStr, "*")
	}
	if strings.HasPrefix(typeStr, "map[") {
		end := strings.Index(typeStr, "]")
		if end == -1 || end+1 >= len(typeStr) {
			return nil
		}
		return typeIdentifiers(typeStr[end+1:])
	}
	if strings.Contains(typeStr, ".") {
		return nil
	}
	return []string{typeStr}
}

func isExported(name string) bool {
	if name == "" {
		return false
	}
	r := rune(name[0])
	return r >= 'A' && r <= 'Z'
}

func writeCreateDoc(buf *bytes.Buffer, cfg EntityConfig) {
	fnName := "Create" + cfg.EntityName + "SwaggerDoc"
	summary := firstNonEmpty(cfg.Overrides.CreateSummary, "Create "+strings.ToLower(cfg.EntityName))
	desc := cfg.Overrides.CreateDesc

	buf.WriteString("// " + fnName + " documents the create endpoint.\n")
	buf.WriteString("// @Summary " + summary + "\n")
	if desc != "" {
		buf.WriteString("// @Description " + desc + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	buf.WriteString("// @Accept json\n")
	buf.WriteString("// @Produce json\n")
	if cfg.CreateType != "" {
		buf.WriteString("// @Param payload body " + cfg.CreateType + " true \"" + cfg.EntityName + " payload\"\n")
	}
	if cfg.ItemResponseType != "" {
		buf.WriteString("// @Success 201 {object} " + cfg.ItemResponseType + "\n")
	} else {
		buf.WriteString("// @Success 201\n")
	}
	writeFailureDocs(buf, "response.ErrorBody", 400, 500)
	buf.WriteString("// @Router " + cfg.Route + " [post]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeGetDoc(buf *bytes.Buffer, cfg EntityConfig) {
	fnName := "Get" + cfg.EntityName + "SwaggerDoc"
	summary := firstNonEmpty(cfg.Overrides.GetSummary, "Get a "+strings.ToLower(cfg.EntityName))
	desc := cfg.Overrides.GetDesc

	buf.WriteString("// " + fnName + " documents the get endpoint.\n")
	buf.WriteString("// @Summary " + summary + "\n")
	if desc != "" {
		buf.WriteString("// @Description " + desc + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	buf.WriteString("// @Produce json\n")
	buf.WriteString("// @Param " + cfg.IDParam + " path string true \"" + cfg.EntityName + " ID\"\n")
	if cfg.ItemResponseType != "" {
		buf.WriteString("// @Success 200 {object} " + cfg.ItemResponseType + "\n")
	} else {
		buf.WriteString("// @Success 200\n")
	}
	writeFailureDocs(buf, "response.ErrorBody", 400, 404, 500)
	buf.WriteString("// @Router " + cfg.Route + "/{" + cfg.IDParam + "} [get]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeListDoc(buf *bytes.Buffer, cfg EntityConfig, fields []string) {
	fnName := "List" + cfg.EntityName + "SwaggerDoc"
	summary := firstNonEmpty(cfg.Overrides.ListSummary, "List "+strings.ToLower(cfg.EntityName)+"s")
	desc := cfg.Overrides.ListDesc

	buf.WriteString("// " + fnName + " documents the list endpoint.\n")
	buf.WriteString("// @Summary " + summary + "\n")
	if cfg.QueryMaxCost > 0 {
		costDesc := fmt.Sprintf("Query cost budget: max %d.", cfg.QueryMaxCost)
		if desc == "" {
			desc = costDesc
		} else {
			desc += " " + costDesc
		}
	}
	if desc != "" {
		buf.WriteString("// @Description " + desc + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	buf.WriteString("// @Produce json\n")
	buf.WriteString("// @Param limit query int false \"Limit\"\n")
	buf.WriteString("// @Param offset query int false \"Offset\"\n")
	buf.WriteString("// @Param after query string false \"Opaque cursor for the next page\"\n")
	buf.WriteString("// @Param before query string false \"Opaque cursor for the previous page\"\n")
	buf.WriteString("// @Param count query bool false \"Include total count\"\n")
	buf.WriteString("// @Param q query string false \"Simple search/filter expression\"\n")
	buf.WriteString("// @Param filter query string false \"Structured filter expression\"\n")

	for _, field := range fields {
		buf.WriteString("// @Param " + field + " query string false \"Filter by " + field + "\"\n")
	}

	if len(cfg.SelectFields) > 0 {
		buf.WriteString("// @Param fields query []string false \"Select fields\" enums(" + strings.Join(cfg.SelectFields, ",") + ") collectionFormat(multi)\n")
	} else {
		buf.WriteString("// @Param fields query []string false \"Select fields\" collectionFormat(multi)\n")
	}
	if len(cfg.IncludeAliases) > 0 {
		buf.WriteString("// @Param include query []string false \"Include relations\" enums(" + strings.Join(cfg.IncludeAliases, ",") + ") collectionFormat(multi)\n")
	} else {
		buf.WriteString("// @Param include query []string false \"Include relations\" collectionFormat(multi)\n")
	}
	if cfg.ListResponseType != "" {
		buf.WriteString("// @Success 200 {object} " + cfg.ListResponseType + "\n")
	} else {
		buf.WriteString("// @Success 200\n")
	}
	writeFailureDocs(buf, "response.ErrorBody", 400, 500)
	buf.WriteString("// @Router " + cfg.Route + " [get]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeUpdateDoc(buf *bytes.Buffer, cfg EntityConfig) {
	fnName := "Update" + cfg.EntityName + "SwaggerDoc"
	summary := firstNonEmpty(cfg.Overrides.UpdateSummary, "Update a "+strings.ToLower(cfg.EntityName))
	desc := cfg.Overrides.UpdateDesc

	buf.WriteString("// " + fnName + " documents the update endpoint.\n")
	buf.WriteString("// @Summary " + summary + "\n")
	if desc != "" {
		buf.WriteString("// @Description " + desc + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	buf.WriteString("// @Accept json\n")
	buf.WriteString("// @Produce json\n")
	buf.WriteString("// @Param " + cfg.IDParam + " path string true \"" + cfg.EntityName + " ID\"\n")
	if cfg.UpdateType != "" {
		buf.WriteString("// @Param payload body " + cfg.UpdateType + " true \"" + cfg.EntityName + " payload\"\n")
	}
	if cfg.ItemResponseType != "" {
		buf.WriteString("// @Success 200 {object} " + cfg.ItemResponseType + "\n")
	} else {
		buf.WriteString("// @Success 200\n")
	}
	writeFailureDocs(buf, "response.ErrorBody", 400, 404, 500)
	buf.WriteString("// @Router " + cfg.Route + "/{" + cfg.IDParam + "} [put]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeDeleteDoc(buf *bytes.Buffer, cfg EntityConfig) {
	fnName := "Delete" + cfg.EntityName + "SwaggerDoc"
	summary := firstNonEmpty(cfg.Overrides.DeleteSummary, "Delete a "+strings.ToLower(cfg.EntityName))
	desc := cfg.Overrides.DeleteDesc

	buf.WriteString("// " + fnName + " documents the delete endpoint.\n")
	buf.WriteString("// @Summary " + summary + "\n")
	if desc != "" {
		buf.WriteString("// @Description " + desc + "\n")
	}
	buf.WriteString("// @Tags " + cfg.Tag + "\n")
	buf.WriteString("// @Param " + cfg.IDParam + " path string true \"" + cfg.EntityName + " ID\"\n")
	buf.WriteString("// @Success 204\n")
	writeFailureDocs(buf, "response.ErrorBody", 400, 404, 500)
	buf.WriteString("// @Router " + cfg.Route + "/{" + cfg.IDParam + "} [delete]\n")
	buf.WriteString("func " + fnName + "() {}\n\n")
}

func writeFailureDocs(buf *bytes.Buffer, errorType string, statuses ...int) {
	if errorType == "" {
		errorType = "response.ErrorBody"
	}
	for _, status := range statuses {
		buf.WriteString("// @Failure " + fmt.Sprint(status) + " {object} " + errorType + "\n")
	}
}

func routeFailureStatuses(method string, successCode int) []int {
	if successCode == 204 {
		return []int{400, 404, 500}
	}
	switch strings.ToUpper(method) {
	case "GET":
		return []int{400, 404, 500}
	case "POST":
		return []int{400, 500}
	case "PUT", "PATCH", "DELETE":
		return []int{400, 404, 500}
	default:
		return []int{400, 500}
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func writeSwaggerParamsHeader(buf *bytes.Buffer, packageName string) {
	buf.WriteString("// Code generated by monkgen. DO NOT EDIT.\n")
	buf.WriteString("// Generator: monkgen base.v1\n")
	buf.WriteString("package " + packageName + "\n\n")
}
