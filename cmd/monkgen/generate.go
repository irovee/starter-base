package main

import (
	"errors"
	"flag"
	"os"
	"path/filepath"

	"github.com/irovee/starter-base/generated"
)

// runGenEnsure executes the generated-file presence checker for a module.
func runGenEnsure(args []string) error {
	fs := flag.NewFlagSet("genensure", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := generatePurgeManifest(*moduleDir); err != nil {
		return err
	}
	return runCmd(*moduleDir, "go", "run", "github.com/irovee/starter-base/cmd/genensure")
}

// runGenerate orchestrates the full module generation pipeline.
//
// FRAMEWORK-EXTENSION-POINT:
// Add new generated artifact families here only when drift, manifest,
// idempotency, and documentation validation are updated at the same time.
func runGenerate(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if hasResourceDefinitionSources(*moduleDir) {
		if err := generateResourceDefinitionArtifacts(*moduleDir); err != nil {
			return err
		}
		if err := regenerateRuntimeBinding(*moduleDir); err != nil {
			return err
		}
		return generated.WriteManifest(*moduleDir)
	}
	if err := runCmd(*moduleDir, "go", "generate", "./internal/domain/..."); err != nil {
		return err
	}
	if err := regenerateRuntimeBinding(*moduleDir); err != nil {
		return err
	}
	return generated.WriteManifest(*moduleDir)
}

func regenerateRuntimeBinding(moduleDir string) error {
	_, err := os.Stat(filepath.Join(moduleDir, "runtimebinding", "runtime.gen.go"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return generateRuntimeBinding(moduleDir)
}

func runFieldGen(args []string) error {
	fs := flag.NewFlagSet("fieldgen", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return runCmd(*moduleDir, append([]string{"go", "run", "github.com/irovee/starter-base/cmd/fieldgen"}, fs.Args()...)...)
}
