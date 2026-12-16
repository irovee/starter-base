package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplySwaggerIdentityUpdatesGeneratedArtifacts(t *testing.T) {
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(docsDir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("swagger.json", `{"swagger":"2.0","info":{"title":""},"paths":{}}`)
	write("swagger.yaml", "swagger: \"2.0\"\ninfo:\n  title: \"\"\npaths: {}\n")
	write("docs.go", "const docTemplate = `\n    \"swagger\": \"2.0\",\n`\nTitle:            \"\",\n")

	identity := swaggerIdentity{Title: "Workflow API", LogicalModule: "workflow", DeploymentPack: "platform-services", Audience: "workflow-api", PermissionNamespace: "workflow"}
	if err := applySwaggerIdentity(dir, "docs", identity); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(docsDir, "swagger.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document["x-logical-module"] != "workflow" || document["x-deployment-pack"] != "platform-services" || document["x-audience"] != "workflow-api" || document["x-permission-namespace"] != "workflow" {
		t.Fatalf("identity fields = %#v", document)
	}

	docsGo, err := os.ReadFile(filepath.Join(docsDir, "docs.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(docsGo), `Title:            "Workflow API",`) || !strings.Contains(string(docsGo), `"x-logical-module": "workflow"`) {
		t.Fatalf("generated docs identity not updated:\n%s", docsGo)
	}
}

func TestSwaggerInstanceNameUsesModulePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/yourorg/erp-services\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	name, err := swaggerInstanceName(dir)
	if err != nil {
		t.Fatal(err)
	}
	if name != "erp_services" {
		t.Fatalf("instance name = %q, want erp_services", name)
	}
}

func TestEnsureSwaggerBearerSecurityUpdatesGeneratedArtifacts(t *testing.T) {
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"swagger.json": `{"swagger":"2.0","paths":{"/v1/items":{"get":{"security":[{"BearerAuth":[]}]}}}}`,
		"swagger.yaml": "swagger: \"2.0\"\npaths:\n  /v1/items:\n    get:\n      security:\n        - BearerAuth: []\n",
		"docs.go":      "const docTemplate = `\n    \"swagger\": \"2.0\",\n    \"paths\": {\"/v1/items\": {\"get\": {\"security\": [{\"BearerAuth\": []}]}}}\n`\n",
	} {
		if err := os.WriteFile(filepath.Join(docsDir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := ensureSwaggerBearerSecurity(dir, "docs"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(docsDir, "swagger.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	definitions, _ := document["securityDefinitions"].(map[string]any)
	bearer, _ := definitions["BearerAuth"].(map[string]any)
	if bearer["type"] != "apiKey" || bearer["name"] != "Authorization" || bearer["in"] != "header" {
		t.Fatalf("BearerAuth definition = %#v", bearer)
	}
	for _, name := range []string{"swagger.yaml", "docs.go"} {
		artifact, err := os.ReadFile(filepath.Join(docsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(artifact), "BearerAuth") {
			t.Fatalf("%s does not contain BearerAuth:\n%s", name, artifact)
		}
	}
	docsGo, err := os.ReadFile(filepath.Join(docsDir, "docs.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(docsGo), `"securityDefinitions": {`) {
		t.Fatalf("docs.go is missing the BearerAuth security definition:\n%s", docsGo)
	}
}

func TestEnsureSwaggerBearerSecurityLeavesPublicDocumentUnchanged(t *testing.T) {
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	jsonSource := `{"swagger":"2.0","paths":{"/healthz":{"get":{}}}}`
	for name, contents := range map[string]string{
		"swagger.json": jsonSource,
		"swagger.yaml": "swagger: \"2.0\"\npaths: {}\n",
		"docs.go":      "const docTemplate = `\n    \"swagger\": \"2.0\",\n`\n",
	} {
		if err := os.WriteFile(filepath.Join(docsDir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := ensureSwaggerBearerSecurity(dir, "docs"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(docsDir, "swagger.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != jsonSource {
		t.Fatalf("public Swagger JSON changed: %s", data)
	}
}

func TestNormalizeNamedSwaggerArtifactsKeepsStandaloneAlias(t *testing.T) {
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"sample_docs.go": `package docs
import "github.com/swaggo/swag"
var SwaggerInfosample = &swag.Spec{InfoInstanceName: "sample"}
const docTemplatesample = "{}"
func init() {
	swag.Register(SwaggerInfosample.InstanceName(), SwaggerInfosample)
}
`,
		"sample_swagger.json": `{}`,
		"sample_swagger.yaml": `{}`,
	} {
		if err := os.WriteFile(filepath.Join(docsDir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := normalizeNamedSwaggerArtifacts(dir, "docs", "sample"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(docsDir, "docs.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `InfoInstanceName: "sample"`) {
		t.Fatalf("named instance was not retained:\n%s", text)
	}
	if !strings.Contains(text, `swag.GetSwagger("swagger") == nil`) {
		t.Fatalf("standalone default alias was not generated:\n%s", text)
	}
}
