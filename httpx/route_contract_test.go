package httpx

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/swaggerparams"
)

func TestValidateRoutesAcceptsHealthAndCustomRoutes(t *testing.T) {
	routes := []RouteDef[struct{}]{
		HealthRoute[struct{}](),
		{
			Name:    "ItemList",
			Method:  "GET",
			Path:    "/v1/items",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc: swaggerparams.RouteDoc{
				Tag:          "items",
				Summary:      "List items",
				ResponseType: "ItemListResponse",
				Params: []swaggerparams.RouteParam{
					{Name: "q", In: "query", Type: "string"},
				},
			},
		},
	}

	if err := ValidateRoutes(routes); err != nil {
		t.Fatalf("validate routes: %v", err)
	}
}

func TestValidateRoutesRejectsDuplicateRoute(t *testing.T) {
	routes := []RouteDef[struct{}]{
		{
			Name:    "ItemList",
			Method:  "GET",
			Path:    "/v1/items",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc:     routeContractDoc(),
		},
		{
			Name:    "ItemListAgain",
			Method:  "GET",
			Path:    "/v1/items",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc:     routeContractDoc(),
		},
	}

	err := ValidateRoutes(routes)
	if err == nil || !strings.Contains(err.Error(), "duplicate route metadata") {
		t.Fatalf("expected duplicate route failure, got %v", err)
	}
}

func TestValidateRoutesRejectsInvalidWildcardSegment(t *testing.T) {
	routes := []RouteDef[struct{}]{
		{
			Name:    "InvalidActionRoute",
			Method:  "POST",
			Path:    "/v1/items/:id:archive",
			Handler: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Doc:     routeContractDoc(),
		},
	}

	err := ValidateRoutes(routes)
	if err == nil || !strings.Contains(err.Error(), "multiple wildcard markers") {
		t.Fatalf("expected invalid wildcard route failure, got %v", err)
	}
}

func TestValidateSwaggerRouteConfigsRejectsSearchParameter(t *testing.T) {
	routes := []swaggerparams.RouteConfig{{
		Name:        "ItemList",
		Method:      "GET",
		Path:        "/v1/items",
		PackageName: "handlers",
		OutputPath:  "routes.swagger.gen.go",
		Doc: swaggerparams.RouteDoc{
			Tag:          "items",
			Summary:      "List items",
			ResponseType: "ItemListResponse",
			Params: []swaggerparams.RouteParam{
				{Name: "search", In: "query", Type: "string"},
			},
		},
	}}

	err := ValidateSwaggerRouteConfigs(routes)
	if err == nil || !strings.Contains(err.Error(), "search query parameter") {
		t.Fatalf("expected search route parameter failure, got %v", err)
	}
}

func TestSwaggerRoutesDerivesBearerSecurityFromRouteContract(t *testing.T) {
	routes := []RouteDef[struct{}]{
		{
			Name: "Public", Method: "GET", Path: "/public", Doc: routeContractDoc(),
			Security: RouteSecurity{Public: true},
		},
		{
			Name: "Authenticated", Method: "GET", Path: "/me", Doc: routeContractDoc(),
			Security: RouteSecurity{Authenticated: true},
		},
		{
			Name: "Protected", Method: "GET", Path: "/items", Doc: swaggerparams.RouteDoc{
				Tag: "items", Summary: "List items", ResponseType: "ItemListResponse", Security: []string{"ClientCredentials"},
			}, Security: RouteSecurity{Permission: Permission("items.item.read")},
		},
	}

	configs := SwaggerRoutes(routes, "handlers", RouteSwaggerConfig{PackageName: "handlers", OutputFile: "routes.swagger.gen.go"})
	if len(configs[0].Doc.Security) != 0 {
		t.Fatalf("public security = %#v", configs[0].Doc.Security)
	}
	if got := strings.Join(configs[1].Doc.Security, ","); got != "BearerAuth" {
		t.Fatalf("authenticated security = %q", got)
	}
	if got := strings.Join(configs[2].Doc.Security, ","); got != "ClientCredentials,BearerAuth" {
		t.Fatalf("protected security = %q", got)
	}
	if len(routes[2].Doc.Security) != 1 {
		t.Fatalf("source route documentation was mutated: %#v", routes[2].Doc.Security)
	}
}

func TestValidateRoutePermissionsAcceptsAuthenticatedOnly(t *testing.T) {
	routes := []RouteDef[struct{}]{{
		Name: "Profile", Method: "GET", Path: "/v1/me", Doc: routeContractDoc(),
		Security: RouteSecurity{Authenticated: true},
	}}
	if err := ValidateRoutePermissions(routes, nil); err != nil {
		t.Fatalf("validate authenticated route: %v", err)
	}
}

func TestValidateRoutePermissionsRejectsConflictingSecurityClasses(t *testing.T) {
	tests := []struct {
		name     string
		security RouteSecurity
		want     string
	}{
		{"public authenticated", RouteSecurity{Public: true, Authenticated: true}, "cannot be public"},
		{"authenticated permission", RouteSecurity{Authenticated: true, Permission: Permission("items.item.read")}, "authenticated-only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := []RouteDef[struct{}]{{Name: "Route", Method: "GET", Path: "/v1/items", Doc: routeContractDoc(), Security: tt.security}}
			err := ValidateRoutePermissions(routes, []PermissionDefinition{{Code: Permission("items.item.read")}})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q failure, got %v", tt.want, err)
			}
		})
	}
}

func routeContractDoc() swaggerparams.RouteDoc {
	return swaggerparams.RouteDoc{
		Tag:          "items",
		Summary:      "List items",
		ResponseType: "ItemListResponse",
	}
}
