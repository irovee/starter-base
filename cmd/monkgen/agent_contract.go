package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	basevalidation "github.com/irovee/starter-base/validation"
	"gopkg.in/yaml.v3"
)

const (
	agentContractKind    = "module_agent_contract"
	agentContractVersion = "v1"
)

var (
	moduleNameReturnPattern = regexp.MustCompile(`(?m)func\s*\(Module\)\s*Name\(\)\s*string\s*\{[^}]*return\s+"([^"]+)"`)
	otherModuleInternalPath = regexp.MustCompile("modules/([a-z0-9_-]+)/internal(?:/|`|\\b)")
	requiredAgentHeadings   = []string{"## Purpose and ownership", "## Canonical sources", "## Module-specific rules", "## Public dependencies", "## Verification"}
)

type agentContractFrontmatter struct {
	Kind             string   `yaml:"kind" json:"kind"`
	Version          string   `yaml:"version" json:"version"`
	Module           string   `yaml:"module" json:"module"`
	Directory        string   `yaml:"directory" json:"directory"`
	Inherits         string   `yaml:"inherits" json:"inherits"`
	CanonicalSources []string `yaml:"canonical_sources" json:"canonical_sources"`
}

func runAgentContract(args []string) error {
	if len(args) == 0 || args[0] != "init" {
		return errors.New("usage: monkgen agent-contract init -module-dir ./modules/<module>")
	}
	fs := flag.NewFlagSet("agent-contract init", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", "", "module directory")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*moduleDir) == "" {
		return errors.New("agent-contract init: module-dir is required")
	}
	return initializeAgentContract(*moduleDir)
}

func initializeAgentContract(moduleDir string) error {
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return err
	}
	target := filepath.Join(absModuleDir, "AGENTS.md")
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("agent-contract init: refusing to overwrite %s", target)
	} else if !os.IsNotExist(err) {
		return err
	}
	root := repositoryRootForModule(absModuleDir)
	if samePath(root, absModuleDir) {
		return errors.New("agent-contract init: module-dir must identify a direct module, not the repository root")
	}
	name, err := logicalAgentModuleName(absModuleDir)
	if err != nil {
		return err
	}
	sources := discoverAgentCanonicalSources(absModuleDir)
	relDir, err := filepath.Rel(root, absModuleDir)
	if err != nil {
		return err
	}
	content := renderAgentContract(name, filepath.ToSlash(relDir), sources)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "created coding-agent contract: %s\n", target)
	return nil
}

func renderAgentContract(name, directory string, sources []string) string {
	var b strings.Builder
	b.WriteString("---\nkind: module_agent_contract\nversion: v1\n")
	fmt.Fprintf(&b, "module: %s\ndirectory: %s\ninherits: ../../AGENTS.md\ncanonical_sources:\n", name, directory)
	for _, source := range sources {
		fmt.Fprintf(&b, "  - %s\n", source)
	}
	fmt.Fprintf(&b, "---\n\n# %s coding-agent contract\n\n", displayAgentModuleName(name))
	b.WriteString("## Purpose and ownership\n\n")
	fmt.Fprintf(&b, "The `%s` module owns the domain and public contracts defined by its canonical sources.\n\n", name)
	b.WriteString("## Canonical sources\n\nRead the frontmatter-listed sources before changing module behavior or contracts.\n\n")
	b.WriteString("## Module-specific rules\n\nNo additional module-specific coding rules are declared here.\n\n")
	b.WriteString("## Public dependencies\n\nNo module-specific dependency exceptions are declared. Use only published Base or cross-module contracts.\n\n")
	b.WriteString("## Verification\n\n```bash\n")
	if containsAgentSource(sources, "module.go") {
		fmt.Fprintf(&b, "GOCACHE=/tmp/gocache go test ./%s/...\n", directory)
		fmt.Fprintf(&b, "GOCACHE=/tmp/gocache go run ./starter-base/cmd/monkgen validate module-contract -module-dir ./%s\n", directory)
	} else {
		fmt.Fprintf(&b, "cd ./%s && GOWORK=off GOCACHE=/tmp/gocache go test ./...\n", directory)
	}
	fmt.Fprintf(&b, "GOCACHE=/tmp/gocache go run ./starter-base/cmd/monkgen validate agent-contracts -module-dir ./%s\n", directory)
	b.WriteString("```\n")
	return b.String()
}

func discoverAgentCanonicalSources(moduleDir string) []string {
	if filepath.Base(filepath.Clean(moduleDir)) == "base" {
		return []string{"../../base-goal.md", "../../docs/base/CONTRACTS.md", "../../architecture/base/module.yaml", "../../architecture/base/tooling.yaml"}
	}
	candidates := []string{"module.go", "README.md", "blueprint.md", "config.env.yaml"}
	if _, err := os.Stat(filepath.Join(moduleDir, "module.go")); os.IsNotExist(err) {
		candidates = append([]string{"go.mod", "README.md"}, "docs/ARCHITECTURE.md", "docs/RFC-0001-core-contracts.md", "docs/ROADMAP.md")
	}
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if info, err := os.Stat(filepath.Join(moduleDir, candidate)); err == nil && !info.IsDir() {
			result = append(result, candidate)
		}
	}
	return result
}

func containsAgentSource(sources []string, source string) bool {
	for _, candidate := range sources {
		if candidate == source {
			return true
		}
	}
	return false
}

func displayAgentModuleName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	for i := range parts {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, " ")
}

func logicalAgentModuleName(moduleDir string) (string, error) {
	if filepath.Base(filepath.Clean(moduleDir)) == "base" {
		return "base", nil
	}
	data, err := os.ReadFile(filepath.Join(moduleDir, "module.go"))
	if err == nil {
		match := moduleNameReturnPattern.FindSubmatch(data)
		if len(match) != 2 || strings.TrimSpace(string(match[1])) == "" {
			return "", fmt.Errorf("module.go does not expose a literal Module.Name value: %s", moduleDir)
		}
		return string(match[1]), nil
	}
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("read module entry point: %w", err)
	}
	goMod, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("read go.mod module identity: %w", err)
	}
	modulePath := ""
	for _, line := range strings.Split(string(goMod), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			modulePath = strings.Trim(fields[1], `"`)
			break
		}
	}
	if modulePath == "" {
		return "", fmt.Errorf("go.mod does not declare a module path: %s", moduleDir)
	}
	name := filepath.Base(modulePath)
	if name != filepath.Base(filepath.Clean(moduleDir)) {
		return "", fmt.Errorf("go.mod module path %q must end in direct module directory %q", modulePath, filepath.Base(filepath.Clean(moduleDir)))
	}
	return name, nil
}

func validateAgentContractsWithOptions(moduleDir string, jsonOutput bool) error {
	absModuleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return err
	}
	root := repositoryRootForModule(absModuleDir)
	targets, err := agentContractTargets(root, absModuleDir)
	if err != nil {
		return err
	}
	violations := make([]productionViolation, 0)
	for _, target := range targets {
		violations = append(violations, validateAgentContract(root, target)...)
	}
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].File == violations[j].File {
			return violations[i].Code < violations[j].Code
		}
		return violations[i].File < violations[j].File
	})
	report := basevalidation.NewReport("agent-contracts", absModuleDir, productionViolationsToValidationViolations(violations))
	if err := emitValidationReport(report, jsonOutput, fmt.Sprintf("coding-agent contract validation passed: %d module(s)", len(targets))); err != nil {
		return err
	}
	if len(violations) > 0 {
		return fmt.Errorf("coding-agent contract validation failed: %d violation(s)", len(violations))
	}
	return nil
}

func agentContractTargets(root, requested string) ([]string, error) {
	modulesRoot := filepath.Join(root, "modules")
	if samePath(requested, root) {
		entries, err := os.ReadDir(modulesRoot)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		targets := make([]string, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			candidate := filepath.Join(modulesRoot, entry.Name())
			if _, err := os.Stat(filepath.Join(candidate, "go.mod")); err == nil {
				targets = append(targets, candidate)
			}
		}
		sort.Strings(targets)
		return targets, nil
	}
	rel, err := filepath.Rel(modulesRoot, requested)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.Contains(filepath.ToSlash(rel), "/") {
		return nil, fmt.Errorf("agent-contract validation requires the repository root or one direct modules/* directory: %s", requested)
	}
	return []string{requested}, nil
}

func validateAgentContract(root, moduleDir string) []productionViolation {
	relContract, _ := filepath.Rel(root, filepath.Join(moduleDir, "AGENTS.md"))
	file := filepath.ToSlash(relContract)
	data, err := os.ReadFile(filepath.Join(moduleDir, "AGENTS.md"))
	if err != nil {
		return []productionViolation{{Code: basevalidation.CodeAgentContractMissing, File: file, Message: "every direct module must own one AGENTS.md coding-agent contract"}}
	}
	frontmatter, body, err := parseAgentContract(data)
	if err != nil {
		return []productionViolation{{Code: basevalidation.CodeAgentContractInvalid, File: file, Message: err.Error()}}
	}
	violations := make([]productionViolation, 0)
	add := func(code, message string) {
		violations = append(violations, productionViolation{Code: code, File: file, Message: message})
	}
	logicalName, nameErr := logicalAgentModuleName(moduleDir)
	if nameErr != nil {
		add(basevalidation.CodeAgentContractIdentity, nameErr.Error())
	}
	relDir, _ := filepath.Rel(root, moduleDir)
	expectedDir := filepath.ToSlash(relDir)
	if frontmatter.Kind != agentContractKind {
		add(basevalidation.CodeAgentContractInvalid, "kind must be module_agent_contract")
	}
	if frontmatter.Version != agentContractVersion {
		add(basevalidation.CodeAgentContractInvalid, "version must be v1")
	}
	if nameErr == nil && frontmatter.Module != logicalName {
		add(basevalidation.CodeAgentContractIdentity, fmt.Sprintf("module must be %q", logicalName))
	}
	if frontmatter.Directory != expectedDir {
		add(basevalidation.CodeAgentContractIdentity, fmt.Sprintf("directory must be %q", expectedDir))
	}
	if frontmatter.Inherits != "../../AGENTS.md" {
		add(basevalidation.CodeAgentContractIdentity, "inherits must be ../../AGENTS.md")
	}
	if len(frontmatter.CanonicalSources) == 0 {
		add(basevalidation.CodeAgentContractSource, "canonical_sources must not be empty")
	}
	for _, source := range frontmatter.CanonicalSources {
		resolved := filepath.Clean(filepath.Join(moduleDir, filepath.FromSlash(source)))
		if !pathWithin(root, resolved) {
			add(basevalidation.CodeAgentContractSource, fmt.Sprintf("canonical source escapes repository: %s", source))
			continue
		}
		if info, err := os.Stat(resolved); err != nil || info.IsDir() {
			add(basevalidation.CodeAgentContractSource, fmt.Sprintf("canonical source does not exist: %s", source))
		}
	}
	for _, heading := range requiredAgentHeadings {
		if !sectionHasContent(body, heading) {
			add(basevalidation.CodeAgentContractInvalid, fmt.Sprintf("required section is missing or empty: %s", heading))
		}
	}
	for _, match := range otherModuleInternalPath.FindAllStringSubmatch(body, -1) {
		if len(match) == 2 && match[1] != filepath.Base(moduleDir) {
			add(basevalidation.CodeAgentContractScope, fmt.Sprintf("must not reference another module's internal package: %s", match[0]))
		}
	}
	violations = append(violations, duplicateRootAgentRules(root, file, body)...)
	_ = filepath.WalkDir(moduleDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || path == filepath.Join(moduleDir, "AGENTS.md") {
			return nil
		}
		if !entry.IsDir() && entry.Name() == "AGENTS.md" {
			rel, _ := filepath.Rel(root, path)
			violations = append(violations, productionViolation{Code: basevalidation.CodeAgentContractScope, File: filepath.ToSlash(rel), Message: "nested AGENTS.md files are not supported by the v1 module contract"})
		}
		return nil
	})
	return violations
}

func parseAgentContract(data []byte) (agentContractFrontmatter, string, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return agentContractFrontmatter{}, "", errors.New("file must start with YAML frontmatter")
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return agentContractFrontmatter{}, "", errors.New("frontmatter closing delimiter is missing")
	}
	end += 4
	var frontmatter agentContractFrontmatter
	if err := yaml.Unmarshal([]byte(text[4:end]), &frontmatter); err != nil {
		return frontmatter, "", fmt.Errorf("decode frontmatter: %w", err)
	}
	return frontmatter, text[end+5:], nil
}

func sectionHasContent(body, heading string) bool {
	start := strings.Index(body, heading+"\n")
	if start < 0 {
		return false
	}
	rest := body[start+len(heading)+1:]
	if next := strings.Index(rest, "\n## "); next >= 0 {
		rest = rest[:next]
	}
	return strings.TrimSpace(rest) != ""
}

func duplicateRootAgentRules(root, file, body string) []productionViolation {
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		return nil
	}
	violations := make([]productionViolation, 0)
	for _, paragraph := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if len(paragraph) >= 240 && strings.Contains(body, paragraph) {
			violations = append(violations, productionViolation{Code: basevalidation.CodeAgentContractGlobalDuplication, File: file, Message: "module contract duplicates a repository-global AGENTS.md block; keep only the module-specific delta"})
			break
		}
	}
	return violations
}

func pathWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
