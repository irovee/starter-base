package base

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
	entityflowhttp "github.com/irovee/starter-base/entityflow/httpapi"
	baseenv "github.com/irovee/starter-base/env"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	operationshttp "github.com/irovee/starter-base/moduleops/httpapi"
	"github.com/irovee/starter-base/saga"
)

// OperationsHTTPHandler attaches Base-owned operations to a logical module's
// HTTP surface. It uses the same canonical module JWT and tenant middleware as
// standard module routes; the deployment pack never becomes an API audience.
func (a *App) OperationsHTTPHandler(module string, next http.Handler, local ...httpx.BackgroundService) (http.Handler, error) {
	plan := a.backgroundWork[module]
	if plan == nil || plan.store == nil {
		return next, nil
	}
	store, ok := plan.store.(moduleops.OperationsStore)
	if !ok {
		return nil, fmt.Errorf("module %s background store has no operations inspection contract", module)
	}
	service, err := moduleops.NewOperationsService(store)
	if err != nil {
		return nil, err
	}
	controller, err := operationshttp.NewOperationsController(module, service, func() operationshttp.OperationsInventory {
		mode, _ := baseenv.LoadRuntimeMode()
		inventory := operationshttp.OperationsInventory{Module: module, Mode: string(mode), Services: []string{}, Jobs: []operationshttp.JobRegistrationResponse{}}
		for _, background := range append(append([]httpx.BackgroundService{}, a.background...), local...) {
			inventory.Services = append(inventory.Services, background.Name())
		}
		if len(plan.registrations) > 0 {
			inventory.Services = append(inventory.Services, plan.config.Name)
		}
		for _, registration := range plan.registrations {
			definition := registration.Definition
			kind := "one_off"
			if definition.Schedule != nil {
				kind = "recurring"
			}
			inventory.Jobs = append(inventory.Jobs, operationshttp.JobRegistrationResponse{Availability: definition.Policy().Availability, ReasonCode: definition.ReasonCode, Reason: definition.Reason, Key: definition.Key, Kind: kind, TimeoutSeconds: definition.Timeout.Seconds(), MaxAttempts: definition.Retry.MaxAttempts})
		}
		seen := map[string]bool{}
		for _, job := range inventory.Jobs {
			seen[job.Key] = true
		}
		for _, definition := range a.operations[module].Jobs {
			if seen[definition.Key] {
				continue
			}
			kind := "one_off"
			if definition.Schedule != nil {
				kind = "recurring"
			}
			policy := definition.Policy()
			inventory.Jobs = append(inventory.Jobs, operationshttp.JobRegistrationResponse{Key: definition.Key, Kind: kind, TimeoutSeconds: definition.Timeout.Seconds(), MaxAttempts: definition.Retry.MaxAttempts, Availability: policy.Availability, ReasonCode: policy.ReasonCode, Reason: policy.Reason})
		}
		sort.Strings(inventory.Services)
		inventory.Services = slices.Compact(inventory.Services)
		sort.Slice(inventory.Jobs, func(i, j int) bool { return inventory.Jobs[i].Key < inventory.Jobs[j].Key })
		return inventory
	})
	if err != nil {
		return nil, err
	}
	// base:allow-missing-readiness -- this route-only subrouter delegates health/readiness to the owning module router; see decisions/base/2026-09-15-unified-background-operations.md.
	router, err := httpx.NewGinRouter(httpx.RouterConfig{EnableSecurity: true, AccessLogs: true})
	if err != nil {
		return nil, err
	}
	group := router.Group("/v1", httpx.JWTAuth(httpx.StandardModuleJWTConfigFromEnv(module)), httpx.TenantFromClaimsOrHeader(httpx.DefaultTenantHeader, true))
	if err := operationshttp.RegisterOperationsRoutes(group, controller); err != nil {
		return nil, err
	}
	var sagaEvidence entityflow.SagaEvidenceReader
	for _, registration := range plan.registrations {
		if provider, ok := registration.Handler.(interface{ OperationsService() *saga.Service }); ok {
			service := provider.OperationsService()
			if err := operationshttp.RegisterSagaRoutes(group, module, service); err != nil {
				return nil, err
			}
			if reader, ok := any(service).(entityflow.SagaEvidenceReader); ok {
				sagaEvidence = reader
			}
		}
	}
	if evidence, ok := plan.store.(entityflow.EvidenceStore); ok {
		timeline, err := entityflow.NewService(evidence, evidence, evidence, sagaEvidence)
		if err != nil {
			return nil, err
		}
		timelineController, err := entityflowhttp.NewTimelineController(module, timeline)
		if err != nil {
			return nil, err
		}
		if err := entityflowhttp.RegisterTimelineRoutes(group, timelineController); err != nil {
			return nil, err
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/module-operations" || strings.HasPrefix(r.URL.Path, "/v1/module-operations/jobs") || strings.HasPrefix(r.URL.Path, "/v1/module-operations/saga") || r.URL.Path == "/v1/module-operations/workers" || strings.HasPrefix(r.URL.Path, "/v1/module-operations/entity-timeline") {
			router.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/readyz" {
			serveReadinessWithJobs(w, r, next, module, plan.store, plan.flowHealth)
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}

// moduleJobsReporter adapts a module's operations store to the httpx job
// health contract. It never fails readiness: store errors surface as a
// jobs_error note on the response.
type moduleJobsReporter struct {
	module string
	store  moduleops.JobHealthStore
}

func (m *moduleJobsReporter) JobHealth(ctx context.Context) ([]httpx.JobHealthSummary, error) {
	rows, err := m.store.ListJobHealth(ctx, 5)
	if err != nil {
		return nil, err
	}
	out := make([]httpx.JobHealthSummary, 0, len(rows))
	for _, row := range rows {
		summary := httpx.JobHealthSummary{Module: m.module, JobKey: row.JobKey, Kind: row.Kind, Schedule: row.Schedule, Status: row.Status, NextRun: row.NextRun, LastRuns: []httpx.JobRunSummary{}}
		for _, run := range row.LastRuns {
			summary.LastRuns = append(summary.LastRuns, httpx.JobRunSummary{StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, Outcome: run.Outcome, ErrorCode: run.ErrorCode})
		}
		out = append(out, summary)
	}
	return out, nil
}

// serveReadinessWithJobs merges bounded background-job health into a
// module's readiness response. The inner handler owns status and checks;
// jobs are additive introspection. Reporter failure keeps the inner
// outcome and records a jobs_error note instead.
func serveReadinessWithJobs(w http.ResponseWriter, r *http.Request, next http.Handler, module string, store interface{}, flowReporter moduleops.FlowHealthReporter) {
	recorder := &readinessRecorder{header: make(http.Header)}
	next.ServeHTTP(recorder, r)
	var doc map[string]any
	if err := json.Unmarshal(recorder.body.Bytes(), &doc); err != nil || doc == nil {
		writeRecordedReadiness(w, recorder)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if jobStore, ok := store.(moduleops.JobHealthStore); ok {
		rows, err := (&moduleJobsReporter{module: module, store: jobStore}).JobHealth(ctx)
		if err != nil {
			message := strings.TrimSpace(err.Error())
			if message == "" {
				message = "job health unavailable"
			}
			if len(message) > 200 {
				message = message[:200]
			}
			doc["jobs_error"] = message
		} else {
			jobs := make([]any, 0, len(rows))
			for _, row := range rows {
				raw, err := json.Marshal(row)
				if err != nil {
					continue
				}
				var item any
				if err := json.Unmarshal(raw, &item); err != nil {
					continue
				}
				jobs = append(jobs, item)
			}
			doc["jobs"] = jobs
		}
	}
	if owners, werr := workerOwners(ctx, store, module); werr == nil {
		doc["workers"] = owners
	}
	if flowReporter != nil {
		rows, err := flowReporter.ListFlowHealth(ctx, moduleops.MaxFlowHealthRecords)
		if err != nil || len(rows) > moduleops.MaxFlowHealthRecords {
			doc["flow_health_error"] = "flow health unavailable"
		} else {
			flowRows := make([]any, 0, len(rows))
			valid := true
			for _, row := range rows {
				if strings.TrimSpace(row.FlowKey) == "" || len(row.FlowKey) > 120 || strings.TrimSpace(row.Stage) == "" || len(row.Stage) > 120 || strings.TrimSpace(row.State) == "" || len(row.State) > 40 || row.Count < 0 || row.SampleSize < 0 || (row.SampleSize > 0 && row.Count > row.SampleSize) || (row.OldestAt != nil && row.LatestAt != nil && row.OldestAt.After(*row.LatestAt)) {
					valid = false
					break
				}
				summary := httpx.FlowHealthSummary{Module: module, FlowKey: row.FlowKey, Stage: row.Stage, State: row.State, Count: row.Count, SampleSize: row.SampleSize, OldestAt: row.OldestAt, LatestAt: row.LatestAt}
				raw, err := json.Marshal(summary)
				if err != nil {
					valid = false
					break
				}
				var item any
				if err := json.Unmarshal(raw, &item); err != nil {
					valid = false
					break
				}
				flowRows = append(flowRows, item)
			}
			if valid {
				doc["flow_health"] = flowRows
			} else {
				doc["flow_health_error"] = "flow health report invalid"
			}
		}
	}
	payload, err := json.Marshal(doc)
	if err != nil {
		writeRecordedReadiness(w, recorder)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(recorder.code)
	_, _ = w.Write(payload)
}

// workerOwners reports consumer-loop lease ownership for the module's
// readiness body. It reuses the governed operations worker inspection;
// failure simply omits the workers key.
func workerOwners(ctx context.Context, store interface{}, module string) ([]any, error) {
	ops, ok := store.(moduleops.OperationsStore)
	if !ok {
		return nil, fmt.Errorf("module %s background store has no operations inspection contract", module)
	}
	service, err := moduleops.NewOperationsService(ops)
	if err != nil {
		return nil, err
	}
	owners, err := service.Workers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(owners))
	for _, owner := range owners {
		raw, err := json.Marshal(httpx.WorkerHealthSummary{Module: module, WorkerID: owner.WorkerID, Generation: owner.Generation, HeartbeatAt: owner.HeartbeatAt, LeaseUntil: owner.LeaseUntil, Active: owner.Active})
		if err != nil {
			continue
		}
		var item any
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

type readinessRecorder struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (r *readinessRecorder) Header() http.Header { return r.header }
func (r *readinessRecorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.body.Write(b)
}
func (r *readinessRecorder) WriteHeader(code int) { r.code = code }

func writeRecordedReadiness(w http.ResponseWriter, rec *readinessRecorder) {
	for key, values := range rec.header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	code := rec.code
	if code == 0 {
		code = http.StatusOK
	}
	w.WriteHeader(code)
	_, _ = w.Write(rec.body.Bytes())
}

// ValidateCombinedRuntime prevents topology changes from silently dropping jobs
// that remain registered only in a legacy worker binary.
func (a *App) ValidateCombinedRuntime() error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	missing := []string{}
	for module, descriptor := range a.operations {
		handlers := map[string]bool{}
		if plan := a.backgroundWork[module]; plan != nil {
			for _, registration := range plan.registrations {
				handlers[registration.Definition.Key] = registration.Handler != nil || !registration.Definition.Executable()
			}
		}
		for _, definition := range descriptor.Jobs {
			if definition.Executable() && !handlers[definition.Key] {
				missing = append(missing, module+":"+definition.Key)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		return fmt.Errorf("combined runtime is missing declared job handlers: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ConfigureOutbox replaces Base's default publication registration with the
// module's transport/retry policy while retaining a single canonical dispatcher.
func (a *App) ConfigureOutbox(module string, config moduleops.OutboxDispatcherConfig, publisher events.Publisher) error {
	if a == nil || a.workFinalized {
		return fmt.Errorf("outbox must be configured before runtime finalization")
	}
	plan := a.backgroundWork[module]
	if plan == nil || plan.store == nil {
		return fmt.Errorf("module %s background store is not configured", module)
	}
	if plan.outboxConfigured {
		return fmt.Errorf("module %s outbox policy is already configured", module)
	}
	store, ok := plan.store.(moduleops.OutboxStore)
	if !ok {
		return fmt.Errorf("module %s store has no outbox contract", module)
	}
	dispatcher, err := moduleops.NewOutboxDispatcher(config, store, publisher)
	if err != nil {
		return err
	}
	registration := dispatcher.JobRegistration()
	replaced := false
	for i := range plan.registrations {
		if plan.registrations[i].Definition.Key == moduleops.OutboxPublishJobKey {
			if replaced {
				return fmt.Errorf("module %s has duplicate outbox registrations", module)
			}
			plan.registrations[i] = registration
			replaced = true
		}
	}
	if !replaced {
		plan.registrations = append(plan.registrations, registration)
	}
	plan.outboxConfigured = true
	return nil
}
