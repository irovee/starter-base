package base

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
)

type stubJobHealthStore struct {
	rows []moduleops.JobHealth
	err  error
}

func (s stubJobHealthStore) ListJobHealth(context.Context, int) ([]moduleops.JobHealth, error) {
	return s.rows, s.err
}

type stubFlowHealthReporter struct {
	rows []moduleops.FlowHealthRecord
	err  error
}

func (s stubFlowHealthReporter) ListFlowHealth(context.Context, int) ([]moduleops.FlowHealthRecord, error) {
	return s.rows, s.err
}

type stubFullOperationsStore struct {
	stubJobHealthStore
	owners []moduleops.WorkerOwner
}

func (s stubFullOperationsStore) ListOperations(context.Context, moduleops.OperationQuery) ([]moduleops.JobSummary, error) {
	return nil, nil
}

func (s stubFullOperationsStore) ListOperationAttempts(context.Context, moduleops.OperationQuery) ([]moduleops.JobAttempt, error) {
	return nil, nil
}

func (s stubFullOperationsStore) InspectWorkerOwner(context.Context) ([]moduleops.WorkerOwner, error) {
	return s.owners, nil
}

func (s stubFullOperationsStore) ExecuteOperation(context.Context, moduleops.OperationCommand) (moduleops.OperationReceipt, error) {
	return moduleops.OperationReceipt{}, nil
}

func finishedAt(t time.Time) *time.Time { return &t }

func TestReadinessMergeAddsModuleJobs(t *testing.T) {
	finished := time.Now().UTC().Truncate(time.Second)
	inner := httpx.ReadinessHandler(map[string]httpx.HealthCheck{"db": nil})
	store := stubJobHealthStore{rows: []moduleops.JobHealth{{
		JobKey: "billing.receivables.age-and-dun", Kind: "recurring", Schedule: "15 1 * * *", Status: "pending",
		LastRuns: []moduleops.JobRunHealth{{StartedAt: finished.Add(-time.Hour), FinishedAt: finishedAt(finished), Outcome: "succeeded"}},
	}}}
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "billing", store, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var doc struct {
		Status string `json:"status"`
		PID    int    `json:"pid"`
		Jobs   []struct {
			Module string `json:"module"`
			JobKey string `json:"job_key"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode merged readiness: %v", err)
	}
	if doc.PID <= 0 {
		t.Fatalf("expected inner pid to survive the merge, got %+v", doc)
	}
	if len(doc.Jobs) != 1 || doc.Jobs[0].Module != "billing" || doc.Jobs[0].JobKey != "billing.receivables.age-and-dun" {
		t.Fatalf("expected module jobs merged, got %+v", doc.Jobs)
	}
}

func TestReadinessMergeKeepsInnerOutcomeOnStoreError(t *testing.T) {
	inner := httpx.ReadinessHandler(map[string]httpx.HealthCheck{
		"db": func(context.Context) error { return errors.New("down") },
	})
	store := stubJobHealthStore{err: errors.New("store unavailable")}
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "billing", store, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("inner checks still own the status code, got %d", rec.Code)
	}
	var doc struct {
		Status    string `json:"status"`
		JobsError string `json:"jobs_error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.Status != "degraded" || !strings.Contains(doc.JobsError, "store unavailable") {
		t.Fatalf("expected degraded with jobs_error, got %+v", doc)
	}
}

func TestReadinessMergePassesThroughNonJSON(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("not json"))
	})
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "billing", stubJobHealthStore{}, nil)
	if rec.Code != http.StatusTeapot || rec.Body.String() != "not json" {
		t.Fatalf("expected passthrough, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestReadinessMergeIncludesWorkerLeases(t *testing.T) {
	finished := time.Now().UTC().Truncate(time.Second)
	inner := httpx.ReadinessHandler(map[string]httpx.HealthCheck{"db": nil})
	store := stubFullOperationsStore{
		stubJobHealthStore: stubJobHealthStore{},
		owners: []moduleops.WorkerOwner{{
			WorkerID: "billing-worker-1", Generation: 7,
			HeartbeatAt: finished.Add(-time.Second), LeaseUntil: finished.Add(30 * time.Second), Active: true,
		}},
	}
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "billing", store, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var doc struct {
		Workers []struct {
			Module   string `json:"module"`
			WorkerID string `json:"worker_id"`
			Active   bool   `json:"active"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Workers) != 1 || doc.Workers[0].Module != "billing" || doc.Workers[0].WorkerID != "billing-worker-1" || !doc.Workers[0].Active {
		t.Fatalf("expected worker lease merged, got %+v", doc.Workers)
	}
}

func TestReadinessMergeAddsBoundedFlowHealthWithoutIdentifiers(t *testing.T) {
	inner := httpx.ReadinessHandler(map[string]httpx.HealthCheck{"db": nil})
	oldest := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	latest := oldest.Add(30 * time.Second)
	reporter := stubFlowHealthReporter{rows: []moduleops.FlowHealthRecord{{
		FlowKey: "shopping.checkout", Stage: "payment_capture", State: "waiting_external", Count: 2,
		SampleSize: 2, OldestAt: &oldest, LatestAt: &latest,
	}}}
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "shopping", struct{}{}, reporter)
	if rec.Code != http.StatusOK {
		t.Fatalf("flow diagnostics must not change readiness status, got %d", rec.Code)
	}
	var doc struct {
		FlowHealth []httpx.FlowHealthSummary `json:"flow_health"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode flow health: %v", err)
	}
	if len(doc.FlowHealth) != 1 || doc.FlowHealth[0].Module != "shopping" || doc.FlowHealth[0].FlowKey != "shopping.checkout" || doc.FlowHealth[0].State != "waiting_external" || doc.FlowHealth[0].Count != 2 {
		t.Fatalf("unexpected flow health projection: %+v", doc.FlowHealth)
	}
	if strings.Contains(rec.Body.String(), "tenant_id") || strings.Contains(rec.Body.String(), "run_id") {
		t.Fatalf("flow health must not expose tenant or run IDs: %s", rec.Body.String())
	}
}

func TestReadinessMergeReportsFlowHealthFailureWithoutChangingOutcome(t *testing.T) {
	inner := httpx.ReadinessHandler(map[string]httpx.HealthCheck{"db": nil})
	reporter := stubFlowHealthReporter{err: errors.New("sensitive query detail")}
	rec := httptest.NewRecorder()
	serveReadinessWithJobs(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil), inner, "billing", struct{}{}, reporter)
	if rec.Code != http.StatusOK {
		t.Fatalf("flow reporter failure must not change readiness status, got %d", rec.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode flow reporter error: %v", err)
	}
	if doc["flow_health_error"] != "flow health unavailable" {
		t.Fatalf("expected bounded generic flow health error, got %+v", doc)
	}
	if strings.Contains(rec.Body.String(), "sensitive query detail") {
		t.Fatalf("flow error must not leak repository details: %s", rec.Body.String())
	}
}
