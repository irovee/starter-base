package main

import (
	"go/ast"
	"go/token"
	"strconv"
)

func parseManualResourceEAV(lit *ast.CompositeLit) eavInfo {
	info := eavInfo{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok || exprName(kv.Key) != "EAV" {
			continue
		}
		eavLit := unwrapCompositeLiteral(kv.Value)
		if eavLit == nil {
			return info
		}
		for _, eavElt := range eavLit.Elts {
			eavKV, ok := eavElt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			switch exprName(eavKV.Key) {
			case "Enabled":
				info.Enabled = boolLiteral(eavKV.Value)
			case "EntityName":
				info.EntityName = stringLiteral(eavKV.Value)
			case "IdentityColumn":
				info.IdentityColumn = stringLiteral(eavKV.Value)
			case "IdentifierSQLType":
				info.IdentifierSQLType = stringLiteral(eavKV.Value)
			case "ActorSQLType":
				info.ActorSQLType = stringLiteral(eavKV.Value)
			case "IncludeEntityType":
				info.IncludeEntityType = boolLiteral(eavKV.Value)
			case "EnableSubmissions":
				info.EnableSubmissions = boolLiteral(eavKV.Value)
			}
		}
		return info
	}
	return info
}

func unwrapCompositeLiteral(expr ast.Expr) *ast.CompositeLit {
	switch v := expr.(type) {
	case *ast.CompositeLit:
		return v
	case *ast.UnaryExpr:
		if v.Op == token.AND {
			if lit, ok := v.X.(*ast.CompositeLit); ok {
				return lit
			}
		}
	}
	return nil
}

func exprName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	default:
		return ""
	}
}

func stringLiteral(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return val
}

func boolLiteral(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "true"
}
