package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func decodeHealth(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode health body: %v", err)
	}
	return doc
}

func TestReadinessReportsPIDAndUptime(t *testing.T) {
	handler := ReadinessHandler(map[string]HealthCheck{"db": nil})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	doc := decodeHealth(t, rec.Body.Bytes())
	if doc["status"] != "ok" {
		t.Fatalf("expected ok status, got %v", doc["status"])
	}
	if pid, ok := doc["pid"].(float64); !ok || int(pid) != os.Getpid() {
		t.Fatalf("expected process pid, got %v", doc["pid"])
	}
	if uptime, ok := doc["uptime_seconds"].(float64); !ok || uptime < 0 {
		t.Fatalf("expected non-negative uptime, got %v", doc["uptime_seconds"])
	}
	if _, present := doc["jobs"]; present {
		t.Fatalf("jobs must be absent without a reporter, got %v", doc["jobs"])
	}
}

type stubJobsReporter struct {
	jobs []JobHealthSummary
	err  error
}

func (s stubJobsReporter) JobHealth(context.Context) ([]JobHealthSummary, error) {
	return s.jobs, s.err
}

func TestReadinessMergesJobHealth(t *testing.T) {
	finished := time.Now().UTC().Truncate(time.Second)
	reporter := stubJobsReporter{jobs: []JobHealthSummary{{
		Module: "billing", JobKey: "billing.receivables.age-and-dun", Kind: "recurring",
		Schedule: "15 1 * * *", Status: "pending",
		LastRuns: []JobRunSummary{{StartedAt: finished.Add(-time.Hour), FinishedAt: &finished, Outcome: "succeeded"}},
	}}}
	handler := ReadinessHandlerWithJobs(map[string]HealthCheck{"db": nil}, reporter)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var doc struct {
		Status string             `json:"status"`
		Jobs   []JobHealthSummary `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Jobs) != 1 || doc.Jobs[0].JobKey != "billing.receivables.age-and-dun" {
		t.Fatalf("expected merged job, got %+v", doc.Jobs)
	}
	if len(doc.Jobs[0].LastRuns) != 1 || doc.Jobs[0].LastRuns[0].Outcome != "succeeded" {
		t.Fatalf("expected last run, got %+v", doc.Jobs[0].LastRuns)
	}
}

func TestReadinessReporterFailureKeepsOutcome(t *testing.T) {
	reporter := stubJobsReporter{err: errors.New("store unavailable")}
	handler := ReadinessHandlerWithJobs(map[string]HealthCheck{
		"db": func(context.Context) error { return errors.New("down") },
	}, reporter)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("checks still own the status code, got %d", rec.Code)
	}
	doc := decodeHealth(t, rec.Body.Bytes())
	if doc["status"] != "degraded" {
		t.Fatalf("expected degraded, got %v", doc["status"])
	}
	if doc["jobs_error"] != "store unavailable" {
		t.Fatalf("expected jobs_error note, got %v", doc["jobs_error"])
	}
}
