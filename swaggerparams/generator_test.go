package swaggerparams

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteListDocDoesNotEmitSearchQueryParameter(t *testing.T) {
	var buf bytes.Buffer
	writeListDoc(&buf, EntityConfig{
		EntityName:     "Document",
		Route:          "/v1/documents",
		Tag:            "documents",
		IDParam:        "id",
		FilterFields:   []string{"author_id"},
		SelectFields:   []string{"id", "author_id"},
		IncludeAliases: []string{"author"},
		QueryMaxCost:   250,
	}, []string{"author_id"})

	text := buf.String()
	for _, want := range []string{
		"// @Description Query cost budget: max 250.",
		"// @Param q query string false \"Simple search/filter expression\"",
		"// @Param filter query string false \"Structured filter expression\"",
		"// @Param author_id query string false \"Filter by author_id\"",
		"// @Param fields query []string false \"Select fields\" enums(id,author_id) collectionFormat(multi)",
		"// @Param include query []string false \"Include relations\" enums(author) collectionFormat(multi)",
		"// @Failure 400 {object} response.ErrorBody",
		"// @Failure 500 {object} response.ErrorBody",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in list doc:\n%s", want, text)
		}
	}
	if strings.Contains(text, "@Param search ") {
		t.Fatalf("list doc must not expose removed search query parameter:\n%s", text)
	}
}

func TestWriteRouteDocsIncludesImportsUsedByResolvedStructBodies(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFile(t, dir, "go.mod", "module example.com/testmod\n\ngo 1.23\n")
	writeFixtureFile(t, dir, "internal/api/httpapi/dto/types.go", `package dto

import "time"

type WidgetResponse struct {
	CreatedAt time.Time `+"`json:\"created_at\"`"+`
}
`)
	outputPath := filepath.Join(dir, "internal", "api", "httpapi", "handlers", "routes.swagger.gen.go")
	routes := []RouteConfig{{
		Name: "WidgetGet", Method: "GET", Path: "/v1/widgets/:id", PackageName: "handlers", OutputPath: outputPath,
		Doc: RouteDoc{Tag: "widgets", Summary: "Get widget", ResponseImport: "example.com/testmod/internal/api/httpapi/dto", ResponseType: "dto.WidgetResponse"},
	}}
	if err := writeRouteDocs(outputPath, routes); err != nil {
		t.Fatalf("write route docs: %v", err)
	}
	generated := readFixtureFile(t, outputPath)
	if !strings.Contains(generated, "\"time\"") || !strings.Contains(generated, "type WidgetResponse struct") || !strings.Contains(generated, "CreatedAt time.Time") {
		t.Fatalf("expected generated docs to inline the struct and its imports:\n%s", generated)
	}
	responseImport := strings.Index(generated, `"github.com/irovee/starter-base/response"`)
	timeImport := strings.Index(generated, `"time"`)
	if responseImport < 0 || timeImport < 0 || responseImport > timeImport {
		t.Fatalf("expected generated imports in deterministic lexical order:\n%s", generated)
	}
}

func TestExtractStructBodyCollectsQualifiedImports(t *testing.T) {
	body, imports := extractStructBody(filepath.Join("..", "..", "modules", "document", "internal", "api", "httpapi", "dto"), "OnboardingSourceResponse")
	if !strings.Contains(body, "CompletedAt time.Time") {
		t.Fatalf("expected OnboardingSourceResponse body with time field, got:\n%s", body)
	}
	if _, ok := imports["time"]; !ok {
		t.Fatalf("expected time import, got %#v", imports)
	}
}

func TestWriteRouteDocsSupportsBinaryFileResponse(t *testing.T) {
	dir := t.TempDir()
	outputPath := filepath.Join(dir, "routes.swagger.gen.go")
	routes := []RouteConfig{{
		Name: "AssetGet", Method: "GET", Path: "/v1/assets/:id", PackageName: "handlers", OutputPath: outputPath,
		Doc: RouteDoc{Tag: "assets", Summary: "Get asset", ResponseType: "file", ResponseCode: 200},
	}}
	if err := writeRouteDocs(outputPath, routes); err != nil {
		t.Fatalf("writeRouteDocs: %v", err)
	}
	generated := readFixtureFile(t, outputPath)
	if !strings.Contains(generated, "// @Produce octet-stream") || !strings.Contains(generated, "// @Success 200 {file} file") {
		t.Fatalf("binary response docs were not generated correctly:\n%s", generated)
	}
	if strings.Contains(generated, "var _ = file{}") {
		t.Fatalf("binary response must not emit a Go type reference:\n%s", generated)
	}
}

func TestWriteRouteDocsResolvesVersionedImportPackageAlias(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFile(t, dir, "go.mod", "module example.com/testmod\n\ngo 1.23\n")
	writeFixtureFile(t, dir, "contracts/evidence/v1/contracts.go", `package evidence

import "time"

type FactEvidence struct {
	FactID string `+"`json:\"fact_id\"`"+`
	DecidedAt time.Time `+"`json:\"decided_at\"`"+`
}
`)
	outputPath := filepath.Join(dir, "internal", "api", "httpapi", "handlers", "routes.swagger.gen.go")
	routes := []RouteConfig{{
		Name: "FactEvidenceGet", Method: "GET", Path: "/internal/facts/:id/evidence", PackageName: "handlers", OutputPath: outputPath,
		Doc: RouteDoc{Tag: "evidence", Summary: "Get fact evidence", ResponseImport: "example.com/testmod/contracts/evidence/v1", ResponseType: "evidence.FactEvidence"},
	}}
	if err := writeRouteDocs(outputPath, routes); err != nil {
		t.Fatalf("write route docs: %v", err)
	}
	generated := readFixtureFile(t, outputPath)
	if !strings.Contains(generated, "type FactEvidence struct") || !strings.Contains(generated, "DecidedAt time.Time") {
		t.Fatalf("expected versioned evidence package struct to be inlined:\n%s", generated)
	}
	if strings.Contains(generated, "type FactEvidence evidence.FactEvidence") {
		t.Fatalf("versioned evidence package was left as an unresolved alias:\n%s", generated)
	}
}

func writeFixtureFile(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", relative, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", relative, err)
	}
}

func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestRouteBodyTypeCanHaveIndependentImport(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFile(t, dir, "go.mod", "module example.com/testmod\n\ngo 1.23\n")
	writeFixtureFile(t, dir, "internal/usecase/request.go", "package usecase\ntype CommandRequest struct { Reason string `json:\"reason\"` }\n")
	output := filepath.Join(dir, "internal/api/httpapi/handlers/routes.swagger.gen.go")
	routes := []RouteConfig{{Name: "Command", Method: "POST", Path: "/commands", PackageName: "handlers", OutputPath: output, Doc: RouteDoc{ResponseType: "map[string]string", Params: []RouteParam{{Name: "body", In: "body", Type: "usecase.CommandRequest", TypeImport: "example.com/testmod/internal/usecase", Required: true}}}}}
	if err := GenerateRoutes(routes); err != nil {
		t.Fatal(err)
	}
	generated := readFixtureFile(t, output)
	if !strings.Contains(generated, "type CommandRequest struct") || !strings.Contains(generated, "Reason string") {
		t.Fatalf("body type was not resolved from its own import:\n%s", generated)
	}
}
