package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/irovee/starter-base/generated"
)

var runtimeConstructorByRunner = map[string]string{
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule":           "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter",
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue":      "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue",
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig": "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig",
	"RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue":              "NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue",
	"RunLoadedStandardRegisteredPostgresRuntimeWithRouter":                                    "NewLoadedStandardRegisteredPostgresRuntimeWithRouter",
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule":      "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter",
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule":  "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter",
	"RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule":     "NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter",
}

func runRuntimeBinding(args []string) error {
	fs := flag.NewFlagSet("runtimebinding", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := generateRuntimeBinding(*moduleDir); err != nil {
		return err
	}
	return generated.WriteManifest(*moduleDir)
}

func generateRuntimeBinding(moduleDir string) error {
	mainPath := filepath.Join(moduleDir, "cmd", "server", "main.go")
	source, err := os.ReadFile(mainPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, mainPath, source, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse server entrypoint: %w", err)
	}

	var runtimeCall *ast.CallExpr
	var runnerName string
	var bootstrapCall *ast.CallExpr
	var moduleRuntimeCall *ast.CallExpr
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if _, supported := runtimeConstructorByRunner[selector.Sel.Name]; supported {
			runtimeCall = call
			runnerName = selector.Sel.Name
			return true
		}
		if selector.Sel.Name == "NewApp" {
			if ident, ok := selector.X.(*ast.Ident); ok && ident.Name == "bootstrap" {
				bootstrapCall = call
			}
		}
		if selector.Sel.Name == "RunModuleRuntime" {
			moduleRuntimeCall = call
		}
		return true
	})
	if runtimeCall == nil && (bootstrapCall == nil || moduleRuntimeCall == nil) {
		return nil
	}
	var callNode *ast.CallExpr
	var moduleNode ast.Expr
	if runtimeCall != nil {
		if len(runtimeCall.Args) == 0 {
			return fmt.Errorf("%s has no module argument", runnerName)
		}
		callNode = runtimeCall
		moduleNode = runtimeCall.Args[0]
	} else {
		if len(moduleRuntimeCall.Args) == 0 {
			return fmt.Errorf("RunModuleRuntime has no module argument")
		}
		callNode = bootstrapCall
		moduleNode = moduleRuntimeCall.Args[0]
	}

	callText, err := formatNode(fset, callNode)
	if err != nil {
		return err
	}
	if runnerName != "" {
		callText = strings.Replace(callText, "."+runnerName+"(", "."+runtimeConstructorByRunner[runnerName]+"(", 1)
	}
	moduleText, err := formatNode(fset, moduleNode)
	if err != nil {
		return err
	}
	helperDeclarations := make([]string, 0)
	for _, declaration := range file.Decls {
		if generated, ok := declaration.(*ast.GenDecl); ok && generated.Tok == token.IMPORT {
			continue
		}
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == "main" {
			continue
		}
		text, formatErr := formatNode(fset, declaration)
		if formatErr != nil {
			return formatErr
		}
		helperDeclarations = append(helperDeclarations, text)
	}

	imports := make([]string, 0, len(file.Imports)+1)
	hasBase := false
	hasSwaggerDocs := false
	for _, spec := range file.Imports {
		path, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			return unquoteErr
		}
		if path == "log" {
			continue
		}
		alias := ""
		if spec.Name != nil {
			alias = spec.Name.Name + " "
		}
		if spec.Name != nil && spec.Name.Name == "_" && strings.HasSuffix(path, "/docs") {
			alias = "docs "
			hasSwaggerDocs = true
		}
		if path == "github.com/irovee/starter-base" {
			hasBase = true
			alias = "base "
		}
		imports = append(imports, fmt.Sprintf("\t%s%q", alias, path))
	}
	if !hasBase {
		imports = append(imports, "\tbase \"github.com/irovee/starter-base\"")
	}
	sort.Strings(imports)

	swaggerAssignment := ""
	if hasSwaggerDocs {
		swaggerAssignment = "logical.SwaggerDocument = docs.SwaggerInfo.ReadDoc()"
	}

	generatedSource := fmt.Sprintf(`// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1

package runtimebinding

import (
%s
)

%s

// New builds the logical module with the same assembly used by its standalone server.
func New(audience string, aliases ...string) (base.LogicalRuntime, error) {
	runtimeApp, err := %s
	if err != nil {
		return base.LogicalRuntime{}, err
	}
	logical, err := base.AdaptLogicalRuntime(%s, audience, aliases, runtimeApp, true)
	if err != nil {
		return base.LogicalRuntime{}, err
	}
	%s
	return logical, nil
}
`, strings.Join(imports, "\n"), strings.Join(helperDeclarations, "\n\n"), callText, moduleText, swaggerAssignment)
	formatted, err := format.Source([]byte(generatedSource))
	if err != nil {
		return fmt.Errorf("format runtime binding for %s: %w", moduleDir, err)
	}
	outDir := filepath.Join(moduleDir, "runtimebinding")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "runtime.gen.go"), formatted, 0o644)
}

func formatNode(fset *token.FileSet, node any) (string, error) {
	var output bytes.Buffer
	if err := format.Node(&output, fset, node); err != nil {
		return "", err
	}
	return output.String(), nil
}
