package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	modulePath, root, err := findModule(".")
	if err != nil {
		fail(err.Error())
	}
	domainRoot := filepath.Join(root, "internal", "domain")
	entries, err := os.ReadDir(domainRoot)
	if err != nil {
		fail(err.Error())
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		domainDir := filepath.Join(domainRoot, entry.Name())
		if exists(filepath.Join(domainDir, "generate.go")) {
			continue
		}
		typeName, err := findPrimaryStruct(domainDir)
		if err != nil || typeName == "" {
			continue
		}
		if err := writeGenerate(domainDir, entry.Name(), modulePath, typeName); err != nil {
			fail(err.Error())
		}
	}
}

func writeGenerate(dir, pkg, modulePath, typeName string) error {
	dtoImport := modulePath + "/internal/api/httpapi/dto"
	content := strings.Builder{}
	content.WriteString("package " + pkg + "\n\n")
	content.WriteString("//go:generate go run github.com/irovee/starter-base/cmd/fieldgen -type " + typeName +
		" -out . -dto " + dtoImport +
		" -dto-out ../../../internal/api/httpapi/dto -migrate-out ../../../migrations -scaffold\n")
	path := filepath.Join(dir, "generate.go")
	return os.WriteFile(path, []byte(content.String()), 0o644)
}

func findPrimaryStruct(dir string) (string, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info os.FileInfo) bool {
		name := info.Name()
		if strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".gen.go") || name == "generate.go" {
			return false
		}
		return true
	}, 0)
	if err != nil {
		return "", err
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.TYPE {
					continue
				}
				for _, spec := range gen.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if _, ok := ts.Type.(*ast.StructType); !ok {
						continue
					}
					if ast.IsExported(ts.Name.Name) {
						return ts.Name.Name, nil
					}
				}
			}
		}
	}
	return "", nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func findModule(dir string) (string, string, error) {
	current, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	for {
		mod := filepath.Join(current, "go.mod")
		if _, err := os.Stat(mod); err == nil {
			data, err := os.ReadFile(mod)
			if err != nil {
				return "", "", err
			}
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					return strings.TrimSpace(strings.TrimPrefix(line, "module ")), current, nil
				}
			}
			return "", "", fmt.Errorf("module path not found in %s", mod)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", "", fmt.Errorf("go.mod not found from %s", dir)
		}
		current = parent
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "genensure:", msg)
	os.Exit(1)
}
