package main

import (
	"fmt"
	"go/ast"
	"go/token"
)

func parseManualResourceDefinition(pkg *ast.Package) (map[string]manualFieldDefinition, map[string]manualRelationshipDefinition, eavInfo, bool, error) {
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if name.Name != "ResourceDefinition" {
						continue
					}
					if i >= len(vs.Values) {
						return nil, nil, eavInfo{}, false, fmt.Errorf("ResourceDefinition must be assigned a composite literal")
					}
					lit, err := resolveResourceDefinitionLiteral(pkg, vs.Values[i])
					if err != nil {
						return nil, nil, eavInfo{}, false, err
					}
					defs, err := parseManualResourceFieldDefinitions(lit)
					if err != nil {
						return nil, nil, eavInfo{}, false, err
					}
					rels, err := parseManualResourceRelationshipDefinitions(lit)
					if err != nil {
						return nil, nil, eavInfo{}, false, err
					}
					eavCfg := parseManualResourceEAV(lit)
					return defs, rels, eavCfg, true, nil
				}
			}
		}
	}
	return nil, nil, eavInfo{}, false, nil
}

func resolveResourceDefinitionLiteral(pkg *ast.Package, expr ast.Expr) (*ast.CompositeLit, error) {
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return lit, nil
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, fmt.Errorf("ResourceDefinition must be assigned explicitly as metadata.ResourceDefinition{...} or a no-arg builder returning that literal")
	}
	fn, ok := call.Fun.(*ast.Ident)
	if !ok || len(call.Args) != 0 {
		return nil, fmt.Errorf("ResourceDefinition builder must be a no-arg local function")
	}
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			fdecl, ok := decl.(*ast.FuncDecl)
			if !ok || fdecl.Name == nil || fdecl.Name.Name != fn.Name || fdecl.Body == nil {
				continue
			}
			for _, stmt := range fdecl.Body.List {
				ret, ok := stmt.(*ast.ReturnStmt)
				if !ok || len(ret.Results) != 1 {
					continue
				}
				if lit, ok := ret.Results[0].(*ast.CompositeLit); ok {
					return lit, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("ResourceDefinition builder %s must return a metadata.ResourceDefinition literal", fn.Name)
}
