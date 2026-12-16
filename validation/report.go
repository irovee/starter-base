// Package validation defines reusable validation reports for base generators,
// release gates, and production contract checks.
package validation

import (
	"encoding/json"
	"fmt"
	"io"
)

// Violation describes one machine-readable validation finding.
//
// Architecture role:
//   - Gives CI, release gates, and AI agents a stable shape for contract
//     failures without parsing human logs.
type Violation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (v Violation) String() string {
	if v.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", v.File, v.Line, v.Message)
	}
	return fmt.Sprintf("%s: %s", v.File, v.Message)
}

// Report is the stable output envelope for base validation commands.
//
// FRAMEWORK-EXTENSION-POINT:
// New validators should return Report or embed its shape so dashboards and AI
// automation can consume every gate consistently.
type Report struct {
	ModuleDir       string         `json:"module_dir"`
	Status          string         `json:"status"`
	Gate            string         `json:"gate,omitempty"`
	Profile         string         `json:"profile,omitempty"`
	Violations      []Violation    `json:"violations"`
	ViolationCounts map[string]int `json:"violation_counts,omitempty"`
	Skipped         bool           `json:"skipped,omitempty"`
	SkipReason      string         `json:"skip_reason,omitempty"`
}

// NewReport builds a validation report and derives status/counts from
// violations.
//
// ARCHITECTURE-CONTRACT:
// Every emitted validation code must be registered in Registry. Unknown codes
// are themselves reported as validation.code_unknown so CI, dashboards, and AI
// agents can trust code-based automation without parsing free-form messages.
func NewReport(gate string, moduleDir string, violations []Violation) Report {
	violations = append(append([]Violation{}, violations...), unknownCodeViolations(violations)...)
	report := Report{
		ModuleDir:       moduleDir,
		Status:          "passed",
		Gate:            gate,
		Violations:      violations,
		ViolationCounts: CountByCode(violations),
	}
	if len(violations) > 0 {
		report.Status = "failed"
	}
	return report
}

func unknownCodeViolations(violations []Violation) []Violation {
	registered := CodeSet()
	out := make([]Violation, 0)
	for _, violation := range violations {
		if violation.Code == "" {
			out = append(out, Violation{
				File:    violation.File,
				Line:    violation.Line,
				Code:    CodeValidationCodeUnknown,
				Message: "validation code is missing",
			})
			continue
		}
		if _, ok := registered[violation.Code]; ok {
			continue
		}
		out = append(out, Violation{
			File:    violation.File,
			Line:    violation.Line,
			Code:    CodeValidationCodeUnknown,
			Message: "validation code is not registered: " + violation.Code,
		})
	}
	return out
}

// CountByCode groups validation violations by stable code.
func CountByCode(violations []Violation) map[string]int {
	counts := map[string]int{}
	for _, violation := range violations {
		counts[violation.Code]++
	}
	return counts
}

// WriteJSON writes a validation report in deterministic JSON form.
func WriteJSON(w io.Writer, report Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}
