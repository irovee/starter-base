package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	basevalidation "github.com/irovee/starter-base/validation"
)

func TestValidateAgentContractsAcceptsScopedModuleContract(t *testing.T) {
	root, moduleDir := writeAgentContractFixture(t, "sample", "sample")
	if err := validateAgentContractsWithOptions(root, false); err != nil {
		t.Fatalf("validate repository agent contracts: %v", err)
	}
	if err := validateAgentContractsWithOptions(moduleDir, false); err != nil {
		t.Fatalf("validate module agent contract: %v", err)
	}
}

func TestValidateAgentContractsAcceptsStandaloneGoModuleWithoutModuleEntry(t *testing.T) {
	root := t.TempDir()
	writeAgentTestFile(t, filepath.Join(root, "AGENTS.md"), "# Root contract\n")
	moduleDir := filepath.Join(root, "modules", "entityflow")
	writeAgentTestFile(t, filepath.Join(moduleDir, "go.mod"), "module github.com/entityflow-dev/entityflow\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "README.md"), "# EntityFlow\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "AGENTS.md"), renderAgentContract("entityflow", "modules/entityflow", []string{"go.mod", "README.md"}))

	if err := validateAgentContractsWithOptions(root, false); err != nil {
		t.Fatalf("validate standalone Go module contract: %v", err)
	}
}

func TestLogicalAgentModuleNameUsesGoModForPackageOnlyModule(t *testing.T) {
	moduleDir := filepath.Join(t.TempDir(), "entityflow")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module example.test/entityflow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := logicalAgentModuleName(moduleDir)
	if err != nil {
		t.Fatal(err)
	}
	if name != "entityflow" {
		t.Fatalf("logical module name=%q want entityflow", name)
	}
}

func TestValidateAgentContractsRejectsIdentityPrivateDependencyAndNestedContract(t *testing.T) {
	root, moduleDir := writeAgentContractFixture(t, "physical", "logical")
	contractPath := filepath.Join(moduleDir, "AGENTS.md")
	data, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), "module: logical", "module: physical", 1)
	broken = strings.Replace(broken, "No module-specific dependency exceptions are declared.", "Use modules/auth/internal/session directly.", 1)
	if err := os.WriteFile(contractPath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAgentTestFile(t, filepath.Join(moduleDir, "internal", "AGENTS.md"), "nested")

	violations := validateAgentContract(root, moduleDir)
	codes := map[string]bool{}
	for _, violation := range violations {
		codes[violation.Code] = true
	}
	if !codes[basevalidation.CodeAgentContractIdentity] || !codes[basevalidation.CodeAgentContractScope] {
		t.Fatalf("expected identity and scope violations, got %#v", violations)
	}
}

func TestValidateAgentContractsRejectsCopiedGlobalRule(t *testing.T) {
	root, moduleDir := writeAgentContractFixture(t, "sample", "sample")
	globalBlock := strings.Repeat("repository global instruction ", 14)
	writeAgentTestFile(t, filepath.Join(root, "AGENTS.md"), "# Root\n\n"+globalBlock+"\n")
	contractPath := filepath.Join(moduleDir, "AGENTS.md")
	data, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, append(data, []byte("\n"+globalBlock+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	violations := validateAgentContract(root, moduleDir)
	if !hasProductionViolationCode(violations, basevalidation.CodeAgentContractGlobalDuplication) {
		t.Fatalf("expected global duplication violation, got %#v", violations)
	}
}

func TestInitializeAgentContractCreatesScaffoldAndRefusesOverwrite(t *testing.T) {
	root := t.TempDir()
	writeAgentTestFile(t, filepath.Join(root, "decisions", ".keep"), "")
	writeAgentTestFile(t, filepath.Join(root, "AGENTS.md"), "# Root\n")
	moduleDir := filepath.Join(root, "modules", "erpvendor")
	writeAgentTestFile(t, filepath.Join(moduleDir, "go.mod"), "module example.test/vendor\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "module.go"), "package vendor\nfunc (Module) Name() string { return \"vendor\" }\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "blueprint.md"), "# Vendor\n")

	if err := initializeAgentContract(moduleDir); err != nil {
		t.Fatalf("initialize contract: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(moduleDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "module: vendor") || !strings.Contains(text, "directory: modules/erpvendor") {
		t.Fatalf("scaffold does not preserve logical and physical identities:\n%s", text)
	}
	if err := initializeAgentContract(moduleDir); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}
}

func TestInitializeAgentContractSupportsPackageOnlyGoModule(t *testing.T) {
	root := t.TempDir()
	writeAgentTestFile(t, filepath.Join(root, "AGENTS.md"), "# Root\n")
	writeAgentTestFile(t, filepath.Join(root, "decisions", ".keep"), "")
	moduleDir := filepath.Join(root, "modules", "entityflow")
	writeAgentTestFile(t, filepath.Join(moduleDir, "go.mod"), "module github.com/entityflow-dev/entityflow\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "README.md"), "# EntityFlow\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "docs", "ARCHITECTURE.md"), "# Architecture\n")

	if err := initializeAgentContract(moduleDir); err != nil {
		t.Fatalf("initialize package-only contract: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(moduleDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "module: entityflow") || !strings.Contains(text, "go.mod") || strings.Contains(text, "validate module-contract") {
		t.Fatalf("package-only scaffold has invalid identity or verification commands:\n%s", text)
	}
	if err := validateAgentContractsWithOptions(root, false); err != nil {
		t.Fatalf("validate generated package-only contract: %v", err)
	}
}

func writeAgentContractFixture(t *testing.T, directory, logicalName string) (string, string) {
	t.Helper()
	root := t.TempDir()
	writeAgentTestFile(t, filepath.Join(root, "decisions", ".keep"), "")
	writeAgentTestFile(t, filepath.Join(root, "AGENTS.md"), "# Root contract\n")
	moduleDir := filepath.Join(root, "modules", directory)
	writeAgentTestFile(t, filepath.Join(moduleDir, "go.mod"), "module example.test/"+logicalName+"\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "module.go"), "package "+logicalName+"\ntype Module struct{}\nfunc (Module) Name() string { return \""+logicalName+"\" }\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "blueprint.md"), "# Blueprint\n")
	writeAgentTestFile(t, filepath.Join(moduleDir, "AGENTS.md"), renderAgentContract(logicalName, "modules/"+directory, []string{"module.go", "blueprint.md"}))
	return root, moduleDir
}

func writeAgentTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasProductionViolationCode(violations []productionViolation, code string) bool {
	for _, violation := range violations {
		if violation.Code == code {
			return true
		}
	}
	return false
}
