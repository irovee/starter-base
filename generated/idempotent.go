package generated

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// IdempotentOptions configures generated artifact idempotency validation.
//
// Extension:
//   - Generate is injected so this package can validate generators without
//     importing command packages.
type IdempotentOptions struct {
	ModuleDir string
	Generate  func(moduleDir string) error
	KeepTemp  bool
	TempLog   io.Writer
}

// ValidateIdempotent verifies that running the generator twice produces the
// same generated artifacts.
//
// AI-MAINTENANCE-NOTE:
// Keep validation isolated in temporary copies. Never run generator idempotency
// checks directly against the caller's working tree.
func ValidateIdempotent(opts IdempotentOptions) (Report, error) {
	if opts.Generate == nil {
		return Report{}, errors.New("idempotent validation requires a generator callback")
	}
	tmpParent, err := os.MkdirTemp("", "monkgen-idempotent-")
	if err != nil {
		return Report{}, err
	}
	if opts.KeepTemp {
		if opts.TempLog != nil {
			fmt.Fprintf(opts.TempLog, "monkgen idempotent validation temp: %s\n", tmpParent)
		}
	} else {
		defer os.RemoveAll(tmpParent)
	}
	copyModuleDir, err := copyModule(opts.ModuleDir, tmpParent)
	if err != nil {
		return Report{}, err
	}
	restoreEnv := setValidationEnv(tmpParent)
	defer restoreEnv()
	if err := opts.Generate(copyModuleDir); err != nil {
		return Report{}, err
	}
	firstCopyDir, err := copyModule(copyModuleDir, tmpParent)
	if err != nil {
		return Report{}, err
	}
	if err := opts.Generate(copyModuleDir); err != nil {
		return Report{}, err
	}
	violations, err := DriftViolations(firstCopyDir, copyModuleDir)
	if err != nil {
		return Report{}, err
	}
	report := Report{
		ModuleDir:  opts.ModuleDir,
		Status:     "passed",
		Violations: violations,
	}
	if opts.KeepTemp {
		report.TempWorkDir = tmpParent
	}
	if len(report.Violations) > 0 {
		report.Status = "failed"
	}
	return report, nil
}
