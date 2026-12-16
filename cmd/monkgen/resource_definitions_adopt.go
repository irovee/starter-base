package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

func runAdoptResourceDefinitions(args []string) error {
	fs := flag.NewFlagSet("adopt-resource-definitions", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return adoptGeneratedResourceDefinitions(*moduleDir)
}

func adoptGeneratedResourceDefinitions(moduleDir string) error {
	packages, err := discoverLegacyGeneratedResourceDefinitionPackages(moduleDir)
	if err != nil {
		return err
	}
	if len(packages) == 0 {
		return nil
	}
	for _, pkg := range packages {
		tableName, gormOptionsByColumn, err := readLegacyEntityMetadata(moduleDir, pkg.Name)
		if err != nil {
			return err
		}
		if err := adoptGeneratedResourceDefinitionFile(moduleDir, pkg.Name, tableName, gormOptionsByColumn); err != nil {
			return err
		}
	}
	return nil
}

func discoverLegacyGeneratedResourceDefinitionPackages(moduleDir string) ([]resourceDefinitionPackage, error) {
	domainDir := filepath.Join(moduleDir, "internal", "domain")
	entries, err := os.ReadDir(domainDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	packages := make([]resourceDefinitionPackage, 0)
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "resources" {
			continue
		}
		pkg := entry.Name()
		entityPath := filepath.Join(domainDir, pkg, "entity.go")
		if _, err := os.Stat(entityPath); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		authored := filepath.Join(domainDir, pkg, "resource_definition.go")
		if _, err := os.Stat(authored); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		generated := filepath.Join(domainDir, pkg, "resource_definition.gen.go")
		if _, err := os.Stat(generated); err == nil {
			packages = append(packages, resourceDefinitionPackage{Name: pkg})
			continue
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		if _, err := os.Stat(authored); err == nil {
			packages = append(packages, resourceDefinitionPackage{Name: pkg})
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	return packages, nil
}

func adoptGeneratedResourceDefinitionFile(moduleDir, pkg, tableName string, gormOptionsByColumn map[string]string) error {
	dir := filepath.Join(moduleDir, "internal", "domain", pkg)
	srcPath := filepath.Join(dir, "resource_definition.gen.go")
	dstPath := filepath.Join(dir, "resource_definition.go")
	text, err := loadAdoptableResourceDefinitionSource(srcPath, dstPath)
	if err != nil {
		return err
	}
	text = stripGeneratedHeader(text)
	if !strings.Contains(text, "const TableName = ") {
		text = injectTableNameConst(text, tableName)
	}
	text = injectLegacyGORMOptions(text, gormOptionsByColumn)
	if err := os.WriteFile(dstPath, []byte(text), 0o644); err != nil {
		return err
	}
	if err := os.Remove(srcPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func loadAdoptableResourceDefinitionSource(generatedPath, authoredPath string) (string, error) {
	if data, err := os.ReadFile(generatedPath); err == nil {
		return string(data), nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	data, err := os.ReadFile(authoredPath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func readLegacyEntityMetadata(moduleDir, pkg string) (string, map[string]string, error) {
	dir := filepath.Join(moduleDir, "internal", "domain", pkg)
	entityPath := filepath.Join(dir, "entity.go")
	data, err := loadLegacyEntitySource(entityPath)
	if err != nil {
		return "", nil, err
	}
	tableName, err := readLegacyTableNameFromCandidates(
		filepath.Join(dir, "entity.go"),
		filepath.Join(dir, "table_name.gen.go"),
	)
	if err != nil {
		return "", nil, err
	}
	gormOptionsByColumn, err := readLegacyFieldGORMOptions(entityPath, data)
	if err != nil {
		return "", nil, err
	}
	return tableName, gormOptionsByColumn, nil
}

func loadLegacyEntitySource(path string) ([]byte, error) {
	return loadLegacyFileSource(path)
}

func loadLegacyFileSource(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return data, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	cmd := exec.Command("git", "show", "HEAD:"+filepath.ToSlash(path))
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func readLegacyTableName(data []byte) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "const TableName = ") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "const TableName = "))
		value = strings.Trim(value, "`\"")
		if value != "" {
			return value, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", os.ErrNotExist
}

func readLegacyTableNameFromCandidates(paths ...string) (string, error) {
	for _, path := range paths {
		data, err := loadLegacyFileSource(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		value, err := readLegacyTableName(data)
		if err == nil {
			return value, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	return "", os.ErrNotExist
}

func readLegacyFieldGORMOptions(path string, data []byte) (map[string]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, data, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	optionsByColumn := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range structType.Fields.List {
				if field.Tag == nil {
					continue
				}
				tag, err := strconv.Unquote(field.Tag.Value)
				if err != nil {
					return nil, err
				}
				gormTag := reflect.StructTag(tag).Get("gorm")
				if gormTag == "" {
					continue
				}
				column := gormColumn(gormTag)
				if column == "" {
					continue
				}
				options := stripColumnGORMAttr(gormTag)
				if options == "" {
					continue
				}
				optionsByColumn[column] = options
			}
		}
	}
	return optionsByColumn, nil
}

func gormColumn(gormTag string) string {
	for _, part := range strings.Split(gormTag, ";") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "column:") {
			continue
		}
		return strings.TrimSpace(strings.TrimPrefix(part, "column:"))
	}
	return ""
}

func stripColumnGORMAttr(gormTag string) string {
	parts := strings.Split(gormTag, ";")
	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || strings.HasPrefix(part, "column:") {
			continue
		}
		filtered = append(filtered, part)
	}
	return strings.Join(filtered, ";")
}

func stripGeneratedHeader(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if i < 2 && strings.HasPrefix(line, "// Code generated by monkgen.") {
			continue
		}
		if i < 3 && strings.HasPrefix(line, "// Generator: monkgen ") {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimLeft(strings.Join(out, "\n"), "\n")
}

func injectTableNameConst(text, tableName string) string {
	constMarker := ")\n\n"
	constBlock := ")\n\nconst TableName = " + fmt.Sprintf("%q", tableName) + "\n\n"
	if strings.Contains(text, "import (\n") {
		return strings.Replace(text, constMarker, constBlock, 1)
	}
	if strings.Contains(text, "import ") {
		lines := strings.SplitN(text, "\n", 3)
		if len(lines) >= 2 {
			head := lines[0] + "\n" + lines[1] + "\n\nconst TableName = " + fmt.Sprintf("%q", tableName) + "\n"
			if len(lines) == 3 {
				return head + "\n" + lines[2]
			}
			return head + "\n"
		}
	}
	if strings.HasPrefix(text, "package ") {
		lines := strings.SplitN(text, "\n", 2)
		if len(lines) == 2 {
			return lines[0] + "\n\nconst TableName = " + fmt.Sprintf("%q", tableName) + "\n\n" + lines[1]
		}
	}
	return text
}

func injectLegacyGORMOptions(text string, gormOptionsByColumn map[string]string) string {
	if len(gormOptionsByColumn) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inFields := false
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.Contains(line, "Fields: map[string]metadata.FieldDefinition{") || strings.Contains(line, "Fields: map[string]basemetadata.FieldDefinition{") {
			inFields = true
			out = append(out, line)
			i++
			continue
		}
		if inFields && strings.HasPrefix(trimmed, "Relationships:") {
			inFields = false
			out = append(out, line)
			i++
			continue
		}
		if inFields && isResourceFieldBlockStart(trimmed) {
			block, next := collectBraceBlock(lines, i)
			out = append(out, injectFieldBlockGORMOptions(block, gormOptionsByColumn)...)
			i = next
			continue
		}
		out = append(out, line)
		i++
	}
	return strings.Join(out, "\n")
}

func isResourceFieldBlockStart(trimmed string) bool {
	return strings.HasPrefix(trimmed, "\"") && strings.HasSuffix(trimmed, "{")
}

func collectBraceBlock(lines []string, start int) ([]string, int) {
	depth := 0
	block := make([]string, 0, 16)
	for i := start; i < len(lines); i++ {
		line := lines[i]
		block = append(block, line)
		depth += strings.Count(line, "{")
		depth -= strings.Count(line, "}")
		if depth == 0 {
			return block, i + 1
		}
	}
	return block, len(lines)
}

func injectFieldBlockGORMOptions(block []string, gormOptionsByColumn map[string]string) []string {
	column := ""
	hasGORMOptions := false
	for _, line := range block {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "DBColumn: ") {
			column = strings.Trim(strings.TrimPrefix(trimmed, "DBColumn: "), "\",")
		}
		if strings.HasPrefix(trimmed, "GORMOptions: ") {
			hasGORMOptions = true
		}
	}
	options := gormOptionsByColumn[column]
	if column == "" || options == "" || hasGORMOptions {
		return block
	}
	insertAt := -1
	for i, line := range block {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "GoType: ") {
			insertAt = i + 1
			break
		}
		if strings.HasPrefix(trimmed, "DataType: ") {
			insertAt = i + 1
		}
	}
	if insertAt == -1 {
		return block
	}
	indent := leadingWhitespace(block[insertAt-1])
	injected := append([]string{}, block[:insertAt]...)
	injected = append(injected, indent+`GORMOptions: `+fmt.Sprintf("%q", options)+`,`)
	injected = append(injected, block[insertAt:]...)
	return injected
}

func leadingWhitespace(line string) string {
	idx := 0
	for idx < len(line) && (line[idx] == ' ' || line[idx] == '\t') {
		idx++
	}
	return line[:idx]
}
