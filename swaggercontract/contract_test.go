package swaggercontract

import (
	"testing"

	"github.com/irovee/starter-base/basemetadata"
)

func TestValidateDocumentRejectsRemovedSearch(t *testing.T) {
	violations := ValidateDocument("docs/swagger.json", []byte(`{
		"paths": {
			"/v1/comments": {
				"get": {
					"parameters": [
						{"name":"search","in":"query"},
						{"name":"limit","in":"query"},
						{"name":"offset","in":"query"},
						{"name":"fields","in":"query"}
					]
				}
			}
		}
	}`))
	if !hasCode(violations, CodeRemovedSearch) {
		t.Fatalf("expected removed search violation, got %#v", violations)
	}
}

func TestValidateDocumentRejectsMissingListQueryContract(t *testing.T) {
	violations := ValidateDocument("docs/swagger.yaml", []byte(`
paths:
  /v1/comments:
    get:
      parameters:
        - name: limit
          in: query
        - name: offset
          in: query
        - name: fields
          in: query
`))
	if !hasCode(violations, CodeListQueryContract) {
		t.Fatalf("expected list query contract violation, got %#v", violations)
	}
}

func TestValidateDocumentIgnoresCustomNonListRoute(t *testing.T) {
	violations := ValidateDocument("docs/swagger.json", []byte(`{
		"paths": {
			"/v1/health": {
				"get": {
					"parameters": [
						{"name":"verbose","in":"query"}
					]
				}
			}
		}
	}`))
	if len(violations) != 0 {
		t.Fatalf("expected no violations, got %#v", violations)
	}
}

func TestValidateDocumentRequiresBearerSecurityDefinition(t *testing.T) {
	violations := ValidateDocument("docs/swagger.json", []byte(`{
		"paths": {
			"/v1/items": {"get": {"security": [{"BearerAuth": []}]}}
		}
	}`))
	if !hasCode(violations, CodeSecurityDefinition) {
		t.Fatalf("expected BearerAuth security definition violation, got %#v", violations)
	}
}

func TestValidateDocumentAcceptsCanonicalBearerSecurityDefinition(t *testing.T) {
	violations := ValidateDocument("docs/swagger.yaml", []byte(`
securityDefinitions:
  BearerAuth:
    type: apiKey
    name: Authorization
    in: header
paths:
  /v1/items:
    get:
      security:
        - BearerAuth: []
`))
	if len(violations) != 0 {
		t.Fatalf("expected canonical BearerAuth definition to pass, got %#v", violations)
	}
}

func TestValidateDocumentResourcesChecksPathAndFields(t *testing.T) {
	violations := ValidateDocumentResources("docs/swagger.json", []byte(`{
		"paths": {
			"/v1/comments": {
				"get": {
					"parameters": [
						{"name":"fields","in":"query","schema":{"items":{"enum":["id"]}}}
					]
				}
			}
		}
	}`), []basemetadata.ResourceDefinition{
		{
			Name: "comments",
			Fields: map[string]basemetadata.FieldDefinition{
				"id":   {JSONName: "id", Responseable: true},
				"body": {JSONName: "body", Selectable: true},
			},
		},
	})
	if !hasCode(violations, CodeFieldMissing) {
		t.Fatalf("expected missing field violation, got %#v", violations)
	}
}

func TestValidateDocumentResourcesUsesTableNameRESTPath(t *testing.T) {
	violations := ValidateDocumentResources("docs/swagger.json", []byte(`{
		"paths": {
			"/v1/property-shares": {
				"get": {
					"parameters": [
						{"name":"fields","in":"query","schema":{"items":{"enum":["id"]}}}
					]
				}
			}
		}
	}`), []basemetadata.ResourceDefinition{
		{
			Name:      "PropertyShare",
			TableName: "property_shares",
			Fields: map[string]basemetadata.FieldDefinition{
				"id": {JSONName: "id", Responseable: true},
			},
		},
	})
	if len(violations) != 0 {
		t.Fatalf("expected table-name REST path to pass, got %#v", violations)
	}
}

func hasCode(violations []Violation, code string) bool {
	for _, violation := range violations {
		if violation.Code == code {
			return true
		}
	}
	return false
}
