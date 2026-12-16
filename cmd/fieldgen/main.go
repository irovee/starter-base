package main

import (
	"flag"
	"fmt"
	"os"
)

// main parses fieldgen flags and delegates generation behavior to runFieldgen.
//
// AI-MAINTENANCE-NOTE:
// Keep command-line parsing thin. Generator ownership and file mutation rules
// belong in runFieldgen and helper functions so tests can exercise generation
// without shelling through main.
func main() {
	typeName := flag.String("type", "", "struct type name")
	outDir := flag.String("out", ".", "output directory (package)")
	dtoImport := flag.String("dto", "", "dto import path")
	dtoOut := flag.String("dto-out", "", "dto output directory (package)")
	updateDTO := flag.String("update-dto", "", "update request type name (defaults to <Type>UpdateRequest)")
	dtoOnly := flag.Bool("dto-only", false, "generate DTOs only")
	migrateOut := flag.String("migrate-out", "", "migration output directory")
	scaffold := flag.Bool("scaffold", false, "generate service/repo/handler scaffolds if missing")
	resourceJSON := flag.String("resource-json", "", "path to a metadata.ResourceDefinition JSON document")
	flag.Parse()

	opts := fieldgenOptions{
		TypeName:     *typeName,
		OutDir:       *outDir,
		DTOImport:    *dtoImport,
		DTOOut:       *dtoOut,
		UpdateDTO:    *updateDTO,
		DTOOnly:      *dtoOnly,
		MigrateOut:   *migrateOut,
		Scaffold:     *scaffold,
		ResourceJSON: *resourceJSON,
	}

	if err := runFieldgen(opts); err != nil {
		fail(err.Error())
	}
}

// fail writes a user-facing generator error and exits with a non-zero status.
func fail(msg string) {
	fmt.Fprintln(os.Stderr, "fieldgen:", msg)
	os.Exit(1)
}
