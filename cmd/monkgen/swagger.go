package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/irovee/starter-base/generated"
	"gopkg.in/yaml.v3"
)

func runSwaggerParams(args []string) error {
	fs := flag.NewFlagSet("swaggerparams", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	outDir := fs.String("out-dir", "internal/api/httpapi/handlers", "output directory")
	routesPkg := fs.String("routes-pkg", "", "override routes package import path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	absModuleDir, err := filepath.Abs(*moduleDir)
	if err != nil {
		return err
	}
	operationsMigrations, err := filepath.Glob(filepath.Join(absModuleDir, "migrations", "*_moduleops_background_operations.up.sql"))
	if err != nil {
		return err
	}
	hasModuleRoutes := *routesPkg != ""
	if !hasModuleRoutes {
		hasModuleRoutes, err = hasSwaggerRoutes(absModuleDir)
		if err != nil {
			return err
		}
	}
	if !hasModuleRoutes && len(operationsMigrations) == 0 {
		fmt.Fprintln(os.Stderr, "monkgen: swaggerparams skipped (no SwaggerRoutes found)")
		return nil
	}
	modPath, err := readModulePath(absModuleDir)
	if err != nil {
		return err
	}
	if *routesPkg == "" {
		*routesPkg = modPath + "/internal/api/httpapi"
	}
	tmpDir, err := os.MkdirTemp(absModuleDir, ".monkgen-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	mainPath := filepath.Join(tmpDir, "swaggerparams_main.go")
	source := fmt.Sprintf(`package main

import (
	"flag"

	"github.com/irovee/starter-base/swaggerparams"
	routepkg "%s"
)

func main() {
	outDir := flag.String("out-dir", %q, "output directory")
	flag.Parse()

	if err := swaggerparams.GenerateRoutes(routepkg.SwaggerRoutes(*outDir)); err != nil {
		panic(err)
	}
}
`, *routesPkg, *outDir)
	if !hasModuleRoutes {
		source = strings.Replace(source, fmt.Sprintf("routepkg %q", *routesPkg), "", 1)
		source = strings.Replace(source, "routepkg.SwaggerRoutes(*outDir)", "[]swaggerparams.RouteConfig{}", 1)
	}
	if len(operationsMigrations) > 0 {
		moduleName, err := logicalAgentModuleName(absModuleDir)
		if err != nil {
			return err
		}
		source = strings.Replace(source, "import (", "import (\noperationshttp \"github.com/irovee/starter-base/moduleops/httpapi\"", 1)
		baseRoutes := "routepkg.SwaggerRoutes(*outDir)"
		if !hasModuleRoutes {
			baseRoutes = "[]swaggerparams.RouteConfig{}"
		}
		source = strings.Replace(source, baseRoutes, fmt.Sprintf("operationshttp.AppendOperationsSwaggerRoutes(%s, %q, *outDir)", baseRoutes, moduleName), 1)
	}
	if err := os.WriteFile(mainPath, []byte(source), 0o644); err != nil {
		return err
	}
	relTmpDir, err := filepath.Rel(absModuleDir, tmpDir)
	if err != nil {
		return err
	}
	cmd := exec.Command("go", "run", "./"+filepath.ToSlash(relTmpDir), "-out-dir", *outDir)
	cmd.Dir = absModuleDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	return generated.WriteManifest(absModuleDir)
}

func runSwag(args []string) error {
	fs := flag.NewFlagSet("swag", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	outputDir := fs.String("output-dir", "docs", "output directory")
	tags := fs.String("tags", "", "comma-separated Swagger tags to include")
	instanceName := fs.String("instance-name", "", "unique Swagger document instance name")
	title := fs.String("title", "", "Swagger document title")
	logicalModule := fs.String("logical-module", "", "logical module identity")
	deploymentPack := fs.String("deployment-pack", "", "deployment pack identity")
	audience := fs.String("audience", "", "API audience")
	permissionNamespace := fs.String("permission-namespace", "", "permission namespace")
	if err := fs.Parse(args); err != nil {
		return err
	}
	absModuleDir, err := filepath.Abs(*moduleDir)
	if err != nil {
		return err
	}
	relDocs := *outputDir
	useExclude := *moduleDir == "."
	cmdArgs := []string{
		"swag", "init",
		"-g", "server/main.go",
		"-o", relDocs,
	}
	if *moduleDir == "." {
		cmdArgs = append(cmdArgs, "--parseInternal", "--parseDependency", "-d", "./cmd,./internal")
	} else {
		cmdArgs = append(cmdArgs, "--parseDependency", "-d", "./cmd,./internal/api/httpapi")
	}
	if useExclude {
		cmdArgs = append(cmdArgs, "--exclude", "modules")
	}
	if strings.TrimSpace(*tags) != "" {
		cmdArgs = append(cmdArgs, "--tags", strings.TrimSpace(*tags))
	}
	effectiveInstanceName := strings.TrimSpace(*instanceName)
	if effectiveInstanceName == "" && *moduleDir != "." {
		effectiveInstanceName, err = swaggerInstanceName(absModuleDir)
		if err != nil {
			return err
		}
	}
	if effectiveInstanceName != "" {
		if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(effectiveInstanceName) {
			return fmt.Errorf("instance-name must contain only letters, digits, or underscores")
		}
		cmdArgs = append(cmdArgs, "--instanceName", effectiveInstanceName)
	}
	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Dir = absModuleDir
	cmd.Env = os.Environ()
	if os.Getenv("GOCACHE") == "" {
		cacheDir := "/tmp/gocache"
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, "GOCACHE="+cacheDir)
	}
	if *moduleDir != "." {
		cmd.Env = append(cmd.Env, "GOWORK=off")
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if err := normalizeNamedSwaggerArtifacts(absModuleDir, relDocs, effectiveInstanceName); err != nil {
		return err
	}
	if err := simplifySwaggerDefinitions(absModuleDir, relDocs); err != nil {
		return err
	}
	if err := ensureSwaggerBearerSecurity(absModuleDir, relDocs); err != nil {
		return err
	}
	return applySwaggerIdentity(absModuleDir, relDocs, swaggerIdentity{
		Title:               strings.TrimSpace(*title),
		LogicalModule:       strings.TrimSpace(*logicalModule),
		DeploymentPack:      strings.TrimSpace(*deploymentPack),
		Audience:            strings.TrimSpace(*audience),
		PermissionNamespace: strings.TrimSpace(*permissionNamespace),
	})
}

func ensureSwaggerBearerSecurity(moduleDir, docsDir string) error {
	jsonPath := filepath.Join(moduleDir, docsDir, "swagger.json")
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse Swagger JSON security: %w", err)
	}
	if !swaggerUsesSecurity(doc, "BearerAuth") {
		return nil
	}
	setSwaggerBearerSecurityDefinition(doc)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(jsonPath, append(out, '\n'), 0o644); err != nil {
		return err
	}

	yamlPath := filepath.Join(moduleDir, docsDir, "swagger.yaml")
	yamlData, err := os.ReadFile(yamlPath)
	if err != nil {
		return err
	}
	var yamlDoc map[string]any
	if err := yaml.Unmarshal(yamlData, &yamlDoc); err != nil {
		return fmt.Errorf("parse Swagger YAML security: %w", err)
	}
	setSwaggerBearerSecurityDefinition(yamlDoc)
	yamlOut, err := yaml.Marshal(yamlDoc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(yamlPath, yamlOut, 0o644); err != nil {
		return err
	}

	docsPath := filepath.Join(moduleDir, docsDir, "docs.go")
	docsData, err := os.ReadFile(docsPath)
	if err != nil {
		return err
	}
	docsSource := string(docsData)
	if !docsSourceHasBearerSecurityDefinition(docsSource) {
		const marker = `    "swagger": "2.0",`
		const definition = `    "securityDefinitions": {
        "BearerAuth": {
            "type": "apiKey",
            "name": "Authorization",
            "in": "header",
            "description": "Enter: Bearer <access token>"
        }
    },`
		if !strings.Contains(docsSource, marker) {
			return fmt.Errorf("generated docs.go is missing Swagger version marker")
		}
		docsSource = strings.Replace(docsSource, marker, marker+"\n"+definition, 1)
	}
	return os.WriteFile(docsPath, []byte(docsSource), 0o644)
}

func docsSourceHasBearerSecurityDefinition(source string) bool {
	definitionStart := strings.Index(source, `"securityDefinitions"`)
	if definitionStart < 0 {
		return false
	}
	pathsStart := strings.Index(source[definitionStart:], `"paths"`)
	definitionBlock := source[definitionStart:]
	if pathsStart >= 0 {
		definitionBlock = definitionBlock[:pathsStart]
	}
	return strings.Contains(definitionBlock, `"BearerAuth"`)
}

func swaggerUsesSecurity(doc map[string]any, name string) bool {
	paths, _ := doc["paths"].(map[string]any)
	for _, rawPath := range paths {
		path, _ := rawPath.(map[string]any)
		for method, rawOperation := range path {
			if !swaggerHTTPMethod(method) {
				continue
			}
			operation, _ := rawOperation.(map[string]any)
			security, _ := operation["security"].([]any)
			for _, rawRequirement := range security {
				requirement, _ := rawRequirement.(map[string]any)
				if _, ok := requirement[name]; ok {
					return true
				}
			}
		}
	}
	return false
}

func swaggerHTTPMethod(method string) bool {
	switch strings.ToLower(method) {
	case "get", "post", "put", "patch", "delete", "head", "options":
		return true
	default:
		return false
	}
}

func setSwaggerBearerSecurityDefinition(doc map[string]any) {
	definitions, _ := doc["securityDefinitions"].(map[string]any)
	if definitions == nil {
		definitions = map[string]any{}
		doc["securityDefinitions"] = definitions
	}
	definitions["BearerAuth"] = map[string]any{
		"type":        "apiKey",
		"name":        "Authorization",
		"in":          "header",
		"description": "Enter: Bearer <access token>",
	}
}

func swaggerInstanceName(moduleDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("read module path for Swagger instance: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "module" {
			continue
		}
		name := filepath.Base(fields[1])
		name = regexp.MustCompile(`[^A-Za-z0-9_]`).ReplaceAllString(name, "_")
		if name == "" {
			break
		}
		return name, nil
	}
	return "", fmt.Errorf("module path is missing from %s", filepath.Join(moduleDir, "go.mod"))
}

func normalizeNamedSwaggerArtifacts(moduleDir, docsDir, instanceName string) error {
	if instanceName == "" {
		return nil
	}
	for source, target := range map[string]string{
		instanceName + "_docs.go":      "docs.go",
		instanceName + "_swagger.json": "swagger.json",
		instanceName + "_swagger.yaml": "swagger.yaml",
	} {
		sourcePath := filepath.Join(moduleDir, docsDir, source)
		targetPath := filepath.Join(moduleDir, docsDir, target)
		if err := os.Rename(sourcePath, targetPath); err != nil {
			return fmt.Errorf("normalize named swagger artifact %s: %w", source, err)
		}
	}
	docsPath := filepath.Join(moduleDir, docsDir, "docs.go")
	docsData, err := os.ReadFile(docsPath)
	if err != nil {
		return err
	}
	docsSource := strings.ReplaceAll(string(docsData), "SwaggerInfo"+instanceName, "SwaggerInfo")
	docsSource = strings.ReplaceAll(docsSource, "docTemplate"+instanceName, "docTemplate")
	docsSource = strings.Replace(docsSource,
		"swag.Register(SwaggerInfo.InstanceName(), SwaggerInfo)\n}",
		"swag.Register(SwaggerInfo.InstanceName(), SwaggerInfo)\n\tif SwaggerInfo.InstanceName() != \"swagger\" && swag.GetSwagger(\"swagger\") == nil {\n\t\tswag.Register(\"swagger\", SwaggerInfo)\n\t}\n}",
		1,
	)
	if err := os.WriteFile(docsPath, []byte(docsSource), 0o644); err != nil {
		return err
	}
	return nil
}

type swaggerIdentity struct {
	Title               string
	LogicalModule       string
	DeploymentPack      string
	Audience            string
	PermissionNamespace string
}

func applySwaggerIdentity(moduleDir, docsDir string, identity swaggerIdentity) error {
	if identity == (swaggerIdentity{}) {
		return nil
	}
	fields := map[string]string{
		"x-logical-module":       identity.LogicalModule,
		"x-deployment-pack":      identity.DeploymentPack,
		"x-audience":             identity.Audience,
		"x-permission-namespace": identity.PermissionNamespace,
	}

	jsonPath := filepath.Join(moduleDir, docsDir, "swagger.json")
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	info, _ := doc["info"].(map[string]any)
	if info == nil {
		info = map[string]any{}
		doc["info"] = info
	}
	if identity.Title != "" {
		info["title"] = identity.Title
	}
	for key, value := range fields {
		if value != "" {
			doc[key] = value
		}
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(jsonPath, append(out, '\n'), 0o644); err != nil {
		return err
	}

	yamlPath := filepath.Join(moduleDir, docsDir, "swagger.yaml")
	yamlData, err := os.ReadFile(yamlPath)
	if err != nil {
		return err
	}
	var yamlDoc map[string]any
	if err := yaml.Unmarshal(yamlData, &yamlDoc); err != nil {
		return err
	}
	yamlInfo, _ := yamlDoc["info"].(map[string]any)
	if yamlInfo == nil {
		yamlInfo = map[string]any{}
		yamlDoc["info"] = yamlInfo
	}
	if identity.Title != "" {
		yamlInfo["title"] = identity.Title
	}
	for key, value := range fields {
		if value != "" {
			yamlDoc[key] = value
		}
	}
	yamlOut, err := yaml.Marshal(yamlDoc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(yamlPath, yamlOut, 0o644); err != nil {
		return err
	}

	docsPath := filepath.Join(moduleDir, docsDir, "docs.go")
	docsData, err := os.ReadFile(docsPath)
	if err != nil {
		return err
	}
	docsSource := string(docsData)
	if identity.Title != "" {
		docsSource = strings.Replace(docsSource, `Title:            "",`, fmt.Sprintf("Title:            %q,", identity.Title), 1)
	}
	var extensionLines []string
	for _, key := range []string{"x-logical-module", "x-deployment-pack", "x-audience", "x-permission-namespace"} {
		if value := fields[key]; value != "" {
			encoded, _ := json.Marshal(value)
			extensionLines = append(extensionLines, fmt.Sprintf("    %q: %s,", key, encoded))
		}
	}
	if len(extensionLines) > 0 {
		docsSource = strings.Replace(docsSource, `    "swagger": "2.0",`, `    "swagger": "2.0",`+"\n"+strings.Join(extensionLines, "\n"), 1)
	}
	return os.WriteFile(docsPath, []byte(docsSource), 0o644)
}

func simplifySwaggerDefinitions(moduleDir, docsDir string) error {
	path := filepath.Join(moduleDir, docsDir, "swagger.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	defsRaw, ok := doc["definitions"]
	if !ok {
		return nil
	}
	defs, ok := defsRaw.(map[string]any)
	if !ok {
		return nil
	}

	candidateNew := make(map[string]string, len(defs))
	conflicts := make(map[string]struct{})
	for old := range defs {
		newName := old
		if idx := strings.LastIndex(old, "."); idx >= 0 && idx+1 < len(old) {
			newName = old[idx+1:]
		}
		if prev, exists := candidateNew[newName]; exists && prev != old {
			conflicts[newName] = struct{}{}
		}
		candidateNew[newName] = old
	}

	renames := make(map[string]string, len(defs))
	for newName, old := range candidateNew {
		if _, conflict := conflicts[newName]; conflict {
			continue
		}
		if newName != old {
			renames[old] = newName
		}
	}
	if len(renames) == 0 {
		return nil
	}

	newDefs := make(map[string]any, len(defs))
	for old, val := range defs {
		if newName, ok := renames[old]; ok {
			newDefs[newName] = val
			continue
		}
		newDefs[old] = val
	}
	doc["definitions"] = newDefs
	rewriteRefs(doc, renames)

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return os.WriteFile(path, out, 0o644)
}

func rewriteRefs(v any, renames map[string]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if k == "$ref" {
				if s, ok := child.(string); ok {
					const prefix = "#/definitions/"
					if strings.HasPrefix(s, prefix) {
						name := strings.TrimPrefix(s, prefix)
						if newName, ok := renames[name]; ok {
							t[k] = prefix + newName
							continue
						}
					}
				}
			}
			rewriteRefs(child, renames)
		}
	case []any:
		for _, item := range t {
			rewriteRefs(item, renames)
		}
	}
}
