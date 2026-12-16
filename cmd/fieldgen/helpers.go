package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func fileExists(path string) bool {
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}

func ensureDir(path string) error {
	if path == "" {
		return nil
	}
	return os.MkdirAll(path, 0o755)
}

func shouldSkipGen(dir string, legacy string) bool {
	return fileExists(filepath.Join(dir, legacy))
}

func hasColumn(fields []fieldInfo, column string) bool {
	for _, f := range fields {
		if f.Relation {
			continue
		}
		if f.Column == column {
			return true
		}
	}
	return false
}

func hasStringID(fields []fieldInfo) bool {
	for _, f := range fields {
		if f.Relation {
			continue
		}
		if f.Column != "id" {
			continue
		}
		if ident, ok := f.TypeExpr.(*ast.Ident); ok && ident.Name == "string" {
			return true
		}
	}
	return false
}

func lowerFirst(value string) string {
	if value == "" {
		return value
	}
	return strings.ToLower(value[:1]) + value[1:]
}

func migrationExists(dir string, name string, tableName string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	re := tableCreateRegex(tableName)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		file := entry.Name()
		if strings.HasSuffix(file, "_"+name+".up.sql") {
			return true, nil
		}
		if !strings.HasSuffix(file, ".up.sql") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return false, err
		}
		if re.Match(data) {
			return true, nil
		}
	}
	return false, nil
}

func migrationFileExists(dir string, name string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		file := entry.Name()
		if strings.HasSuffix(file, "_"+name+".up.sql") {
			return true, nil
		}
		if !strings.HasSuffix(file, ".up.sql") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return false, err
		}
		if strings.Contains(string(data), "_"+name+".up.sql") {
			return true, nil
		}
	}
	return false, nil
}

func tableCreateRegex(tableName string) *regexp.Regexp {
	escaped := regexp.QuoteMeta(tableName)
	pattern := `(?i)create\s+table\s+(if\s+not\s+exists\s+)?("?[a-z0-9_]+"?\.)?"?` + escaped + `"?\b`
	return regexp.MustCompile(pattern)
}

func nextMigrationVersion(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	max := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		parts := strings.SplitN(name, "_", 2)
		if len(parts) < 2 {
			continue
		}
		n, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		if n > max {
			max = n
		}
	}
	return fmt.Sprintf("%06d", max+1), nil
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

func findTableName(pkg *ast.Package) string {
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if name.Name != "TableName" {
						continue
					}
					if len(vs.Values) <= i {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						return strings.Trim(lit.Value, "\"")
					}
				}
			}
		}
	}
	return ""
}
