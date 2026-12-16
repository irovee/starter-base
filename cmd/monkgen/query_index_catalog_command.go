package main

import "flag"

func runQueryIndexCatalog(args []string) error {
	fs := flag.NewFlagSet("query-index-catalog", flag.ContinueOnError)
	moduleDir := fs.String("module-dir", ".", "module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	packages, err := discoverResourceDefinitionPackages(*moduleDir)
	if err != nil {
		return err
	}
	modulePath, err := readModulePath(*moduleDir)
	if err != nil {
		return err
	}
	resources, err := exportResourceDefinitions(*moduleDir, modulePath, packages)
	if err != nil {
		return err
	}
	return writeQueryIndexCatalog(*moduleDir, resources)
}
