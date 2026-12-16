// Command gen-certpack emits baseline CertPack probes from a module's
// generated Swagger contract (docs/swagger.json).
//
// The generator is intentionally conservative: it only emits scenarios whose
// outcome is pinned by framework behavior, never by business logic:
//   - auth-boundary probes hit BearerAuth operations without credentials and
//     expect fail-closed denial before any binding: JWTAuth-required chains
//     return 401, TenantFromClaims-required chains return 403, and
//     header-tenancy chains return 400 (tenant_id is required).
//   - unknown-field probes hit mutating operations carrying a body and send
//     a single unknown JSON field, which strict base binding rejects with
//     400 before any use-case validation runs.
//   - operations whose swagger description marks them conditional
//     ("Available when ...") are skipped: their presence depends on module
//     wiring, so no framework-pinned outcome exists.
//
// Output is deterministic (sorted paths/methods, fixed UUIDv7 material) so
// re-runs are byte-identical. Generated packs live beside hand-authored
// sign-off packs and are validated by the same `testingctl testcases
// validate` gate plus the testing registry test. Regenerate after route
// changes and commit the diff in the same change.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var genCertpackPathParam = regexp.MustCompile(`\{([^{}]+)\}`)

type genCertpackOperation struct {
	Method         string
	Path           string
	Slug           string
	RequiresAuth   bool
	HasBody        bool
	IdempotencyKey string
}

func runGenCertpack(args []string) error {
	fs := flag.NewFlagSet("gen-certpack", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory (must contain docs/swagger.json)")
	outputDir := fs.String("output-dir", "", "pack output directory (default <module>/../testing/testcases)")
	hostOverride := fs.String("host", "", "Host header override (default <module>.local.com)")
	checkOnly := fs.Bool("check", false, "verify on-disk packs match generation; write nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	outDir := strings.TrimSpace(*outputDir)
	if outDir == "" {
		outDir = filepath.Join(*moduleDir, "..", "testing", "testcases")
	}
	module := filepath.Base(strings.TrimRight(filepath.Clean(*moduleDir), string(filepath.Separator)))
	specPath := filepath.Join(*moduleDir, "docs", "swagger.json")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "gen-certpack: no swagger contract at %s, skipping module %s\n", specPath, module)
			return nil
		}
		return err
	}
	var spec struct {
		Paths map[string]map[string]struct {
			Description string                `json:"description"`
			Security    []map[string][]string `json:"security"`
			Parameters  []struct {
				In       string `json:"in"`
				Required bool   `json:"required"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&spec); err != nil {
		return fmt.Errorf("gen-certpack: decode swagger: %w", err)
	}
	host := strings.TrimSpace(*hostOverride)
	if host == "" {
		host = module + ".local.com"
	}
	ops := collectCertpackOps(spec.Paths)
	boundary, hasBoundary := renderBoundaryPack(module, host, ops)
	contracts, hasContracts := renderContractsPack(module, host, ops)
	if !hasBoundary && !hasContracts {
		fmt.Fprintf(os.Stderr, "gen-certpack: no certifiable operations in %s\n", specPath)
		return nil
	}
	if hasBoundary {
		if _, err := writeGeneratedPack(outDir, module, "boundary", boundary, *checkOnly); err != nil {
			return err
		}
	}
	if hasContracts {
		if _, err := writeGeneratedPack(outDir, module, "contracts", contracts, *checkOnly); err != nil {
			return err
		}
	}
	return nil
}

func collectCertpackOps(paths map[string]map[string]struct {
	Description string                `json:"description"`
	Security    []map[string][]string `json:"security"`
	Parameters  []struct {
		In       string `json:"in"`
		Required bool   `json:"required"`
	} `json:"parameters"`
}) []genCertpackOperation {
	methodOrder := map[string]int{"GET": 0, "POST": 1, "PUT": 2, "PATCH": 3, "DELETE": 4}
	var sortedPaths []string
	for path := range paths {
		sortedPaths = append(sortedPaths, path)
	}
	sort.Strings(sortedPaths)
	var ops []genCertpackOperation
	counter := 0
	for _, path := range sortedPaths {
		methods := make([]string, 0, len(paths[path]))
		for method := range paths[path] {
			methods = append(methods, strings.ToUpper(method))
		}
		sort.Slice(methods, func(i, j int) bool {
			oi, oki := methodOrder[methods[i]], true
			oj, okj := methodOrder[methods[j]], true
			_ = oki
			_ = okj
			if oi != oj {
				return oi < oj
			}
			return methods[i] < methods[j]
		})
		for _, method := range methods {
			op := paths[path][strings.ToLower(method)]
			if op.Security == nil {
				op = paths[path][method]
			}
			// Conditional operations (e.g. saga surfaces "Available when this
			// logical module registers a Base saga worker") are wiring-dependent:
			// outcome is not pinned by framework behavior, so the conservative
			// generator must not probe them.
			if strings.Contains(op.Description, "Available when") {
				continue
			}
			requiresAuth := len(op.Security) > 0
			hasBody := false
			for _, param := range op.Parameters {
				if strings.ToLower(param.In) == "body" {
					hasBody = true
					break
				}
			}
			if !requiresAuth && !(hasBody && (method == "POST" || method == "PUT" || method == "PATCH")) {
				continue
			}
			resolved := path
			for _, match := range genCertpackPathParam.FindAllStringSubmatch(path, -1) {
				name := strings.ToLower(match[1])
				replacement := "probe"
				if strings.Contains(name, "id") || strings.Contains(name, "ref") || strings.Contains(name, "key") {
					replacement = "01900000-0000-7000-8000-000000000001"
				}
				resolved = strings.Replace(resolved, match[0], replacement, 1)
			}
			slug := strings.ToLower(method) + "-" + pathSlugSuffix(path)
			counter++
			ops = append(ops, genCertpackOperation{
				Method:         method,
				Path:           resolved,
				Slug:           slug,
				RequiresAuth:   requiresAuth,
				HasBody:        hasBody,
				IdempotencyKey: fmt.Sprintf("01900000-0000-7000-8000-%012d", counter),
			})
		}
	}
	return ops
}

func pathSlugSuffix(path string) string {
	slug := strings.ToLower(strings.Trim(path, "/"))
	slug = strings.ReplaceAll(slug, "/", "-")
	slug = strings.ReplaceAll(slug, "{", "")
	slug = strings.ReplaceAll(slug, "}", "")
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	return strings.Trim(slug, "-")
}

func renderBoundaryPack(module, host string, ops []genCertpackOperation) (string, bool) {
	var scenarios []string
	for _, op := range ops {
		if !op.RequiresAuth {
			continue
		}
		scenarios = append(scenarios,
			"- id: auth-boundary-"+op.Slug+"\n"+
				"  description: protected endpoint rejects anonymous callers\n"+
				"  request:\n"+
				"    method: "+op.Method+"\n"+
				"    path: "+op.Path+"\n"+
				"    host: ${"+module+"_host}\n"+
				"  expect:\n"+
				"    status_any: [400, 401, 403]\n"+
				"    body_absent: [client_secret, access_token]\n")
	}
	if len(scenarios) == 0 {
		return "", false
	}
	var body strings.Builder
	body.WriteString("api_version: testing.certpack/v1\n")
	body.WriteString("kind: CertPack\n")
	body.WriteString("metadata:\n")
	body.WriteString("  key: " + module + "-generated-boundary\n")
	body.WriteString("  version: v1\n")
	body.WriteString("  description: Generated auth-boundary probes for " + module + " - every BearerAuth route must reject anonymous callers with 400/401/403 before binding or business logic runs\n")
	body.WriteString("target:\n")
	body.WriteString("  module: " + module + "\n")
	body.WriteString("  base: \"\"\n")
	body.WriteString("variables:\n")
	body.WriteString("  " + module + "_host: " + host + "\n")
	body.WriteString("scenarios:\n")
	for _, scenario := range scenarios {
		body.WriteString(scenario)
	}
	return body.String(), true
}

func renderContractsPack(module, host string, ops []genCertpackOperation) (string, bool) {
	var scenarios []string
	for _, op := range ops {
		if !(op.Method == "POST" || op.Method == "PUT" || op.Method == "PATCH") || !op.HasBody {
			continue
		}
		scenarios = append(scenarios,
			"- id: unknown-field-"+op.Slug+"\n"+
				"  description: mutating endpoint rejects unknown JSON fields before business validation\n"+
				"  request:\n"+
				"    method: "+op.Method+"\n"+
				"    path: "+op.Path+"\n"+
				"    host: ${"+module+"_host}\n"+
				"    headers:\n"+
				"      Idempotency-Key: "+op.IdempotencyKey+"\n"+
				"    body: '{\"__certpack_unknown_field__\":true}'\n"+
				"  expect:\n"+
				"    status: 400\n"+
				"    body_absent: [client_secret, access_token]\n")
	}
	if len(scenarios) == 0 {
		return "", false
	}
	var body strings.Builder
	body.WriteString("api_version: testing.certpack/v1\n")
	body.WriteString("kind: CertPack\n")
	body.WriteString("metadata:\n")
	body.WriteString("  key: " + module + "-generated-contracts\n")
	body.WriteString("  version: v1\n")
	body.WriteString("  description: Generated contract probes for " + module + " - mutating endpoints reject unknown JSON fields with 400 before use-case validation runs\n")
	body.WriteString("target:\n")
	body.WriteString("  module: " + module + "\n")
	body.WriteString("  base: \"\"\n")
	body.WriteString("variables:\n")
	body.WriteString("  " + module + "_host: " + host + "\n")
	body.WriteString("scenarios:\n")
	for _, scenario := range scenarios {
		body.WriteString(scenario)
	}
	return body.String(), true
}

func writeGeneratedPack(outputDir, module, kind, content string, checkOnly bool) (bool, error) {
	if content == "" {
		return false, nil
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return false, err
	}
	number := ""
	suffix := "_" + module + "_generated_" + kind + ".v1.yaml"
	maxSeen := 99
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, suffix) || len(name) < 6 {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(name[:6], "%06d", &n); err == nil {
			number = name[:6]
			_ = n
			break
		}
	}
	if number == "" {
		for _, entry := range entries {
			name := entry.Name()
			if len(name) >= 6 {
				var n int
				if _, err := fmt.Sscanf(name[:6], "%06d", &n); err == nil && n > maxSeen && n < 1000 {
					maxSeen = n
				}
			}
		}
		number = fmt.Sprintf("%06d", maxSeen+1)
		if number < "000100" {
			number = "000100"
		}
	}
	path := filepath.Join(outputDir, number+"_"+module+"_generated_"+kind+".v1.yaml")
	if checkOnly {
		existing, err := os.ReadFile(path)
		if err != nil {
			return false, fmt.Errorf("gen-certpack: %s missing (run without --check to generate)", path)
		}
		if string(existing) != content {
			return false, fmt.Errorf("gen-certpack: %s is stale (run without --check to regenerate)", path)
		}
		return true, nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	fmt.Printf("gen-certpack: wrote %s\n", path)
	return true, nil
}
