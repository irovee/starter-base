package main

import (
	"go/ast"
	"reflect"
	"strconv"
	"strings"
)

func parseKVTag(raw string) map[string]string {
	out := make(map[string]string)
	parts := strings.Split(raw, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		out[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
	}
	return out
}

func splitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func typeFromExpr(expr ast.Expr) (string, string, bool) {
	switch t := expr.(type) {
	case *ast.ArrayType:
		pkg, typ, _ := typeFromExpr(t.Elt)
		return pkg, typ, true
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			return pkg.Name, t.Sel.Name, false
		}
	}
	return "", "", false
}

func parseTag(tagLit *ast.BasicLit) reflect.StructTag {
	if tagLit == nil {
		return ""
	}
	raw := tagLit.Value
	unquoted, err := strconv.Unquote(raw)
	if err != nil {
		return reflect.StructTag(strings.Trim(raw, "`"))
	}
	return reflect.StructTag(unquoted)
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "y":
		return true
	default:
		return false
	}
}

func hasInput(raw string, key string) bool {
	if raw == "" {
		return false
	}
	parts := strings.Split(raw, ",")
	for _, part := range parts {
		if strings.TrimSpace(strings.ToLower(part)) == key {
			return true
		}
	}
	return false
}

func toSnake(input string) string {
	if input == "" {
		return ""
	}
	input = normalizeInitialismsForSnake(input)
	runes := []rune(input)
	var out []rune
	for i, r := range runes {
		if i > 0 && isUpperASCII(r) {
			prev := runes[i-1]
			nextIsLower := i+1 < len(runes) && isLowerASCII(runes[i+1])
			if isLowerASCII(prev) || isDigitASCII(prev) || nextIsLower {
				out = append(out, '_')
			}
		}
		out = append(out, rune(strings.ToLower(string(r))[0]))
	}
	return string(out)
}

func normalizeInitialismsForSnake(input string) string {
	return strings.NewReplacer(
		"UUIDs", "Uuids",
		"URIs", "Uris",
		"URLs", "Urls",
		"IDs", "Ids",
		"OAuth", "Oauth",
		"UUID", "Uuid",
		"CSRF", "Csrf",
		"HMAC", "Hmac",
		"JSON", "Json",
		"PKCE", "Pkce",
		"API", "Api",
		"DSN", "Dsn",
		"JWT", "Jwt",
		"MFA", "Mfa",
		"PEM", "Pem",
		"SSO", "Sso",
		"URI", "Uri",
		"URL", "Url",
		"ID", "Id",
	).Replace(input)
}

func isUpperASCII(r rune) bool {
	return r >= 'A' && r <= 'Z'
}

func isLowerASCII(r rune) bool {
	return r >= 'a' && r <= 'z'
}

func isDigitASCII(r rune) bool {
	return r >= '0' && r <= '9'
}

func toCamel(input string) string {
	parts := strings.Split(input, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		if replacement, ok := commonInitialism(part); ok {
			parts[i] = replacement
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}

func commonInitialism(input string) (string, bool) {
	switch strings.ToLower(input) {
	case "api":
		return "API", true
	case "csrf":
		return "CSRF", true
	case "dsn":
		return "DSN", true
	case "hmac":
		return "HMAC", true
	case "id":
		return "ID", true
	case "ids":
		return "IDs", true
	case "jwt":
		return "JWT", true
	case "json":
		return "JSON", true
	case "mfa":
		return "MFA", true
	case "oauth":
		return "OAuth", true
	case "pem":
		return "PEM", true
	case "pkce":
		return "PKCE", true
	case "sso":
		return "SSO", true
	case "uri":
		return "URI", true
	case "uris":
		return "URIs", true
	case "url":
		return "URL", true
	case "urls":
		return "URLs", true
	case "uuid":
		return "UUID", true
	case "uuids":
		return "UUIDs", true
	default:
		return "", false
	}
}

func timeTypeExpr() ast.Expr {
	return &ast.SelectorExpr{
		X:   ast.NewIdent("time"),
		Sel: ast.NewIdent("Time"),
	}
}

func stringTypeExpr() ast.Expr {
	return ast.NewIdent("string")
}
