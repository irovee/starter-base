// Package swaggercontract validates generated Swagger artifacts against the base
// public list API contract.
package swaggercontract

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	"gopkg.in/yaml.v3"
)

const (
	CodeParseFailed        = "swagger.parse_failed"
	CodeRemovedSearch      = "swagger.removed_search"
	CodeListQueryContract  = "swagger.list_query_contract"
	CodeResourceMissing    = "swagger.resource_missing"
	CodeFieldMissing       = "swagger.field_missing"
	CodeSecurityDefinition = "swagger.security_definition"
)

type Violation struct {
	File    string `json:"file"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func ArtifactPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".swagger.gen.go") {
		return true
	}
	if strings.HasPrefix(rel, "docs/") {
		return strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, ".json") || strings.HasSuffix(rel, ".yaml")
	}
	return strings.Contains(rel, "/docs/") && (strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, ".json") || strings.HasSuffix(rel, ".yaml"))
}

func ValidateArtifact(rel string, data []byte) []Violation {
	text := string(data)
	var violations []Violation
	if ContainsRemovedSearchParam(text) {
		violations = append(violations, violation(rel, CodeRemovedSearch, "Swagger artifacts must not expose the removed search query parameter"))
	}
	if !strings.HasSuffix(rel, ".json") && !strings.HasSuffix(rel, ".yaml") {
		return violations
	}
	violations = append(violations, ValidateDocument(rel, data)...)
	return violations
}

func ContainsRemovedSearchParam(text string) bool {
	return strings.Contains(text, "@Param search query") ||
		strings.Contains(text, `"name": "search"`) ||
		strings.Contains(text, `"name":"search"`) ||
		strings.Contains(text, "name: search")
}

func ValidateDocument(rel string, data []byte) []Violation {
	doc, err := parseDocument(rel, data)
	if err != nil {
		return []Violation{violation(rel, CodeParseFailed, err.Error())}
	}
	paths, ok := mapValue(doc, "paths")
	if !ok {
		return nil
	}
	var violations []Violation
	if documentUsesSecurity(paths, "BearerAuth") && !validBearerSecurityDefinition(doc) {
		violations = append(violations, violation(rel, CodeSecurityDefinition, `BearerAuth must be an apiKey security definition using the Authorization header`))
	}
	for pathName, pathValue := range paths {
		pathItem, ok := pathValue.(map[string]any)
		if !ok {
			continue
		}
		for method, operationValue := range pathItem {
			if !isHTTPMethod(method) {
				continue
			}
			operation, ok := operationValue.(map[string]any)
			if !ok {
				continue
			}
			params := queryParams(operation)
			if _, ok := params["search"]; ok {
				violations = append(violations, violation(rel, CodeRemovedSearch, fmt.Sprintf("%s %s exposes removed search query parameter", strings.ToUpper(method), pathName)))
			}
			if !isGeneratedListOperation(params) {
				continue
			}
			for _, required := range []string{"q", "filter", "fields", "limit", "offset"} {
				if _, ok := params[required]; !ok {
					violations = append(violations, violation(rel, CodeListQueryContract, fmt.Sprintf("%s %s is missing %q query parameter", strings.ToUpper(method), pathName, required)))
				}
			}
		}
	}
	return violations
}

func documentUsesSecurity(paths map[string]any, name string) bool {
	for _, rawPath := range paths {
		path, _ := rawPath.(map[string]any)
		for method, rawOperation := range path {
			if !isHTTPMethod(method) {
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

func validBearerSecurityDefinition(doc map[string]any) bool {
	definitions, ok := mapValue(doc, "securityDefinitions")
	if !ok {
		return false
	}
	bearer, ok := definitions["BearerAuth"].(map[string]any)
	if !ok {
		return false
	}
	return stringValue(bearer["type"]) == "apiKey" &&
		stringValue(bearer["name"]) == "Authorization" &&
		stringValue(bearer["in"]) == "header"
}

func ValidateDocumentResources(rel string, data []byte, resources []basemetadata.ResourceDefinition) []Violation {
	doc, err := parseDocument(rel, data)
	if err != nil {
		return []Violation{violation(rel, CodeParseFailed, err.Error())}
	}
	paths, ok := mapValue(doc, "paths")
	if !ok {
		return nil
	}
	var violations []Violation
	for _, resource := range resources {
		path := resourcePath(resource)
		pathItem, ok := paths[path].(map[string]any)
		if !ok {
			violations = append(violations, violation(rel, CodeResourceMissing, fmt.Sprintf("resource %s list path %s is missing", resource.Name, path)))
			continue
		}
		getOp, ok := pathItem["get"].(map[string]any)
		if !ok {
			violations = append(violations, violation(rel, CodeResourceMissing, fmt.Sprintf("resource %s list GET is missing", resource.Name)))
			continue
		}
		fields := fieldEnum(getOp, "fields")
		if len(fields) == 0 {
			continue
		}
		for _, field := range selectableFieldNames(resource) {
			if _, ok := fields[field]; !ok {
				violations = append(violations, violation(rel, CodeFieldMissing, fmt.Sprintf("resource %s selectable field %q is missing from Swagger fields enum", resource.Name, field)))
			}
		}
	}
	return violations
}

func resourcePath(resource basemetadata.ResourceDefinition) string {
	if table := strings.TrimSpace(resource.TableName); table != "" {
		if strings.HasPrefix(table, "/") {
			return table
		}
		return "/v1/" + strings.ReplaceAll(table, "_", "-")
	}
	name := strings.TrimSpace(resource.Name)
	if strings.HasPrefix(name, "/") {
		return name
	}
	return "/v1/" + name
}

func selectableFieldNames(resource basemetadata.ResourceDefinition) []string {
	out := make([]string, 0, len(resource.Fields))
	for name, field := range resource.Fields {
		jsonName := strings.TrimSpace(field.JSONName)
		if jsonName == "" {
			jsonName = strings.TrimSpace(name)
		}
		if jsonName == "" || field.Sensitive {
			continue
		}
		if field.Selectable || field.Responseable {
			out = append(out, jsonName)
		}
	}
	return out
}

func fieldEnum(operation map[string]any, paramName string) map[string]struct{} {
	rawParams, ok := operation["parameters"].([]any)
	if !ok {
		return nil
	}
	for _, rawParam := range rawParams {
		param, ok := rawParam.(map[string]any)
		if !ok || stringValue(param["name"]) != paramName {
			continue
		}
		schema, _ := param["schema"].(map[string]any)
		if items, ok := schema["items"].(map[string]any); ok {
			return enumSet(items["enum"])
		}
		return enumSet(param["enum"])
	}
	return nil
}

func enumSet(raw any) map[string]struct{} {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make(map[string]struct{}, len(items))
	for _, item := range items {
		if value := stringValue(item); value != "" {
			out[value] = struct{}{}
		}
	}
	return out
}

func parseDocument(rel string, data []byte) (map[string]any, error) {
	var doc map[string]any
	if strings.HasSuffix(rel, ".json") {
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		return doc, nil
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func mapValue(in map[string]any, key string) (map[string]any, bool) {
	raw, ok := in[key]
	if !ok {
		return nil, false
	}
	out, ok := raw.(map[string]any)
	return out, ok
}

func queryParams(operation map[string]any) map[string]struct{} {
	params := map[string]struct{}{}
	rawParams, ok := operation["parameters"].([]any)
	if !ok {
		return params
	}
	for _, rawParam := range rawParams {
		param, ok := rawParam.(map[string]any)
		if !ok {
			continue
		}
		if stringValue(param["in"]) != "query" {
			continue
		}
		name := strings.TrimSpace(stringValue(param["name"]))
		if name != "" {
			params[name] = struct{}{}
		}
	}
	return params
}

func isGeneratedListOperation(params map[string]struct{}) bool {
	_, hasLimit := params["limit"]
	_, hasOffset := params["offset"]
	_, hasFields := params["fields"]
	_, hasInclude := params["include"]
	return hasLimit && hasOffset && (hasFields || hasInclude)
}

func isHTTPMethod(method string) bool {
	switch strings.ToLower(method) {
	case "get", "post", "put", "patch", "delete", "head", "options":
		return true
	default:
		return false
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func violation(file string, code string, message string) Violation {
	return Violation{File: filepath.ToSlash(file), Code: code, Message: message}
}
