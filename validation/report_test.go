package validation

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewReportCountsViolations(t *testing.T) {
	report := NewReport("manifest", "/app", []Violation{
		{Code: "generated.manifest_drift"},
		{Code: "generated.manifest_drift"},
		{Code: "generated.header_missing"},
	})
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	if report.ViolationCounts["generated.manifest_drift"] != 2 || report.ViolationCounts["generated.header_missing"] != 1 {
		t.Fatalf("unexpected counts: %#v", report.ViolationCounts)
	}
}

func TestNewReportRejectsUnknownValidationCodes(t *testing.T) {
	report := NewReport("custom", "/app", []Violation{
		{File: "custom.yaml", Line: 12, Code: "custom.unregistered", Message: "custom violation"},
	})
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	if report.ViolationCounts[CodeValidationCodeUnknown] != 1 {
		t.Fatalf("expected unknown-code count, got %#v", report.ViolationCounts)
	}
	if len(report.Violations) != 2 {
		t.Fatalf("expected original and registry violation, got %#v", report.Violations)
	}
	registryViolation := report.Violations[1]
	if registryViolation.Code != CodeValidationCodeUnknown ||
		registryViolation.File != "custom.yaml" ||
		registryViolation.Line != 12 ||
		!strings.Contains(registryViolation.Message, "custom.unregistered") {
		t.Fatalf("unexpected registry violation: %#v", registryViolation)
	}
}

func TestNewReportRejectsMissingValidationCodes(t *testing.T) {
	report := NewReport("custom", "/app", []Violation{
		{File: "custom.yaml", Message: "missing code"},
	})
	if report.ViolationCounts[CodeValidationCodeUnknown] != 1 {
		t.Fatalf("expected missing-code count, got %#v", report.ViolationCounts)
	}
	if !strings.Contains(report.Violations[1].Message, "missing") {
		t.Fatalf("unexpected missing-code message: %#v", report.Violations[1])
	}
}

func TestWriteJSONEmitsStableShape(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, NewReport("compatibility", "/app", nil)); err != nil {
		t.Fatalf("write json: %v", err)
	}
	if !strings.Contains(buf.String(), `"gate": "compatibility"`) || !strings.Contains(buf.String(), `"status": "passed"`) {
		t.Fatalf("unexpected json: %s", buf.String())
	}
}
