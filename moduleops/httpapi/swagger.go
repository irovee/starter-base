package httpapi

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
)

// OperationsSwaggerRoutes projects the same typed metadata mounted by Base.
// Saga routes require a registered saga worker in the logical module runtime.
func OperationsSwaggerRoutes(module, outDir string) []swaggerparams.RouteConfig {
	jobs := OperationsRoutes(module)
	for i := range jobs {
		jobs[i].Path = "/v1" + jobs[i].Path
		jobs[i].Doc = operationRouteDoc(jobs[i].Path, jobs[i].Method, jobs[i].Doc)
		if jobs[i].Method == http.MethodPost {
			jobs[i].Doc.Params = append(jobs[i].Doc.Params, swaggerparams.RouteParam{Name: "request", In: "body", Type: "httpapi.OperationsCommandRequest", Required: true, Description: "Revision-checked operator command"})
		}
	}
	result := httpx.SwaggerRoutes(jobs, outDir, httpx.RouteSwaggerConfig{PackageName: "handlers", OutputFile: "routes.swagger.gen.go"})
	sagas := SagaRoutes(module)
	for i := range sagas {
		sagas[i].Path = "/v1" + sagas[i].Path
		sagas[i].Doc = operationRouteDoc(sagas[i].Path, sagas[i].Method, sagas[i].Doc)
		sagas[i].Doc.Description = "Available when this logical module registers a Base saga worker. Tenant authority comes from the authenticated token."
		if sagas[i].Method == http.MethodPost {
			request := "httpapi.SagaRetryRequest"
			if strings.HasSuffix(sagas[i].Path, "/cancel") {
				request = "httpapi.SagaCancelRequest"
			}
			sagas[i].Doc.Params = append(sagas[i].Doc.Params, swaggerparams.RouteParam{Name: "request", In: "body", Type: request, Required: true, Description: "Revision-checked saga command"})
		}
	}
	return append(result, httpx.SwaggerRoutes(sagas, outDir, httpx.RouteSwaggerConfig{PackageName: "handlers", OutputFile: "routes.swagger.gen.go"})...)
}
func operationRouteDoc(path, method string, doc swaggerparams.RouteDoc) swaggerparams.RouteDoc {
	if strings.Contains(path, ":id") {
		doc.Params = append(doc.Params, swaggerparams.RouteParam{Name: "id", In: "path", Type: "string", Required: true, Description: "Record UUID"})
	}
	if method == http.MethodPost {
		doc.Consumes = []string{"application/json"}
		return doc
	}
	if strings.HasSuffix(path, "/jobs") || strings.HasSuffix(path, "/attempts") || strings.HasSuffix(path, "/sagas") {
		doc.Params = append(doc.Params, swaggerparams.RouteParam{Name: "cursor", In: "query", Type: "string", Description: "Last UUID from the previous page"}, swaggerparams.RouteParam{Name: "limit", In: "query", Type: "int", Description: "Page size, 1 to 100"}, swaggerparams.RouteParam{Name: "status", In: "query", Type: "string", Description: "Exact persisted status"})
	}
	if strings.HasSuffix(path, "/jobs") {
		doc.Params = append(doc.Params, swaggerparams.RouteParam{Name: "job_key", In: "query", Type: "string", Description: "Registered job key"})
	}
	if strings.HasSuffix(path, "/sagas") {
		doc.Params = append(doc.Params, swaggerparams.RouteParam{Name: "definition", In: "query", Type: "string", Description: "Registered saga definition name"})
	}
	if strings.HasSuffix(path, "/sagas/:id") {
		doc.Params = append(doc.Params, swaggerparams.RouteParam{Name: "after", In: "query", Type: "int", Description: "History sequence boundary"}, swaggerparams.RouteParam{Name: "limit", In: "query", Type: "int", Description: "History page size, 1 to 100"})
	}
	return doc
}

type OperationsCommandRequest = moduleops.OperationCommand

// AppendOperationsSwaggerRoutes shares a module's existing output group, so
// Swagger type aliases are emitted once even when modules choose custom paths.
func AppendOperationsSwaggerRoutes(existing []swaggerparams.RouteConfig, module, outDir string) []swaggerparams.RouteConfig {
	operations := OperationsSwaggerRoutes(module, outDir)
	if len(existing) > 0 {
		target := existing[0]
		for _, route := range existing {
			if route.PackageName == "handlers" {
				target = route
				break
			}
		}
		for i := range operations {
			operations[i].OutputPath = target.OutputPath
			operations[i].PackageName = target.PackageName
		}
	}
	if len(existing) == 0 {
		for i := range operations {
			operations[i].PackageName = "operationsdocs"
			operations[i].OutputPath = filepath.Join(outDir, "operationsdocs", "routes.swagger.gen.go")
		}
	}
	return append(existing, operations...)
}
