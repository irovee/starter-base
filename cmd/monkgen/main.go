package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// main dispatches monkgen subcommands.
//
// AI-MAINTENANCE-NOTE:
// Keep runtime orchestration out of packages that application services import.
// monkgen is command tooling for generation and validation, not a runtime
// dependency.
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "swaggerparams":
		exitIfErr(runSwaggerParams(os.Args[2:]))
	case "swag":
		exitIfErr(runSwag(os.Args[2:]))
	case "genensure":
		exitIfErr(runGenEnsure(os.Args[2:]))
	case "generate":
		exitIfErr(runGenerate(os.Args[2:]))
	case "query-index-catalog":
		exitIfErr(runQueryIndexCatalog(os.Args[2:]))
	case "cleanup-indexes":
		exitIfErr(runCleanupIndexes(os.Args[2:]))
	case "purge-manifest":
		exitIfErr(runPurgeManifest(os.Args[2:]))
	case "runtimebinding":
		exitIfErr(runRuntimeBinding(os.Args[2:]))
	case "fieldgen":
		exitIfErr(runFieldGen(os.Args[2:]))
	case "gen-certpack":
		exitIfErr(runGenCertpack(os.Args[2:]))
	case "adopt-resource-definitions":
		exitIfErr(runAdoptResourceDefinitions(os.Args[2:]))
	case "migrations":
		exitIfErr(runMigrations(os.Args[2:]))
	case "frontend-contract":
		exitIfErr(runFrontendContract(os.Args[2:]))
	case "agent-contract":
		exitIfErr(runAgentContract(os.Args[2:]))
	case "config":
		exitIfErr(runConfig(os.Args[2:]))
	case "validate":
		exitIfErr(runValidate(os.Args[2:]))
	default:
		usage()
		os.Exit(2)
	}
}

// usage prints the stable monkgen command surface.
func usage() {
	fmt.Fprintln(os.Stderr, "usage: monkgen <swaggerparams|swag|genensure|generate|query-index-catalog|cleanup-indexes|purge-manifest|runtimebinding|fieldgen|gen-certpack|adopt-resource-definitions|migrations|frontend-contract|agent-contract|config|validate> [flags]")
}

// runCmd executes a child command in dir while streaming output to the caller.
//
// Side effects:
//   - Runs external commands such as go, swag, or generator entrypoints.
func runCmd(dir string, args ...string) error {
	if len(args) == 0 {
		return errors.New("missing command")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// readModulePath reads the module path from go.mod.
func readModulePath(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module ")), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("module path not found in go.mod")
}

// hasSwaggerRoutes reports whether a module declares metadata-driven Swagger
// routes.
func hasSwaggerRoutes(moduleDir string) (bool, error) {
	root := filepath.Join(moduleDir, "internal", "api", "httpapi")
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	found := false
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "SwaggerRoutes(") {
			found = true
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil && err != filepath.SkipDir {
		return false, err
	}
	return found, nil
}

func exitIfErr(err error) {
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, err.Error())
	os.Exit(1)
}
